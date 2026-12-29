package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot/ratelimit"
	"github.com/notrodans/noxrail/telegram/bot/transport"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

func TestScreenNativeWireAndReceipt(t *testing.T) {
	var calls []string
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		bodies = append(bodies, p)
		calls = append(calls, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
	}))
	defer server.Close()
	bot := screenBot(t, server)
	screen := ui.Screen{Text: "Ticket", Entities: []telego.MessageEntity{{Type: "bold", Offset: 0, Length: 6}},
		Keyboard:           telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{{Text: "Close", CallbackData: "close:42"}}}},
		LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true}}
	target := ui.Target{ChatID: telego.ChatID{ID: -100111}, MessageThreadID: 101}
	id, err := screen.Show(t.Context(), bot, target)
	if err != nil || id != 73 {
		t.Fatal(id, err)
	}
	target.MessageID = id
	screen.Text, screen.Entities = "Still open", nil
	id, err = screen.Show(t.Context(), bot, target)
	if err != nil || id != 73 {
		t.Fatal(id, err)
	}
	screen.Text, screen.Keyboard = "Closed", telego.InlineKeyboardMarkup{}
	id, err = screen.Show(t.Context(), bot, target)
	if err != nil || id != 73 {
		t.Fatal(id, err)
	}
	if screen.Keyboard.InlineKeyboard != nil {
		t.Fatal("Show mutated the screen")
	}
	if !reflect.DeepEqual(calls, []string{"sendMessage", "editMessageText", "editMessageText"}) {
		t.Fatal(calls)
	}
	wantSend := `{"chat_id":-100111,"message_thread_id":101,"text":"Ticket","entities":[{"type":"bold","offset":0,"length":6}],"link_preview_options":{"is_disabled":true},"reply_markup":{"inline_keyboard":[[{"text":"Close","callback_data":"close:42"}]]}}`
	wantEditWithKeyboard := `{"chat_id":-100111,"message_id":73,"text":"Still open","link_preview_options":{"is_disabled":true},"reply_markup":{"inline_keyboard":[[{"text":"Close","callback_data":"close:42"}]]}}`
	wantEdit := `{"chat_id":-100111,"message_id":73,"text":"Closed","link_preview_options":{"is_disabled":true},"reply_markup":{"inline_keyboard":[]}}`
	for i, raw := range []string{wantSend, wantEditWithKeyboard, wantEdit} {
		var want map[string]any
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(bodies[i], want) {
			t.Fatalf("body %d: got %#v want %#v", i, bodies[i], want)
		}
	}
}

func TestScreenErrorsNeverTriggerFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		messageID int
		status    int
		body      string
		apiCode   int
	}{
		{"missing send receipt", 0, 200, `{"ok":true,"result":{"message_id":0}}`, 0},
		{"send rate limited", 0, 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":7}}`, 429},
		{"lost send response", 0, 200, `{"ok":true`, 0},
		{"wrong edit receipt", 73, 200, `{"ok":true,"result":{"message_id":74}}`, 0},
		{"inline receipt", 73, 200, `{"ok":true,"result":true}`, 0},
		{"unchanged", 73, 400, `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`, 400},
		{"rate limited", 73, 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":7}}`, 429},
		{"lost response", 73, 200, `{"ok":true`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			id, err := (ui.Screen{Text: "Ticket"}).Show(t.Context(), screenBot(t, server), ui.Target{ChatID: telego.ChatID{ID: 11}, MessageID: tc.messageID})
			wantMethod := "editMessageText"
			if tc.messageID == 0 {
				wantMethod = "sendMessage"
			}
			if id != 0 || err == nil || !reflect.DeepEqual(calls, []string{wantMethod}) {
				t.Fatalf("id=%d err=%v calls=%v", id, err, calls)
			}
			if tc.apiCode != 0 {
				var apiErr *telegoapi.Error
				if !errors.As(err, &apiErr) || apiErr.ErrorCode != tc.apiCode {
					t.Fatal(err)
				}
			}
			if tc.apiCode == 429 {
				if delay, ok := ratelimit.RetryAfter(err); !ok || delay.Seconds() != 7 {
					t.Fatal(delay, ok)
				}
			}
		})
	}
}

func TestScreenEmptySendAndInvalidTarget(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		if _, ok := p["reply_markup"]; ok {
			t.Error("empty send included keyboard")
		}
		if p["chat_id"] != "@channel" || p["parse_mode"] != telego.ModeHTML {
			t.Error(p)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
	}))
	defer server.Close()
	bot := screenBot(t, server)
	screen := ui.Screen{Text: "<b>Ticket</b>", ParseMode: telego.ModeHTML}
	for _, target := range []ui.Target{{}, {ChatID: telego.ChatID{ID: 11}, MessageID: -1}, {ChatID: telego.ChatID{ID: 11}, MessageThreadID: -1}} {
		if id, err := screen.Show(t.Context(), bot, target); id != 0 || err == nil {
			t.Fatal(id, err)
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	if id, err := screen.Show(t.Context(), bot, ui.Target{ChatID: telego.ChatID{Username: "@channel"}}); id != 73 || err != nil || calls != 1 {
		t.Fatal(id, err, calls)
	}
}

func screenBot(t *testing.T, server *httptest.Server) *telego.Bot {
	t.Helper()
	caller, err := transport.New(transport.Options{Client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := telego.NewBot("123456:"+strings.Repeat("x", 35), telego.WithAPIServer(server.URL), telego.WithAPICaller(caller), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func ExampleScreen_Show() {
	// The fixture substitutes for the live Telegram API.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
	}))
	defer server.Close()
	bot, err := telego.NewBot("123456:"+strings.Repeat("x", 35), telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()), telego.WithDiscardLogger())
	if err != nil {
		panic(err)
	}
	target := ui.Target{ChatID: telego.ChatID{ID: 11}}
	screen := ui.Screen{Text: "Ticket open"}
	id, err := screen.Show(context.Background(), bot, target)
	if err != nil {
		panic(err)
	}
	target.MessageID = id
	screen.Text = "Ticket closed"
	id, err = screen.Show(context.Background(), bot, target)
	if err != nil {
		panic(err)
	}
	fmt.Println(id)
	// Output: 73
}
