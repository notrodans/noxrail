package callback_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/callback"
	"github.com/notrodans/noxrail/telegram/bot/ingress"
	"github.com/notrodans/noxrail/telegram/bot/ingress/polling"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
)

func TestInt64(t *testing.T) {
	codec, err := callback.Int64("close")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int64{math.MinInt64, -1, 0, 5_000_000_000, math.MaxInt64} {
		b, err := codec.Button("Close", n)
		if err != nil || b.CallbackData != fmt.Sprintf("close:%d", n) {
			t.Fatal(b, err)
		}
		got, err := codec.Decode(b.CallbackData)
		if err != nil || got != n {
			t.Fatal(got, err)
		}
	}
	for _, bad := range []string{"close", "close:", "close:9223372036854775808", "close:1:2", "close:bad", "end:1"} {
		if _, err := codec.Decode(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := callback.Int64("invalid:prefix"); err == nil {
		t.Fatal("accepted invalid namespace")
	}
}

func TestRegisteredCallbackAcknowledgesOnlyHandledInput(t *testing.T) {
	codec, err := callback.Int64("close")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	failure := errors.New("transaction aborted")
	var handled, fallback int
	codec.Register(root, func(_ *telegohandler.Context, _ telego.CallbackQuery, id int64) error {
		handled++
		if id == 2 {
			return failure
		}
		return nil
	}, func(_ context.Context, u telego.Update) bool { return u.CallbackQuery.From.ID == 11 })
	root.Handle(func(*telegohandler.Context, telego.Update) error { fallback++; return nil })
	dispatch := ingress.Native(bot, root)
	update := func(id int, actor int64, data string) telego.Update {
		return telego.Update{UpdateID: id, CallbackQuery: &telego.CallbackQuery{Data: data, From: telego.User{ID: actor}}}
	}
	batch := []telego.Update{update(11, 11, "close:bad"), update(12, 11, "close:1"), update(13, 12, "close:1"), update(14, 11, "menu"), update(15, 11, "close:2"), update(16, 11, "close:3")}
	next, failed, err := polling.DispatchBatch(t.Context(), dispatch, batch, 11)
	if next != 15 || failed != 15 || !errors.Is(err, failure) || handled != 2 || fallback != 2 {
		t.Fatalf("next=%d failed=%d err=%v handled=%d fallback=%d", next, failed, err, handled, fallback)
	}
	h, err := webhook.New(dispatch, webhook.Options{Secret: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data   string
		status int
	}{{"close:bad", 200}, {"close:2", 500}, {"close:3", 200}} {
		body := fmt.Sprintf(`{"update_id":101,"callback_query":{"id":"a","from":{"id":11},"data":%q}}`, tc.data)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/telegram", strings.NewReader(body))
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "fixture")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: status=%d want=%d", tc.data, w.Code, tc.status)
		}
	}
	if handled != 4 || fallback != 2 {
		t.Fatal(handled, fallback)
	}
}

func TestExplicitHandlerPreservesInvalidPolicy(t *testing.T) {
	codec, err := callback.Int64("close")
	if err != nil {
		t.Fatal(err)
	}
	q := telego.CallbackQuery{Data: "close:bad"}
	fn := func(*telegohandler.Context, telego.CallbackQuery, int64) error {
		t.Fatal("malformed payload invoked handler")
		return nil
	}
	if err := codec.Handler(fn, nil)(nil, q); err == nil {
		t.Fatal("legacy nil invalid handler consumed decode error")
	}
	failure := errors.New("feedback failure")
	if err := codec.Handler(fn, func(*telegohandler.Context, telego.CallbackQuery, error) error {
		return failure
	})(nil, q); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestRegisterRejectsUninitializedCodec(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registered uninitialized codec")
		}
	}()
	var codec callback.Codec[int64]
	codec.Register(&telegohandler.HandlerGroup{}, func(*telegohandler.Context, telego.CallbackQuery, int64) error {
		return nil
	})
}

func ExampleCodec_Register() {
	codec, err := callback.Int64("close")
	if err != nil {
		panic(err)
	}
	root := &telegohandler.HandlerGroup{}
	codec.Register(root, func(_ *telegohandler.Context, _ telego.CallbackQuery, id int64) error {
		// Validate the current actor and ticket before performing any mutation.
		fmt.Println(id)
		return nil
	})
	button, err := codec.Button("Close", 5_000_000_000)
	if err != nil {
		panic(err)
	}
	fmt.Println(button.CallbackData)
	bot, err := telego.NewBot("123456:" + strings.Repeat("x", 35))
	if err != nil {
		panic(err)
	}
	if err := root.HandleUpdate(context.Background(), bot, telego.Update{CallbackQuery: &telego.CallbackQuery{Data: button.CallbackData}}); err != nil {
		panic(err)
	}
	// Output:
	// close:5000000000
	// 5000000000
}

func TestSimpleCodecs(t *testing.T) {
	text, err := callback.String("label")
	if err != nil {
		t.Fatal(err)
	}
	wire, err := text.Encode("a:b")
	if err != nil || wire != "label:a:b" {
		t.Fatal(wire, err)
	}
	if value, err := text.Decode(wire); err != nil || value != "a:b" {
		t.Fatal(value, err)
	}
	empty, err := callback.Empty("begin")
	if err != nil {
		t.Fatal(err)
	}
	wire, err = empty.Encode(struct{}{})
	if err != nil || wire != "begin:" {
		t.Fatal(wire, err)
	}
	if _, err = empty.Decode(wire); err != nil {
		t.Fatal(err)
	}
	if _, err = empty.Decode("begin:unexpected"); err == nil {
		t.Fatal("unexpected value accepted")
	}
}
