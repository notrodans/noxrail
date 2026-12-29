package action_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/action"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
)

func TestBoundActions(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	e, err := dialogue.New[string, string](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	scope := dialogue.Scope{BotID: 5, Flow: "draft"}
	m := telego.Message{MessageID: 42, Chat: telego.Chat{ID: -1001}, MessageThreadID: 7}
	q := telego.CallbackQuery{ID: "fixture", Message: &m, From: telego.User{ID: 91}}
	key, ok := scope.Callback(q)
	if !ok {
		t.Fatal("invalid fixture key")
	}
	s, ok, err := e.StartActive(t.Context(), key, "confirm", "draft")
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	codec, err := action.String(e, scope, "draft")
	if err != nil {
		t.Fatal(err)
	}
	button, err := codec.Button("Confirm", s, "yes.with.dot")
	if err != nil || len(button.CallbackData) > 64 {
		t.Fatal(button, err)
	}
	if _, err := codec.Button("Long", s, strings.Repeat("x", 64)); err == nil {
		t.Fatal("oversized callback accepted")
	}
	var unbound dialogue.ActiveSession[string, string]
	if _, err := codec.Button("Invalid", unbound, "yes"); err == nil {
		t.Fatal("unbound session accepted")
	}
	root := &telegohandler.HandlerGroup{}
	var handled, rejected int
	failure := errors.New("command failed")
	codec.Register(root, func(c *telegohandler.Context, _ telego.CallbackQuery, active dialogue.ActiveSession[string, string], value string) error {
		handled++
		if value == "error" {
			return failure
		}
		if value != "yes.with.dot" || active.Data != "draft" {
			t.Errorf("value=%q data=%q", value, active.Data)
		}
		_, applied, err := active.Transition(c, "finished", "updated")
		if !applied {
			t.Error("transition did not apply")
		}
		return err
	}, func(*telegohandler.Context, telego.CallbackQuery) error {
		rejected++
		return nil
	})
	click := func(actor int64, data string) error {
		clicked := q
		clicked.From.ID, clicked.Data = actor, data
		return root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1, CallbackQuery: &clicked})
	}
	errorButton, err := codec.Button("Error", s, "error")
	if err != nil {
		t.Fatal(err)
	}
	if err := click(91, errorButton.CallbackData); !errors.Is(err, failure) || handled != 1 {
		t.Fatal(err, handled)
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(button.CallbackData, "draft:"), ".")
	for _, malformed := range []string{"draft:", "draft:invalid", "draft:abc.1.yes", "draft:" + strings.Repeat("x", 65), "draft:" + id + ".0.yes", "draft:" + id + ".01.yes"} {
		if err := click(91, malformed); err != nil {
			t.Fatal(err)
		}
	}
	if err := click(92, button.CallbackData); err != nil {
		t.Fatal(err)
	}
	if rejected != 7 || handled != 1 {
		t.Fatal(rejected, handled)
	}
	if err := click(91, button.CallbackData); err != nil || handled != 2 {
		t.Fatal(err, handled)
	}
	if err := click(91, button.CallbackData); err != nil || rejected != 8 || handled != 2 {
		t.Fatal(err, rejected, handled)
	}
	current, ok, err := e.LoadActive(t.Context(), key)
	if err != nil || !ok || current.Data != "updated" {
		t.Fatal(current, ok, err)
	}
	if applied, err := current.Finish(t.Context()); err != nil || !applied {
		t.Fatal(applied, err)
	}
	if _, ok, err := e.StartActive(t.Context(), key, "confirm", "new"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := click(91, button.CallbackData); err != nil || rejected != 9 || handled != 2 {
		t.Fatal(err, rejected, handled)
	}
}

type loadFailure struct {
	dialogue.Store
	err error
}

func (s loadFailure) Load(context.Context, dialogue.Key, time.Time) (dialogue.Record, bool, error) {
	return dialogue.Record{}, false, s.err
}

func TestActionPreservesFailedLoad(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("database unavailable")
	e, err := dialogue.New[string, string](loadFailure{Store: memory.New(), err: failure}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	scope := dialogue.Scope{BotID: 5, Flow: "draft"}
	q := telego.CallbackQuery{Message: &telego.Message{MessageID: 42, Chat: telego.Chat{ID: 91}}, From: telego.User{ID: 91}}
	key, _ := scope.Callback(q)
	s, ok, err := e.StartActive(t.Context(), key, "step", "draft")
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	codec, err := action.String(e, scope, "draft")
	if err != nil {
		t.Fatal(err)
	}
	button, err := codec.Button("Confirm", s, "yes")
	if err != nil {
		t.Fatal(err)
	}
	q.Data = button.CallbackData
	root := &telegohandler.HandlerGroup{}
	codec.Register(root, func(*telegohandler.Context, telego.CallbackQuery, dialogue.ActiveSession[string, string], string) error {
		t.Fatal("failed lookup dispatched")
		return nil
	}, nil)
	if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1, CallbackQuery: &q}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestActionConfigurationAndExpiration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, err := dialogue.New[string, string](memory.New(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		scope := dialogue.Scope{BotID: 5, Flow: "draft"}
		if _, err := action.String[string, string](nil, scope, "draft"); err == nil {
			t.Fatal("nil engine accepted")
		}
		if _, err := action.String(e, dialogue.Scope{}, "draft"); err == nil {
			t.Fatal("invalid scope accepted")
		}
		if _, err := action.String(e, scope, "bad:prefix"); err == nil {
			t.Fatal("invalid prefix accepted")
		}
		bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
		if err != nil {
			t.Fatal(err)
		}
		q := telego.CallbackQuery{Message: &telego.Message{MessageID: 42, Chat: telego.Chat{ID: 91}}, From: telego.User{ID: 91}}
		key, _ := scope.Callback(q)
		s, ok, err := e.StartActive(t.Context(), key, "step", "draft")
		if err != nil || !ok {
			t.Fatal(s, ok, err)
		}
		codec, err := action.String(e, scope, "draft")
		if err != nil {
			t.Fatal(err)
		}
		button, err := codec.Button("Confirm", s, "yes")
		if err != nil {
			t.Fatal(err)
		}
		q.Data = button.CallbackData
		root := &telegohandler.HandlerGroup{}
		codec.Register(root, func(*telegohandler.Context, telego.CallbackQuery, dialogue.ActiveSession[string, string], string) error {
			t.Fatal("expired action dispatched")
			return nil
		}, nil)
		time.Sleep(time.Second)
		if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1, CallbackQuery: &q}); err != nil {
			t.Fatal(err)
		}
		q.Message = nil
		if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 2, CallbackQuery: &q}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestActionCodecPreservesEncodeError(t *testing.T) {
	e, err := dialogue.New[string, string](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	scope := dialogue.Scope{BotID: 5, Flow: "draft"}
	key := dialogue.Key{BotID: 5, ChatID: 91, UserID: 91, Flow: "draft"}
	s, ok, err := e.StartActive(t.Context(), key, "step", "draft")
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	failure := errors.New("encode failed")
	codec, err := action.New(e, scope, "draft", func(string) (string, error) { return "", failure }, func(string) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.Button("Confirm", s, "yes"); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestActionDecodeFailureAndInvalidRegistration(t *testing.T) {
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	e, err := dialogue.New[string, string](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	scope := dialogue.Scope{BotID: 5, Flow: "draft"}
	q := telego.CallbackQuery{Message: &telego.Message{MessageID: 42, Chat: telego.Chat{ID: 91}}, From: telego.User{ID: 91}}
	key, _ := scope.Callback(q)
	s, ok, err := e.StartActive(t.Context(), key, "step", "draft")
	if err != nil || !ok {
		t.Fatal(s, ok, err)
	}
	codec, err := action.New(e, scope, "draft", func(v string) (string, error) { return v, nil }, func(string) (string, error) {
		return "", errors.New("unsupported action")
	})
	if err != nil {
		t.Fatal(err)
	}
	button, err := codec.Button("Boundary", s, strings.Repeat("x", 33))
	if err != nil || len(button.CallbackData) != 64 {
		t.Fatal(button, err)
	}
	if _, err := codec.Button("Too long", s, strings.Repeat("x", 34)); err == nil {
		t.Fatal("65-byte action accepted")
	}
	q.Data = button.CallbackData
	root := &telegohandler.HandlerGroup{}
	rejected := 0
	handler := func(*telegohandler.Context, telego.CallbackQuery, dialogue.ActiveSession[string, string], string) error {
		t.Fatal("invalid payload dispatched")
		return nil
	}
	codec.Register(root, handler, func(*telegohandler.Context, telego.CallbackQuery) error {
		rejected++
		return nil
	})
	if err := root.HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 1, CallbackQuery: &q}); err != nil || rejected != 1 {
		t.Fatal(err, rejected)
	}
	defer func() {
		if recover() == nil {
			t.Error("invalid registration did not panic")
		}
	}()
	codec.Register(root, nil, nil)
}
