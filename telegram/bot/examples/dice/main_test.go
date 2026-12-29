package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestDiceCommands(t *testing.T) {
	f := testkit.New(t)
	root, commands, err := newRouter("fixture")
	if err != nil {
		t.Fatal(err)
	}
	menu, err := commands.Menu("")
	if err != nil || len(menu) != 3 || menu[2].Command != "dice" {
		t.Fatal(menu, err)
	}
	receipt := telego.Message{MessageID: 42}
	f.Expect("sendMessage", testkit.Result(t, receipt))
	f.Expect("sendDice", testkit.Result(t, receipt))
	for _, text := range []string{"/START@fixture ref-42", "/dice@other_bot", "/dice@fixture"} {
		m := &telego.Message{Chat: telego.Chat{ID: -1}, MessageThreadID: 7, Text: text}
		if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{Message: m}); err != nil {
			t.Fatal(err)
		}
	}
	calls := f.Calls()
	var greeting struct {
		Text            string
		MessageThreadID int `json:"message_thread_id"`
	}
	if err := json.Unmarshal(calls[0].Body, &greeting); err != nil || !strings.Contains(greeting.Text, "ref-42") || greeting.MessageThreadID != 7 {
		t.Fatal(greeting, err)
	}
	var dice struct {
		ChatID          int64 `json:"chat_id"`
		MessageThreadID int   `json:"message_thread_id"`
	}
	if err := json.Unmarshal(calls[1].Body, &dice); err != nil || dice.ChatID != -1 || dice.MessageThreadID != 7 {
		t.Fatal(dice, err)
	}
}
