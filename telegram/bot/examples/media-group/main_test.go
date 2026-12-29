package main

import (
	"encoding/json"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestPhotoAndAlbum(t *testing.T) {
	f := testkit.New(t)
	root, err := newRouter("fixture")
	if err != nil {
		t.Fatal(err)
	}
	receipt := telego.Message{MessageID: 42}
	f.Expect("sendPhoto", testkit.Result(t, receipt))
	f.Expect("sendMediaGroup", testkit.Result(t, []telego.Message{receipt, {MessageID: 43}}))
	f.Expect("sendMessage", testkit.Result(t, receipt))
	for _, text := range []string{"https://example.com/a.jpg", "https://example.com/a.jpg\nhttps://example.com/b.jpg", "http://example.com/a.jpg", "/start@another_bot"} {
		m := &telego.Message{Chat: telego.Chat{ID: 1, Type: telego.ChatTypePrivate}, Text: text}
		if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{Message: m}); err != nil {
			t.Fatal(err)
		}
	}
	calls := f.Calls()
	var photo struct{ Photo string }
	if err := json.Unmarshal(calls[0].Body, &photo); err != nil || photo.Photo != "https://example.com/a.jpg" {
		t.Fatal(photo, err)
	}
	var album struct {
		Media []struct{ Type, Media string }
	}
	if err := json.Unmarshal(calls[1].Body, &album); err != nil || len(album.Media) != 2 || album.Media[0].Type != "photo" || album.Media[1].Media != "https://example.com/b.jpg" {
		t.Fatal(album, err)
	}
}
