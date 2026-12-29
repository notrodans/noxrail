package runtime

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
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
