package runtime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/ingress/polling"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
)

func TestReadiness(t *testing.T) {
	var ready Readiness
	assert := func(want bool, status int) {
		t.Helper()
		if ready.Ready() != want {
			t.Fatal("unexpected readiness")
		}
		recorder := httptest.NewRecorder()
		ready.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
		if recorder.Code != status {
			t.Fatal(recorder.Code)
		}
	}
	assert(false, http.StatusServiceUnavailable)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finish, err := ready.begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assert(true, http.StatusOK)
	if _, err = ready.begin(ctx); err == nil {
		t.Fatal("accepted a concurrent runtime")
	}
	cancel()
	assert(false, http.StatusServiceUnavailable)
	finish()
	finish, err = ready.begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assert(true, http.StatusOK)
	finish()
	assert(false, http.StatusServiceUnavailable)
	recorder := httptest.NewRecorder()
	ready.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/readyz", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatal(recorder.Code)
	}
}

func TestFailedWebhookBindIsNotReady(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	var ready Readiness
	err = Run(t.Context(), bot, &telegohandler.HandlerGroup{}, Options{
		Mode: Webhook, Listen: listener.Addr().String(), Webhook: webhook.Options{Secret: "fixture"},
		Readiness: &ready,
	})
	var opErr *net.OpError
	if !errors.As(err, &opErr) || ready.Ready() {
		t.Fatalf("ready=%v err=%v", ready.Ready(), err)
	}
}

func TestRunRejectsInvalidOptionsAndSharedReadiness(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	if err := Run(t.Context(), bot, root, Options{Mode: Polling, ShutdownTimeout: -time.Second}); err == nil {
		t.Fatal("negative shutdown timeout accepted")
	}
	var ready Readiness
	if err := Run(t.Context(), bot, root, Options{Mode: Polling, Readiness: &ready, Polling: polling.Options{Limit: -1}}); err == nil || ready.Ready() {
		t.Fatal("invalid polling options accepted or readiness leaked", err)
	}
	finish, err := ready.begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	if err := Run(t.Context(), bot, root, Options{Mode: Polling, Readiness: &ready}); err == nil || !ready.Ready() {
		t.Fatal("polling reused active readiness", err)
	}
	var cfg net.ListenConfig
	listener, err := cfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Run(t.Context(), bot, root, Options{Mode: Webhook, Listen: addr, Webhook: webhook.Options{Secret: "fixture"}, Readiness: &ready}); err == nil || !ready.Ready() {
		t.Fatal("webhook reused active readiness", err)
	}
	listener, err = cfg.Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal("failed runtime leaked listener", err)
	}
	defer func() { _ = listener.Close() }()
}

func TestWebhookAdmissionAfterStop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var inFlight sync.RWMutex
	calls := 0
	h := webhookAdmission(ctx, "/telegram", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}), &inFlight)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/telegram", nil)
	for i, want := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		if i == 1 {
			cancel()
		}
		recorder := httptest.NewRecorder()
		h.ServeHTTP(recorder, req)
		if recorder.Code != want || calls != 1 {
			t.Fatalf("status=%d calls=%d", recorder.Code, calls)
		}
	}
	if !inFlight.TryLock() {
		t.Fatal("admission leaked drain lock")
	}
	inFlight.Unlock()
}
