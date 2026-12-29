package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

const token = "123456:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

func TestNewNativeBotDoesNotContactTelegram(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"fixture"}}`)
	}))
	defer srv.Close()
	client, err := bot.New(token, telego.WithAPIServer(srv.URL))
	if err != nil || client.Token() != token || calls.Load() != 0 {
		t.Fatal(client, err, calls.Load())
	}
	me, err := client.GetMe(t.Context())
	if err != nil || me.ID != 123456 || calls.Load() != 1 {
		t.Fatal(me, err, calls.Load())
	}
	if _, err := bot.New(""); !errors.Is(err, telego.ErrEmptyToken) {
		t.Fatal(err)
	}
	if _, err := bot.New(token, telego.WithAPIServer("")); err == nil {
		t.Fatal("accepted invalid native option")
	}
}

func TestDefaultClientDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"id":123456}}`)
	}))
	defer dest.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	client, err := bot.New(token, telego.WithAPIServer(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetMe(t.Context()); err == nil || redirected.Load() != 0 {
		t.Fatal(err, redirected.Load())
	}
}

func TestNativeOptionsCanOverrideDefaultCaller(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Telego's ordinary caller accepts a success envelope at an HTTP 4xx
		// status; the opt-in strict caller rejects it.
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"id":123456}}`)
	}))
	defer srv.Close()
	ordinary, err := bot.New(token, telego.WithAPIServer(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if me, err := ordinary.GetMe(t.Context()); err != nil || me.ID != 123456 {
		t.Fatal(me, err)
	}
	strict, err := transport.New(transport.Options{Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	client, err := bot.New(token, telego.WithAPIServer(srv.URL), telego.WithAPICaller(strict))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetMe(t.Context()); err == nil {
		t.Fatal("strict caller was not used")
	}
	client, err = bot.New(token, telego.WithAPIServer(srv.URL), telego.WithAPICaller(strict), telego.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	if me, err := client.GetMe(t.Context()); err != nil || me.ID != 123456 {
		t.Fatal(me, err)
	}
}

func TestRunPollingPreservesAcknowledgementAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	canceled := make(chan struct{})
	f := testkit.New(t)
	f.Expect("getUpdates",
		testkit.Result(t, []telego.Update{{UpdateID: 10}, {UpdateID: 11}}),
		testkit.Result(t, []telego.Update{{UpdateID: 11}}),
		func(_ http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
			close(canceled)
		},
	)
	root := &telegohandler.HandlerGroup{}
	var seen []int
	first := true
	root.Handle(func(_ *telegohandler.Context, u telego.Update) error {
		seen = append(seen, u.UpdateID)
		if u.UpdateID == 11 && first {
			first = false
			return errors.New("fixture transaction aborted")
		}
		return nil
	})
	if err := bot.RunPolling(ctx, f.Bot, root); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("in-flight long poll did not cancel")
	}
	var offsets []int
	for _, call := range f.Calls() {
		var p telego.GetUpdatesParams
		if call.Method != "getUpdates" {
			t.Fatalf("unexpected method: %s", call.Method)
		}
		if err := json.Unmarshal(call.Body, &p); err != nil {
			t.Fatal(err)
		}
		offsets = append(offsets, p.Offset)
	}
	if !reflect.DeepEqual(offsets, []int{0, 11, 12}) || !reflect.DeepEqual(seen, []int{10, 11, 11}) {
		t.Fatal(offsets, seen)
	}
}
