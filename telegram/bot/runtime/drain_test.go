package runtime_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
)

type drainKey struct{}

func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out awaiting drain fixture")
		var zero T
		return zero
	}
}

func TestPollingDrainsOnlyActiveHandler(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		failure error
	}{
		{name: "default"},
		{name: "handler failure", failure: errors.New("commit failed")},
		{name: "timeout", timeout: 30 * time.Millisecond, failure: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls, handled atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":101},{"update_id":102}]}`)
			}))
			defer server.Close()
			bot, err := telego.NewBot("123456:"+strings.Repeat("x", 35), telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()), telego.WithDiscardLogger())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), drainKey{}, "value"))
			defer cancel()
			entered, draining, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			root := &telegohandler.HandlerGroup{}
			root.Handle(func(c *telegohandler.Context, u telego.Update) error {
				if handled.Add(1) != 1 || u.UpdateID != 101 {
					t.Errorf("admitted unexpected update %d", u.UpdateID)
					return errors.New("unexpected update")
				}
				if c.Value(drainKey{}) != "value" {
					t.Error("lost context value")
				}
				close(entered)
				<-ctx.Done()
				if tc.timeout > 0 {
					<-c.Done()
					if !errors.Is(context.Cause(c), context.DeadlineExceeded) {
						t.Errorf("cause=%v", context.Cause(c))
					}
					return c.Err()
				}
				if c.Err() != nil {
					t.Errorf("active handler canceled before drain: %v", c.Err())
				}
				close(draining)
				select {
				case <-release:
					return tc.failure
				case <-c.Done():
					return c.Err()
				}
			})
			var ready botruntime.Readiness
			done := make(chan error, 1)
			go func() {
				done <- botruntime.Run(ctx, bot, root, botruntime.Options{
					Mode: botruntime.Polling, ShutdownTimeout: tc.timeout, Readiness: &ready,
				})
			}()
			await(t, entered)
			if !ready.Ready() {
				t.Fatal("runtime not ready while handling")
			}
			cancel()
			if ready.Ready() {
				t.Fatal("runtime still ready during drain")
			}
			if tc.timeout == 0 {
				await(t, draining)
				select {
				case err := <-done:
					t.Fatalf("returned before handler finished: %v", err)
				default:
				}
				close(release)
			}
			if err := await(t, done); !errors.Is(err, tc.failure) {
				t.Fatalf("err=%v want=%v", err, tc.failure)
			}
			if calls.Load() != 1 || handled.Load() != 1 {
				t.Fatalf("calls=%d handled=%d", calls.Load(), handled.Load())
			}
		})
	}
}

func TestWebhookDrainsActiveRequest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
	}{
		{name: "success"},
		{name: "timeout", timeout: 30 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
			if err != nil {
				t.Fatal(err)
			}
			var listenConfig net.ListenConfig
			listener, err := listenConfig.Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listener.Addr().String()
			_ = listener.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			entered, exited, draining, release := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
			var handled atomic.Int32
			root := &telegohandler.HandlerGroup{}
			root.Handle(func(c *telegohandler.Context, u telego.Update) error {
				if handled.Add(1) != 1 || u.UpdateID != 101 {
					t.Errorf("unexpected update %d", u.UpdateID)
					return errors.New("unexpected update")
				}
				close(entered)
				defer close(exited)
				<-ctx.Done()
				if tc.timeout > 0 {
					<-c.Done()
					close(draining)
					<-release
					return c.Err()
				}
				if c.Err() != nil {
					t.Errorf("request canceled before drain: %v", c.Err())
				}
				close(draining)
				select {
				case <-release:
					return nil
				case <-c.Done():
					return c.Err()
				}
			})
			done := make(chan error, 1)
			go func() {
				done <- botruntime.Run(ctx, bot, root, botruntime.Options{
					Mode: botruntime.Webhook, Listen: addr, ShutdownTimeout: tc.timeout,
					Webhook: webhook.Options{Secret: "fixture"},
				})
			}()
			client := &http.Client{Timeout: 5 * time.Second}
			defer client.CloseIdleConnections()
			request := make(chan error, 1)
			status := make(chan int, 1)
			go func() {
				until := time.Now().Add(3 * time.Second)
				for {
					req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/telegram", strings.NewReader(`{"update_id":101}`))
					if reqErr != nil {
						request <- reqErr
						return
					}
					req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "fixture")
					res, reqErr := client.Do(req)
					if reqErr != nil {
						if ctx.Err() == nil && time.Now().Before(until) {
							time.Sleep(10 * time.Millisecond)
							continue
						}
						request <- reqErr
						return
					}
					_ = res.Body.Close()
					status <- res.StatusCode
					request <- nil
					return
				}
			}()
			await(t, entered)
			cancel()
			if tc.timeout == 0 {
				await(t, draining)
				req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/telegram", strings.NewReader(`{"update_id":102}`))
				if reqErr != nil {
					t.Fatal(reqErr)
				}
				req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "fixture")
				res, reqErr := client.Do(req)
				if reqErr == nil {
					_ = res.Body.Close()
					if res.StatusCode != http.StatusServiceUnavailable {
						t.Errorf("admission returned %d", res.StatusCode)
					}
				}
				select {
				case err := <-done:
					t.Fatalf("returned before handler finished: %v", err)
				default:
				}
				close(release)
			} else {
				await(t, draining)
				select {
				case err := <-done:
					t.Fatalf("returned before canceled handler finished: %v", err)
				case <-time.After(10 * time.Millisecond):
				}
				close(release)
			}
			err = await(t, done)
			reqErr := await(t, request)
			await(t, exited)
			if tc.timeout == 0 {
				if err != nil || reqErr != nil || await(t, status) != http.StatusOK {
					t.Fatalf("runtime=%v request=%v", err, reqErr)
				}
			} else if !errors.Is(err, context.DeadlineExceeded) || reqErr == nil {
				t.Fatalf("runtime=%v request=%v", err, reqErr)
			}
			if handled.Load() != 1 {
				t.Fatal(handled.Load())
			}
		})
	}
}
