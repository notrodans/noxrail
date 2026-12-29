package testkit_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/mymmrac/telego/telegoutil"
	"github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/ratelimit"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

// A bot test uses the same native router and SDK as the application.
func TestNativeHandler(t *testing.T) {
	f := testkit.New(t)
	f.Expect("sendMessage", testkit.Result(t, telego.Message{MessageID: 42}))
	root := &telegohandler.HandlerGroup{}
	root.HandleMessage(func(c *telegohandler.Context, m telego.Message) error {
		_, err := c.Bot().SendMessage(c, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: m.Chat.ID},
			Text:   "Welcome",
		})
		return err
	}, telegohandler.CommandEqual("start"))

	update := telego.Update{
		UpdateID: 1,
		Message:  &telego.Message{Chat: telego.Chat{ID: 13}, Text: "/start"},
	}
	if err := root.HandleUpdate(t.Context(), f.Bot, update); err != nil {
		t.Fatal(err)
	}
	calls := f.Calls()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatal(calls)
	}
	var p telego.SendMessageParams
	if err := json.Unmarshal(calls[0].Body, &p); err != nil || p.ChatID.ID != 13 || p.Text != "Welcome" {
		t.Fatal(p, err)
	}
	// Captured results are immutable from the fixture's point of view.
	calls[0].Body[0] = 'x'
	calls[0].Header.Set("Content-Type", "mutated")
	if fresh := f.Calls(); fresh[0].Body[0] != '{' || fresh[0].Header.Get("Content-Type") != "application/json" {
		t.Fatal(fresh)
	}
}

func TestStrictCallerRejectionsAndFIFO(t *testing.T) {
	f := testkit.New(t)
	f.Expect("sendMessage",
		testkit.Reject(t, telegoapi.Error{
			ErrorCode: 429, Description: "Too Many Requests",
			Parameters: &telegoapi.ResponseParameters{RetryAfter: 3},
		}),
		testkit.Result(t, telego.Message{MessageID: 99}),
		testkit.Reply(http.StatusBadGateway, "gateway failure"),
	)
	strict, err := transport.New(transport.Options{})
	if err != nil {
		t.Fatal(err)
	}
	client, err := bot.New(f.Bot.Token(), telego.WithAPIServer(f.URL()), telego.WithAPICaller(strict))
	if err != nil {
		t.Fatal(err)
	}
	p := &telego.SendMessageParams{ChatID: telego.ChatID{ID: 1}, Text: "fixture"}
	if _, err := client.SendMessage(t.Context(), p); err == nil {
		t.Fatal("accepted rate limit")
	} else if delay, ok := ratelimit.RetryAfter(err); !ok || delay != 3*time.Second {
		t.Fatal(delay, ok, err)
	}
	if msg, err := client.SendMessage(t.Context(), p); err != nil || msg.MessageID != 99 {
		t.Fatal(msg, err)
	}
	if _, err := client.SendMessage(t.Context(), p); err == nil {
		t.Fatal("accepted proxy error")
	}
	if calls := f.Calls(); len(calls) != 3 {
		t.Fatal(calls)
	}
}

func TestMultipartWireCapture(t *testing.T) {
	f := testkit.New(t)
	response := testkit.Result(t, telego.Message{MessageID: 21})
	f.Expect("sendDocument", func(w http.ResponseWriter, r *http.Request) {
		// The custom script receives a readable body even after capture.
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		if got, err := readMultipart(reader); err != nil || !reflect.DeepEqual(got, map[string]string{
			"chat_id": "5", "document": "contents",
		}) {
			t.Error(got, err)
			return
		}
		response(w, r)
	})
	_, err := f.Bot.SendDocument(t.Context(), &telego.SendDocumentParams{
		ChatID:   telego.ChatID{ID: 5},
		Document: telegoutil.FileFromReader(strings.NewReader("contents"), "fixture.txt"),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := f.Calls()
	if len(calls) != 1 || calls[0].Method != "sendDocument" {
		t.Fatal(calls)
	}
	_, params, err := mime.ParseMediaType(calls[0].Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := readMultipart(multipart.NewReader(bytes.NewReader(calls[0].Body), params["boundary"]))
	if err != nil || got["document"] != "contents" || got["chat_id"] != "5" {
		t.Fatal(got, err)
	}
}

func readMultipart(r *multipart.Reader) (map[string]string, error) {
	got := map[string]string{}
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return got, nil
		}
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, err
		}
		got[part.FormName()] = string(data)
	}
}

func TestConcurrentCallsAndSnapshots(t *testing.T) {
	f := testkit.New(t)
	const n = 16
	for range n {
		f.Expect("getMe", testkit.Result(t, telego.User{ID: 123456, IsBot: true}))
		f.Expect("sendMessage", testkit.Result(t, telego.Message{MessageID: 42}))
	}
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			if _, err := f.Bot.GetMe(t.Context()); err != nil {
				t.Error(err)
			}
			_ = f.Calls()
		})
		wg.Go(func() {
			_, err := f.Bot.SendMessage(t.Context(), &telego.SendMessageParams{ChatID: telego.ChatID{ID: 1}, Text: "fixture"})
			if err != nil {
				t.Error(err)
			}
			_ = f.Calls()
		})
	}
	wg.Wait()
	if err := f.Verify(); err != nil || len(f.Calls()) != 2*n {
		t.Fatal(err, len(f.Calls()))
	}
}

func TestLostResponse(t *testing.T) {
	f := testkit.New(t)
	f.Expect("sendMessage", func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	})
	_, err := f.Bot.SendMessage(t.Context(), &telego.SendMessageParams{
		ChatID: telego.ChatID{ID: 1}, Text: "fixture",
	})
	if err == nil || len(f.Calls()) != 1 {
		t.Fatal(err, f.Calls())
	}
}
