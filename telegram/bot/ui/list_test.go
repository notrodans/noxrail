package ui_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/callback"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

func TestPageBounds(t *testing.T) {
	for _, tc := range []struct {
		total, page, size int
		start, end, pages int
		invalid           bool
	}{
		{0, 0, 3, 0, 0, 1, false},
		{2, 0, 3, 0, 2, 1, false},
		{8, 1, 3, 3, 6, 3, false},
		{8, 2, 3, 6, 8, 3, false},
		{math.MaxInt, 1, math.MaxInt - 1, math.MaxInt - 1, math.MaxInt, 2, false},
		{-1, 0, 3, 0, 0, 0, true},
		{1, -1, 3, 0, 0, 0, true},
		{1, 0, 0, 0, 0, 0, true},
		{0, 1, 3, 0, 0, 0, true},
		{8, 3, 3, 0, 0, 0, true},
	} {
		start, end, pages, err := ui.PageBounds(tc.total, tc.page, tc.size)
		if (err != nil) != tc.invalid || start != tc.start || end != tc.end || pages != tc.pages {
			t.Fatalf("case %+v: bounds=(%d,%d,%d) err=%v", tc, start, end, pages, err)
		}
	}
}

func TestSelectionPage(t *testing.T) {
	page, _ := callback.Int("page")
	choice, _ := callback.Int64("choice")
	items := []ui.Choice[int64]{{Text: "One", Value: 1, Selected: true}, {Text: "Two", Value: 2, Selected: true}}
	keys, err := ui.SelectionPage(items, 1, 3, choice, page, []telego.InlineKeyboardButton{{Text: "Done", CallbackData: "done:1"}})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(keys)
	want := `{"inline_keyboard":[[{"text":"✓ One","callback_data":"choice:1"}],[{"text":"✓ Two","callback_data":"choice:2"}],[{"text":"‹","callback_data":"page:0"},{"text":"›","callback_data":"page:2"}],[{"text":"Done","callback_data":"done:1"}]]}`
	if err != nil || string(wire) != want {
		t.Fatal(string(wire), err)
	}
	if items[0].Text != "One" || !items[0].Selected {
		t.Fatal("selection mutated")
	}
	keys, err = ui.SelectionPage(nil, 0, 1, choice, page)
	wire, marshalErr := json.Marshal(keys)
	if err != nil || marshalErr != nil || string(wire) != `{"inline_keyboard":[]}` {
		t.Fatal(string(wire), err, marshalErr)
	}
	if _, err = ui.SelectionPage(items, 3, 3, choice, page); err == nil {
		t.Fatal("stale page accepted")
	}
	long, _ := callback.Int64(strings.Repeat("x", 62))
	if _, err = ui.SelectionPage([]ui.Choice[int64]{{Text: "bad", Value: 123}}, 0, 1, long, page); err == nil {
		t.Fatal("oversized item callback accepted")
	}
	if _, err = ui.SelectionPage(items, 0, 2, choice, callback.Codec[int]{}); err == nil {
		t.Fatal("invalid navigation codec accepted")
	}
}

func ExampleSelectionPage() {
	items := []ui.Choice[int]{
		{Text: "Green", Value: 11},
		{Text: "Red", Value: 12, Selected: true},
		{Text: "Blue", Value: 13},
	}
	page, _ := callback.Int("page")
	choice, _ := callback.Int("color")
	start, end, pages, _ := ui.PageBounds(len(items), 0, 2)
	keyboard, _ := ui.SelectionPage(items[start:end], 0, pages, choice, page)
	for _, row := range keyboard.InlineKeyboard {
		for _, button := range row {
			fmt.Println(button.Text, button.CallbackData)
		}
	}
	// Output:
	// Green color:11
	// ✓ Red color:12
	// › page:1
}
