package middleware_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
)

type traceKey struct{}

func TestTracePreservesChildContextAndError(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("commit failed")
	var ended int
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Trace(func(ctx context.Context) (context.Context, func(error)) {
		return context.WithValue(ctx, traceKey{}, "child"), func(err error) {
			ended++
			if !errors.Is(err, failure) {
				t.Errorf("end error: %v", err)
			}
		}
	}))
	root.Handle(func(c *telegohandler.Context, u telego.Update) error {
		if c.Value(traceKey{}) != "child" || u.UpdateID != 7 {
			t.Errorf("lost native context or update")
		}
		return failure
	})
	if err = root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 7}); !errors.Is(err, failure) || ended != 1 {
		t.Fatalf("err=%v ended=%d", err, ended)
	}
}

func TestTraceRejectsInvalidStarter(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("nil starter did not panic")
		}
	}()
	_ = middleware.Trace(nil)
}

func TestTraceInvalidResultDoesNotDispatch(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Trace(func(context.Context) (context.Context, func(error)) {
		return nil, nil
	}))
	root.Handle(func(*telegohandler.Context, telego.Update) error {
		t.Fatal("invalid trace dispatched")
		return nil
	})
	if err = root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1}); err == nil {
		t.Fatal("invalid trace accepted")
	}
}
