package middleware_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/ingress"
	"github.com/notrodans/noxrail/telegram/bot/ingress/polling"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
)

func nativeBot(t testing.TB) *telego.Bot {
	t.Helper()
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func TestGuardAcknowledgement(t *testing.T) {
	failure := errors.New("database unavailable")
	feedback := errors.New("feedback failed")
	for _, test := range []struct {
		name      string
		allowed   bool
		check     error
		denied    bool
		feedback  error
		want      error
		protected int
		status    int
	}{
		{"allow", true, nil, false, nil, nil, 1, 200},
		{"deny", false, nil, false, nil, nil, 0, 200},
		{"deny with feedback", false, nil, true, nil, nil, 0, 200},
		{"denial feedback failure", false, nil, true, feedback, feedback, 0, 500},
		{"lookup failure", false, failure, true, nil, failure, 0, 500},
		{"true with lookup failure", true, failure, true, nil, failure, 0, 500},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls, denials := 0, 0
			var onDenied telegohandler.Handler
			if test.denied {
				onDenied = func(*telegohandler.Context, telego.Update) error {
					denials++
					return test.feedback
				}
			}
			group := &telegohandler.HandlerGroup{}
			group.Use(middleware.Guard(func(*telegohandler.Context, telego.Update) (bool, error) {
				return test.allowed, test.check
			}, onDenied))
			group.Handle(func(*telegohandler.Context, telego.Update) error { calls++; return nil })
			dispatch := ingress.Native(nativeBot(t), group)

			next, failed, err := polling.DispatchBatch(t.Context(), dispatch, []telego.Update{{UpdateID: 101}}, 0)
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v want %v", err, test.want)
			}
			if test.want == nil && (next != 102 || failed != 0) ||
				test.want != nil && (next != 0 || failed != 101) {
				t.Fatalf("next=%d failed=%d err=%v", next, failed, err)
			}
			h, err := webhook.New(dispatch, webhook.Options{Secret: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/telegram", strings.NewReader(`{"update_id":101}`))
			r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "fixture")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			wantDenials := 0
			if test.denied && !test.allowed && test.check == nil {
				wantDenials = 2
			}
			if calls != 2*test.protected || denials != wantDenials || w.Code != test.status {
				t.Fatalf("calls=%d denials=%d status=%d", calls, denials, w.Code)
			}
		})
	}
}

func TestNilMiddlewareCallbacks(t *testing.T) {
	for _, fn := range []func(){
		func() { middleware.Guard(nil, nil) },
		func() { middleware.Observe(nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected registration panic")
				}
			}()
			fn()
		}()
	}
}

func TestThrottleWindowAndCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		group := &telegohandler.HandlerGroup{}
		limited := errors.New("explicit rejection failure")
		admissions, denials := 0, 0
		limiter, err := middleware.Throttle(middleware.ThrottleOptions{
			Requests: 2, Window: time.Second, MaxKeys: 2,
			Key: func(_ *telegohandler.Context, u telego.Update) (string, bool) {
				return strconv.Itoa(u.UpdateID), u.UpdateID > 0
			},
			OnLimited: func(*telegohandler.Context, telego.Update) error {
				denials++
				return limited
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		group.Use(limiter)
		group.Handle(func(*telegohandler.Context, telego.Update) error { admissions++; return nil })
		bot := nativeBot(t)
		for _, tt := range []struct {
			id   int
			want error
		}{{1, nil}, {1, nil}, {1, limited}, {2, nil}, {3, limited}, {0, nil}} {
			if err := group.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: tt.id}); !errors.Is(err, tt.want) {
				t.Fatalf("id=%d err=%v want=%v", tt.id, err, tt.want)
			}
		}
		time.Sleep(time.Second)
		if err := group.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 3}); err != nil {
			t.Fatal(err)
		}
		if admissions != 5 || denials != 2 {
			t.Fatalf("admissions=%d denials=%d", admissions, denials)
		}
	})
}

func TestThrottleRefundsFailureAndConsumesExplicitDenial(t *testing.T) {
	group := &telegohandler.HandlerGroup{}
	limiter, err := middleware.Throttle(middleware.ThrottleOptions{
		Requests: 1, Window: time.Minute, MaxKeys: 1,
		Key:       func(*telegohandler.Context, telego.Update) (string, bool) { return "one", true },
		OnLimited: func(*telegohandler.Context, telego.Update) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	group.Use(limiter)
	failure := errors.New("injected handler failure")
	var calls int
	group.Handle(func(*telegohandler.Context, telego.Update) error {
		calls++
		if calls == 1 {
			return failure
		}
		return nil
	})
	dispatch := ingress.Native(nativeBot(t), group)
	batch := []telego.Update{{UpdateID: 4}, {UpdateID: 5}}
	next, failed, err := polling.DispatchBatch(t.Context(), dispatch, batch, 0)
	if !errors.Is(err, failure) || next != 0 || failed != 4 {
		t.Fatalf("next=%d failed=%d err=%v", next, failed, err)
	}
	next, failed, err = polling.DispatchBatch(t.Context(), dispatch, batch, 0)
	if err != nil || next != 6 || failed != 0 || calls != 2 {
		t.Fatalf("next=%d failed=%d calls=%d err=%v", next, failed, calls, err)
	}
}

func TestThrottleRejectsInvalidOptions(t *testing.T) {
	key := func(*telegohandler.Context, telego.Update) (string, bool) { return "one", true }
	deny := func(*telegohandler.Context, telego.Update) error { return nil }
	for _, opts := range []middleware.ThrottleOptions{
		{Requests: 0, Window: time.Second, MaxKeys: 1, Key: key, OnLimited: deny},
		{Requests: 1, Window: 0, MaxKeys: 1, Key: key, OnLimited: deny},
		{Requests: 1, Window: time.Second, MaxKeys: 0, Key: key, OnLimited: deny},
		{Requests: 1, Window: time.Second, MaxKeys: 1, OnLimited: deny},
		{Requests: 1, Window: time.Second, MaxKeys: 1, Key: key},
	} {
		if _, err := middleware.Throttle(opts); err == nil {
			t.Errorf("accepted invalid settings: %+v", opts)
		}
	}
}

func TestThrottleConcurrentAdmissions(t *testing.T) {
	group := &telegohandler.HandlerGroup{}
	limiter, err := middleware.Throttle(middleware.ThrottleOptions{
		Requests: 8, Window: time.Minute, MaxKeys: 1,
		Key:       func(*telegohandler.Context, telego.Update) (string, bool) { return "one", true },
		OnLimited: func(*telegohandler.Context, telego.Update) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	group.Use(limiter)
	var calls atomic.Int32
	group.Handle(func(*telegohandler.Context, telego.Update) error { calls.Add(1); return nil })
	bot := nativeBot(t)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if err := group.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 8 {
		t.Fatal(calls.Load())
	}
}

func TestObserveSafeDiagnostics(t *testing.T) {
	group := &telegohandler.HandlerGroup{}
	var events []middleware.Observation
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	log := middleware.Log(logger)
	group.Use(middleware.Observe(func(ctx context.Context, o middleware.Observation) {
		events = append(events, o)
		log(ctx, o)
	}), middleware.Recover)
	failure := errors.New("private-payload-and-token")
	group.Handle(func(_ *telegohandler.Context, u telego.Update) error {
		switch u.UpdateID {
		case 1:
			return nil
		case 2:
			return failure
		default:
			panic("private-panic")
		}
	})
	bot := nativeBot(t)
	for _, id := range []int{1, 2, 3} {
		err := group.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: id})
		if id == 1 && err != nil || id == 2 && !errors.Is(err, failure) || id == 3 && err == nil {
			t.Fatalf("id=%d err=%v", id, err)
		}
	}
	if len(events) != 6 {
		t.Fatal(events)
	}
	for index := range 3 {
		start, end := events[2*index], events[2*index+1]
		if !start.Started || start.InFlight != 1 || end.Started || end.InFlight != 0 || end.Failed != (index > 0) || end.Duration < 0 || (end.Diagnostic != "") != end.Failed {
			t.Fatalf("start=%+v end=%+v", start, end)
		}
	}
	if strings.Contains(out.String(), "private-") || !strings.Contains(out.String(), "telegram update completed") || !strings.Contains(out.String(), "telegram update failed") {
		t.Fatal(out.String())
	}
	if middleware.Log(nil) == nil {
		t.Fatal("expected default observer")
	}
}

func TestObservePreservesUnrecoveredPanic(t *testing.T) {
	group := &telegohandler.HandlerGroup{}
	var events []middleware.Observation
	group.Use(middleware.Recover, middleware.Observe(func(_ context.Context, o middleware.Observation) {
		events = append(events, o)
	}))
	group.Handle(func(*telegohandler.Context, telego.Update) error { panic("secret") })
	err := group.HandleUpdate(t.Context(), nativeBot(t), telego.Update{UpdateID: 1})
	if err == nil || len(events) != 2 || events[1].Diagnostic != "handler did not return" || !events[1].Failed || events[1].InFlight != 0 {
		t.Fatalf("err=%v events=%+v", err, events)
	}
}

func TestObserveConcurrentInFlight(t *testing.T) {
	group := &telegohandler.HandlerGroup{}
	observations := make(chan middleware.Observation, 4)
	group.Use(middleware.Observe(func(_ context.Context, o middleware.Observation) { observations <- o }))
	release := make(chan struct{})
	group.Handle(func(*telegohandler.Context, telego.Update) error { <-release; return nil })
	bot := nativeBot(t)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			if err := group.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: i + 1}); err != nil {
				t.Error(err)
			}
		})
		event := <-observations
		if !event.Started || event.InFlight != int64(i+1) {
			t.Fatalf("event=%+v", event)
		}
	}
	close(release)
	wg.Wait()
	var total int64
	for range 2 {
		event := <-observations
		if event.Started || event.Failed {
			t.Fatalf("event=%+v", event)
		}
		total += event.InFlight
	}
	if total != 1 {
		t.Fatal(total)
	}
}

func ExampleGuard() {
	// Application-defined authorization, e.g. a repository lookup.
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Guard(func(_ *telegohandler.Context, update telego.Update) (bool, error) {
		return update.Message != nil && update.Message.From != nil && update.Message.From.ID == 42, nil
	}, nil))
	root.Handle(func(*telegohandler.Context, telego.Update) error {
		fmt.Println("authorized")
		return nil
	})
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		panic(err)
	}
	for _, userID := range []int64{17, 42} {
		err := root.HandleUpdate(context.Background(), bot, telego.Update{
			Message: &telego.Message{From: &telego.User{ID: userID}},
		})
		if err != nil {
			panic(err)
		}
	}
	// Output: authorized
}

func TestThrottleFailsOldWindowWithoutRefundingNewQuota(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failure := errors.New("old handler failed")
		limited := errors.New("new window full")
		limiter, err := middleware.Throttle(middleware.ThrottleOptions{
			Requests: 1, Window: time.Second, MaxKeys: 1,
			Key:       func(*telegohandler.Context, telego.Update) (string, bool) { return "one", true },
			OnLimited: func(*telegohandler.Context, telego.Update) error { return limited },
		})
		if err != nil {
			t.Fatal(err)
		}
		root := &telegohandler.HandlerGroup{}
		root.Use(limiter)
		started, release := make(chan struct{}), make(chan struct{})
		root.Handle(func(_ *telegohandler.Context, u telego.Update) error {
			if u.UpdateID == 1 {
				close(started)
				<-release
				return failure
			}
			return nil
		})
		bot := nativeBot(t)
		result := make(chan error, 1)
		go func() {
			result <- root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1})
		}()
		<-started
		time.Sleep(time.Second)
		err = root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 2})
		close(release)
		if err != nil || !errors.Is(<-result, failure) {
			t.Fatalf("new window admission: %v", err)
		}
		if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 3}); !errors.Is(err, limited) {
			t.Fatalf("old failure released new quota: %v", err)
		}
	})
}

func TestThrottleRefundsPanics(t *testing.T) {
	limiter, err := middleware.Throttle(middleware.ThrottleOptions{
		Requests: 1, Window: time.Minute, MaxKeys: 1,
		Key:       func(*telegohandler.Context, telego.Update) (string, bool) { return "one", true },
		OnLimited: func(*telegohandler.Context, telego.Update) error { return errors.New("unexpected denial") },
	})
	if err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover, limiter)
	root.Handle(func(_ *telegohandler.Context, update telego.Update) error {
		if update.UpdateID == 1 {
			panic("secret")
		}
		return nil
	})
	bot := nativeBot(t)
	if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1}); err == nil {
		t.Fatal("expected failure")
	}
	if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 2}); err != nil {
		t.Fatal(err)
	}
}
