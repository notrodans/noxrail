package main

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestToolboxConversation(t *testing.T) {
	f := testkit.New(t)
	root, commands, err := newRouter("fixture")
	if err != nil {
		t.Fatal(err)
	}
	menu, err := commands.Menu("ru")
	if err != nil || len(menu) != 1 || menu[0].Description != "Частые вопросы" {
		t.Fatal(menu, err)
	}
	user := telego.User{ID: 71, LanguageCode: "ru"}
	chat := telego.Chat{ID: 71, Type: telego.ChatTypePrivate}
	receipt := telego.Message{MessageID: 42, Chat: chat}
	f.Expect("sendMessage", testkit.Result(t, receipt))
	if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{
		UpdateID: 1, Message: &telego.Message{MessageID: 1, Chat: chat, From: &user, Text: "/start@fixture"},
	}); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls()
	var sent struct {
		Text        string                      `json:"text"`
		ReplyMarkup telego.InlineKeyboardMarkup `json:"reply_markup"`
	}
	if err := json.Unmarshal(calls[0].Body, &sent); err != nil || sent.Text != "Частые вопросы" {
		t.Fatal(sent, err)
	}
	if len(sent.ReplyMarkup.InlineKeyboard) != 3 || sent.ReplyMarkup.InlineKeyboard[2][0].CallbackData != "faq-page:1" {
		t.Fatal(sent.ReplyMarkup)
	}
	click := func(id int, actor telego.User, data string) error {
		return root.HandleUpdate(t.Context(), f.Bot, telego.Update{UpdateID: id, CallbackQuery: &telego.CallbackQuery{
			ID: "fixture", From: actor, Message: &receipt, Data: data,
		}})
	}
	for _, data := range []string{"faq-page:bad", "faq-page:999"} {
		if err := click(2, user, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := click(3, telego.User{ID: 72}, "faq-page:1"); err != nil || len(f.Calls()) != 1 {
		t.Fatal(err, f.Calls())
	}
	f.Expect("editMessageText", testkit.Reject(t, telegoapi.Error{ErrorCode: 429, Parameters: &telegoapi.ResponseParameters{RetryAfter: 3}}), testkit.Result(t, receipt))
	f.Expect("answerCallbackQuery", testkit.Result(t, true))
	var limited *telegoapi.Error
	if err := click(4, user, "faq-page:1"); !errors.As(err, &limited) || limited.ErrorCode != 429 {
		t.Fatal(err)
	}
	if err := click(4, user, "faq-page:1"); err != nil {
		t.Fatal(err)
	}
	calls = f.Calls()
	if len(calls) != 4 || calls[3].Method != "answerCallbackQuery" {
		t.Fatal(calls)
	}
	var edit struct {
		MessageID   int                         `json:"message_id"`
		ReplyMarkup telego.InlineKeyboardMarkup `json:"reply_markup"`
	}
	if err := json.Unmarshal(calls[2].Body, &edit); err != nil || edit.MessageID != 42 ||
		edit.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "faq-topic:2" {
		t.Fatal(edit, err)
	}
}
