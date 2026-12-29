package dialogue_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
)

func TestNativeFlow(t *testing.T) {
	b, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	e, err := dialogue.New[leadStep, leadData](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	f, err := dialogue.NewFlow(e)
	if err != nil {
		t.Fatal(err)
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
	if _, ok, err := e.Start(t.Context(), key, "name", leadData{}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	injected := errors.New("step failure")
	if err = f.On("name", func(ctx *telegohandler.Context, u telego.Update, s dialogue.Session[leadStep, leadData]) error {
		return injected
	}); err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	root.Handle(func(c *telegohandler.Context, u telego.Update) error {
		handled, err := f.Handle(c, u, key)
		if !handled {
			t.Error("active session not handled")
		}
		return err
	})
	if err = root.HandleUpdate(t.Context(), b, telego.Update{UpdateID: 1}); !errors.Is(err, injected) {
		t.Fatal(err)
	}
}

func TestNativeActiveFlow(t *testing.T) {
	b, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	e, err := dialogue.New[leadStep, leadData](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	f, err := dialogue.NewFlow(e)
	if err != nil {
		t.Fatal(err)
	}
	key := dialogue.Key{BotID: 1, ChatID: 2, UserID: 3, Flow: "draft"}
	if _, ok, err := e.StartActive(t.Context(), key, "name", leadData{}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := f.OnActive("name", func(c *telegohandler.Context, _ telego.Update, s dialogue.ActiveSession[leadStep, leadData]) error {
		_, ok, err := s.Transition(c, "confirm", leadData{Name: "Alice"})
		if !ok {
			t.Error("transition not applied")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.On("name", func(*telegohandler.Context, telego.Update, dialogue.Session[leadStep, leadData]) error { return nil }); err == nil {
		t.Fatal("duplicate step accepted")
	}
	root := &telegohandler.HandlerGroup{}
	root.Handle(func(c *telegohandler.Context, u telego.Update) error {
		handled, err := f.HandleScoped(c, u, dialogue.Scope{BotID: 1, Flow: "draft"})
		if !handled {
			t.Error("active session not handled")
		}
		return err
	})
	if err = root.HandleUpdate(t.Context(), b, telego.Update{UpdateID: 1, Message: &telego.Message{MessageID: 1, Chat: telego.Chat{ID: 2}, From: &telego.User{ID: 3}}}); err != nil {
		t.Fatal(err)
	}
	s, ok, err := e.Load(t.Context(), key)
	if err != nil || !ok || s.Step != "confirm" || s.Data.Name != "Alice" {
		t.Fatal(s, ok, err)
	}
}

func TestFlowRejectsNilHandler(t *testing.T) {
	engine, err := dialogue.New[leadStep, leadData](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := dialogue.NewFlow(engine)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.On("name", nil); err == nil {
		t.Fatal("nil handler accepted")
	}
	if err := flow.OnActive("name", func(*telegohandler.Context, telego.Update, dialogue.ActiveSession[leadStep, leadData]) error {
		return nil
	}); err != nil {
		t.Fatal("rejected registration occupied the step", err)
	}
}
