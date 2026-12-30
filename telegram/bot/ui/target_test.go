package ui_test

import (
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

func TestNativeTargets(t *testing.T) {
	m := telego.Message{Chat: telego.Chat{ID: -1001}, MessageID: 73, MessageThreadID: 42}
	want := ui.Target{ChatID: telego.ChatID{ID: -1001}, MessageThreadID: 42}
	if target, ok := ui.SendTarget(m); !ok || target != want {
		t.Fatal(target, ok)
	}
	want.MessageID = 73
	if target, ok := ui.EditTarget(telego.CallbackQuery{Message: &m}); !ok || target != want {
		t.Fatal(target, ok)
	}
	for _, invalid := range []telego.Message{
		{}, {Chat: m.Chat, MessageThreadID: -1}, {Chat: m.Chat, BusinessConnectionID: "business"},
		{Chat: m.Chat, GuestQueryID: "guest"}, {Chat: m.Chat, DirectMessagesTopic: &telego.DirectMessagesTopic{}},
		{Chat: m.Chat, EphemeralMessageID: 1},
	} {
		if target, ok := ui.SendTarget(invalid); ok {
			t.Fatal(target)
		}
		invalid.MessageID = 73
		if target, ok := ui.EditTarget(telego.CallbackQuery{Message: &invalid}); ok {
			t.Fatal(target)
		}
	}
	for _, q := range []telego.CallbackQuery{
		{InlineMessageID: "inline"}, {Message: &telego.InaccessibleMessage{Chat: m.Chat, MessageID: 73}},
		{Message: &telego.Message{Chat: m.Chat}}, {Message: (*telego.Message)(nil)},
	} {
		if target, ok := ui.EditTarget(q); ok {
			t.Fatal(target)
		}
	}
}
