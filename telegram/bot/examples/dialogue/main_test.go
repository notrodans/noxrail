package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestDialogueWithoutManualRevision(t *testing.T) {
	f := testkit.New(t)
	engine, err := dialogue.New[step, draft](memory.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	root, err := newRouter(1, engine)
	if err != nil {
		t.Fatal(err)
	}
	user := telego.User{ID: 71}
	chat := telego.Chat{ID: 71, Type: telego.ChatTypePrivate}
	m := telego.Message{MessageID: 1, Chat: chat, From: &user, MessageThreadID: 7}
	f.Expect("sendMessage", testkit.Result(t, telego.Message{MessageID: 42}), testkit.Result(t, telego.Message{MessageID: 43}), testkit.Result(t, telego.Message{MessageID: 44}))
	f.Expect("answerCallbackQuery", testkit.Result(t, true), testkit.Result(t, true), testkit.Result(t, true))
	message := func(id int, text string) {
		t.Helper()
		m.Text = text
		if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{UpdateID: id, Message: &m}); err != nil {
			t.Fatal(err)
		}
	}
	click := func(id, messageID int, wire string) {
		t.Helper()
		origin := m
		origin.MessageID = messageID
		if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{UpdateID: id, CallbackQuery: &telego.CallbackQuery{ID: "fixture", From: user, Message: &origin, Data: wire}}); err != nil {
			t.Fatal(err)
		}
	}
	firstButton := func(call testkit.Call) string {
		t.Helper()
		var p struct {
			Thread      int                         `json:"message_thread_id"`
			ReplyMarkup telego.InlineKeyboardMarkup `json:"reply_markup"`
		}
		if err := json.Unmarshal(call.Body, &p); err != nil || p.Thread != 7 || len(p.ReplyMarkup.InlineKeyboard) == 0 {
			t.Fatal(p, err)
		}
		return p.ReplyMarkup.InlineKeyboard[0][0].CallbackData
	}
	message(1, "/start")
	click(2, 42, firstButton(f.Calls()[0]))
	message(3, "Alice")
	wire := firstButton(f.Calls()[3])
	click(4, 44, wire)
	click(5, 44, wire)
	calls := f.Calls()
	if len(calls) != 6 || calls[4].Method != "answerCallbackQuery" || calls[5].Method != "answerCallbackQuery" {
		t.Fatal(calls)
	}
	var feedback struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(calls[5].Body, &feedback); err != nil || feedback.Text != "This button is no longer available." {
		t.Fatal(feedback, err)
	}
	key, _ := (dialogue.Scope{BotID: 1, Flow: "draft"}).Message(m)
	if _, ok, err := engine.LoadActive(t.Context(), key); err != nil || ok {
		t.Fatal(ok, err)
	}
}
