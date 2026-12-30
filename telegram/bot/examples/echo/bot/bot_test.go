package bot

import (
	"encoding/json"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestEcho(t *testing.T) {
	f := testkit.New(t)
	chat := telego.Chat{ID: 42, Type: telego.ChatTypePrivate}
	f.Expect("sendMessage", testkit.Result(t, telego.Message{MessageID: 2, Chat: chat}))
	err := newRouter().HandleUpdate(t.Context(), f.Bot, telego.Update{
		Message: &telego.Message{MessageID: 1, Chat: chat, Text: "Hi"},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := f.Calls()
	if len(calls) != 1 {
		t.Fatal(calls)
	}
	var reply struct {
		Text   string
		ChatID int64 `json:"chat_id"`
	}
	if err := json.Unmarshal(calls[0].Body, &reply); err != nil || reply.Text != "Echo: Hi" || reply.ChatID != 42 {
		t.Fatal(reply, err)
	}
}
