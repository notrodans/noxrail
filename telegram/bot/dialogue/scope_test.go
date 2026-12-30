package dialogue_test

import (
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
)

func TestScopeNativeUpdate(t *testing.T) {
	scope := dialogue.Scope{BotID: 5, Flow: "draft"}
	m := telego.Message{MessageID: 73, Chat: telego.Chat{ID: -1001}, From: &telego.User{ID: 8}, MessageThreadID: 42}
	want := dialogue.Key{BotID: 5, ChatID: -1001, UserID: 8, TopicID: 42, Flow: "draft"}
	if key, ok := scope.Update(telego.Update{Message: &m}); !ok || key != want {
		t.Fatal(key, ok)
	}
	q := telego.CallbackQuery{Message: &m, From: telego.User{ID: 9}}
	want.UserID = 9
	if key, ok := scope.Update(telego.Update{CallbackQuery: &q}); !ok || key != want {
		t.Fatal(key, ok)
	}
	for _, invalid := range []telego.Update{
		{}, {Message: &telego.Message{Chat: m.Chat}},
		{Message: &telego.Message{Chat: m.Chat, From: m.From, SenderChat: &m.Chat}},
		{Message: &telego.Message{Chat: m.Chat, From: m.From, BusinessConnectionID: "business"}},
		{Message: &telego.Message{Chat: m.Chat, From: m.From, GuestQueryID: "guest"}},
		{Message: &telego.Message{Chat: m.Chat, From: m.From, DirectMessagesTopic: &telego.DirectMessagesTopic{}}},
		{Message: &telego.Message{Chat: m.Chat, From: m.From, EphemeralMessageID: 1}},
		{Message: &telego.Message{Chat: m.Chat, From: &telego.User{ID: 0}}},
		{CallbackQuery: &telego.CallbackQuery{From: q.From, InlineMessageID: "inline"}},
		{CallbackQuery: &telego.CallbackQuery{From: q.From, Message: &telego.InaccessibleMessage{Chat: m.Chat, MessageID: 73}}},
		{CallbackQuery: &telego.CallbackQuery{From: q.From, Message: &telego.Message{Chat: m.Chat}}},
		{CallbackQuery: &telego.CallbackQuery{From: q.From, Message: (*telego.Message)(nil)}},
	} {
		if key, ok := scope.Update(invalid); ok {
			t.Fatal(key)
		}
	}
	if _, ok := (dialogue.Scope{}).Message(m); ok {
		t.Fatal("invalid scope accepted")
	}
}

func TestScopedFlowRejectsUnknownUpdate(t *testing.T) {
	e, err := dialogue.New[string, string](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := dialogue.NewFlow(e)
	if err != nil {
		t.Fatal(err)
	}
	if handled, err := flow.HandleScoped(nil, telego.Update{}, dialogue.Scope{BotID: 5, Flow: "draft"}); handled || err != nil {
		t.Fatal(handled, err)
	}
}
