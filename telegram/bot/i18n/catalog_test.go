package i18n_test

import (
	"fmt"
	"testing"

	"github.com/notrodans/noxrail/telegram/bot/i18n"
)

func TestFallbackAndLocaleNormalization(t *testing.T) {
	messages := map[string]map[string]string{
		"en":      {"hello": "Hello", "bye": "Bye"},
		"pt":      {"hello": "Olá", "empty": ""},
		"pt-BR":   {"hello": "Oi"},
		"zh-Hant": {"hello": "你好"},
	}
	c, err := i18n.New("EN", messages)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		requested, key, locale, text string
		found                        bool
	}{
		{"PT_br", "hello", "pt-br", "Oi", true},
		{"pt-BR-x-local", "empty", "pt-br", "", true},
		{"pt-BR", "bye", "pt-br", "Bye", true},
		{"pt-PT", "hello", "pt", "Olá", true},
		{"zh-HANT-TW", "hello", "zh-hant", "你好", true},
		{"unknown", "hello", "en", "Hello", true},
		{"", "bye", "en", "Bye", true},
		{"en", "missing", "en", "", false},
	} {
		text, ok := c.Lookup(tc.requested, tc.key)
		if locale := c.Locale(tc.requested); locale != tc.locale || text != tc.text || ok != tc.found {
			t.Fatalf("%q.%q: locale=%s text=%q found=%t", tc.requested, tc.key, locale, text, ok)
		}
	}
	messages["en"]["hello"] = "mutated"
	delete(messages, "pt-BR")
	if text, _ := c.Lookup("en", "hello"); text != "Hello" {
		t.Fatal("catalog retains mutable input")
	}
	if text, _ := c.Lookup("pt-br", "hello"); text != "Oi" {
		t.Fatal("catalog retains mutable input")
	}
}

func TestInvalidCatalogs(t *testing.T) {
	for _, tc := range []struct {
		fallback string
		messages map[string]map[string]string
	}{
		{"", nil},
		{"en", nil},
		{"en", map[string]map[string]string{"en": nil, "": nil}},
		{"en", map[string]map[string]string{"en": nil, "EN": nil}},
	} {
		if _, err := i18n.New(tc.fallback, tc.messages); err == nil {
			t.Fatalf("accepted invalid catalog %#v", tc)
		}
	}
}

func ExampleCatalog_Lookup() {
	c, err := i18n.New("en", map[string]map[string]string{
		"en": {"greet": "Hello, %s"},
		"ru": {"greet": "Привет, %s"},
	})
	if err != nil {
		panic(err)
	}
	if greeting, ok := c.Lookup("ru-RU", "greet"); ok {
		fmt.Printf(greeting, "Alex")
	}
	// Output: Привет, Alex
}
