package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/mymmrac/telego/telegoutil"
	"github.com/notrodans/noxrail/telegram/bot/command"
)

const token = "123456:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

func TestRegisterNativeCommands(t *testing.T) {
	bot, err := telego.NewBot(token)
	if err != nil {
		t.Fatal(err)
	}
	root := &telegohandler.HandlerGroup{}
	failure := errors.New("repository unavailable")
	var matched int
	set := command.Set{{
		BotCommand: telego.BotCommand{Command: "ticket", Description: "View ticket"},
		Handler: func(_ *telegohandler.Context, m telego.Message) error {
			matched++
			_, _, args := telegoutil.ParseCommand(m.Text)
			if len(args) != 1 {
				t.Errorf("incorrect args: %q", args)
			}
			return failure
		},
		Predicates: []telegohandler.Predicate{func(_ context.Context, u telego.Update) bool {
			return u.Message.From.ID == 7
		}},
	}}
	if err = set.Register(root, "my_bot"); err != nil {
		t.Fatal(err)
	}
	var fallback int
	root.Handle(func(*telegohandler.Context, telego.Update) error { fallback++; return nil })
	for _, tc := range []struct {
		text string
		user int64
		want error
	}{
		{"/ticket 42", 7, failure},
		{"/TICKET@MY_BOT 42", 7, failure},
		{"/ticket@other_bot 42", 7, nil},
		{"/ticket 42", 9, nil},
		{"/tickets 42", 7, nil},
		{"plain message", 7, nil},
	} {
		u := telego.Update{Message: &telego.Message{Text: tc.text, From: &telego.User{ID: tc.user}}}
		if err = root.HandleUpdate(t.Context(), bot, u); !errors.Is(err, tc.want) {
			t.Fatalf("%q: %v", tc.text, err)
		}
	}
	if err = root.HandleUpdate(t.Context(), bot, telego.Update{}); err != nil {
		t.Fatal(err)
	}
	if matched != 2 || fallback != 5 {
		t.Fatalf("matched=%d fallback=%d", matched, fallback)
	}
}

func TestRegistrationValidatesBeforeMutatingRouter(t *testing.T) {
	bot, err := telego.NewBot(token)
	if err != nil {
		t.Fatal(err)
	}
	good := command.Definition{
		BotCommand: telego.BotCommand{Command: "start", Description: "Start"},
		Handler: func(*telegohandler.Context, telego.Message) error {
			t.Error("partially registered route")
			return nil
		},
	}
	for _, bad := range []command.Definition{
		good,
		{BotCommand: telego.BotCommand{Command: "bad-command"}, Handler: good.Handler},
		{BotCommand: telego.BotCommand{Command: "other"}},
		{BotCommand: telego.BotCommand{Command: "other"}, Handler: good.Handler, Predicates: []telegohandler.Predicate{nil}},
	} {
		root := &telegohandler.HandlerGroup{}
		set := command.Set{good, bad}
		if err = set.Register(root, ""); err == nil {
			t.Fatal("invalid registration succeeded")
		}
		if err = root.HandleUpdate(t.Context(), bot, telego.Update{Message: &telego.Message{Text: "/start"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err = (command.Set{good}).Register(nil, ""); err == nil {
		t.Fatal("nil router accepted")
	}
}

func TestMenuTranslationAndNativeMetadata(t *testing.T) {
	set := command.Set{
		{BotCommand: telego.BotCommand{Command: "start", Description: "Start", IsEphemeral: true}, Translations: map[string]string{"ru": "Начать"}},
		{BotCommand: telego.BotCommand{Command: "help", Description: "Help"}},
	}
	want := []telego.BotCommand{
		{Command: "start", Description: "Начать", IsEphemeral: true},
		{Command: "help", Description: "Help"},
	}
	menu, err := set.Menu("ru")
	if err != nil || !reflect.DeepEqual(menu, want) {
		t.Fatalf("menu=%#v err=%v", menu, err)
	}
	menu, err = set.Menu("")
	if err != nil || menu[0].Description != "Start" {
		t.Fatalf("menu=%#v err=%v", menu, err)
	}
	for _, bad := range []command.Definition{
		{},
		{BotCommand: telego.BotCommand{Command: strings.Repeat("x", 33), Description: "x"}},
		{BotCommand: telego.BotCommand{Command: "Start", Description: "x"}},
		{BotCommand: telego.BotCommand{Command: "valid"}},
		{BotCommand: telego.BotCommand{Command: "valid", Description: strings.Repeat("я", 257)}},
		{BotCommand: telego.BotCommand{Command: "valid", Description: string([]byte{0xff})}},
		{BotCommand: telego.BotCommand{Command: "valid", Description: "x"}, Translations: map[string]string{"ru": ""}},
	} {
		if _, err = (command.Set{bad}).Menu("ru"); err == nil {
			t.Fatalf("accepted invalid definition %#v", bad)
		}
	}
	if _, err = set.Menu("ru-RU"); err == nil {
		t.Fatal("accepted invalid language")
	}
	large := make(command.Set, 101)
	for i := range large {
		large[i].BotCommand = telego.BotCommand{Command: "c" + strconv.Itoa(i), Description: "x"}
	}
	if _, err = large.Menu(""); err == nil {
		t.Fatal("accepted oversized menu")
	}
}

func TestSyncExplicitScopeAndLanguage(t *testing.T) {
	set := command.Set{{BotCommand: telego.BotCommand{Command: "start", Description: "Start"}, Translations: map[string]string{"ru": "Начать"}}}
	var calls []string
	var current []telego.BotCommand
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		calls = append(calls, method)
		var p struct {
			Scope        struct{ Type string }
			LanguageCode string              `json:"language_code"`
			Commands     []telego.BotCommand `json:"commands"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if p.Scope.Type != "all_private_chats" || p.LanguageCode != "ru" {
			t.Errorf("wrong scope/language: %#v", p)
		}
		var result any = true
		switch method {
		case "getMyCommands":
			if current == nil {
				result = []telego.BotCommand{}
			} else {
				result = current
			}
		case "setMyCommands":
			current = p.Commands
		case "deleteMyCommands":
			current = nil
		default:
			t.Errorf("unexpected method %s", method)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	bot, err := telego.NewBot(token, telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = set.Sync(t.Context(), bot, &telego.BotCommandScopeAllPrivateChats{Type: "all_private_chats"}, "ru"); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(current, []telego.BotCommand{{Command: "start", Description: "Начать"}}) {
		t.Fatal(current)
	}
	if err = (command.Set{}).Sync(t.Context(), bot, &telego.BotCommandScopeAllPrivateChats{Type: "all_private_chats"}, "ru"); err != nil {
		t.Fatal(err)
	}
	want := []string{"getMyCommands", "setMyCommands", "getMyCommands", "getMyCommands", "deleteMyCommands"}
	if !reflect.DeepEqual(calls, want) || current != nil {
		t.Fatalf("calls=%v current=%#v", calls, current)
	}
}

func TestSyncPreservesProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"Bad Request"}`)
	}))
	defer server.Close()
	bot, err := telego.NewBot(token, telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	set := command.Set{{BotCommand: telego.BotCommand{Command: "start", Description: "Start"}}}
	var apiErr *telegoapi.Error
	if err = set.Sync(t.Context(), bot, nil, ""); !errors.As(err, &apiErr) || apiErr.ErrorCode != http.StatusBadRequest {
		t.Fatalf("provider error discarded: %v", err)
	}
	if err = set.Sync(t.Context(), nil, nil, ""); err == nil {
		t.Fatal("nil bot accepted")
	}
}

func TestSyncRejectsInvalidMenuBeforeIO(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid menu reached Telegram")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	bot, err := telego.NewBot(token, telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	set := command.Set{{BotCommand: telego.BotCommand{Command: "start", Description: "Start"}}}
	if err := set.Sync(t.Context(), bot, nil, "ru-RU"); err == nil {
		t.Fatal("invalid language accepted")
	}
}

func ExampleSet_Menu() {
	set := command.Set{{
		BotCommand:   telego.BotCommand{Command: "start", Description: "Start"},
		Translations: map[string]string{"ru": "Начать"},
		Handler:      func(*telegohandler.Context, telego.Message) error { return nil },
	}}
	menu, err := set.Menu("ru")
	if err != nil {
		panic(err)
	}
	fmt.Printf("/%s — %s\n", menu[0].Command, menu[0].Description)
	// Output: /start — Начать
}

func ExampleSet_Register() {
	set := command.Set{{
		BotCommand: telego.BotCommand{Command: "ticket", Description: "View ticket"},
		Handler: func(_ *telegohandler.Context, message telego.Message) error {
			_, _, args := telegoutil.ParseCommand(message.Text)
			if len(args) != 1 {
				return nil // Application may respond with usage instructions.
			}
			if id, err := strconv.ParseInt(args[0], 10, 64); err == nil && id > 0 {
				fmt.Println(id)
			}
			return nil // Deliberately consume invalid arguments.
		},
	}}
	root := &telegohandler.HandlerGroup{}
	if err := set.Register(root, "my_bot"); err != nil {
		panic(err)
	}
	bot, err := telego.NewBot(token)
	if err != nil {
		panic(err)
	}
	if err := root.HandleUpdate(context.Background(), bot, telego.Update{Message: &telego.Message{Text: "/ticket@my_bot 42"}}); err != nil {
		panic(err)
	}
	// Output: 42
}
