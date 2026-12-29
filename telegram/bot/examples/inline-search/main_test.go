package main

import (
	"encoding/json"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/testkit"
)

func TestInlinePagination(t *testing.T) {
	f := testkit.New(t)
	root := newRouter([]phrase{{"a", "A", "alpha"}, {"b", "B", "beta"}, {"c", "C", "gamma"}})
	for _, tc := range []struct {
		query, offset, next string
		count               int
	}{
		{"", "", "1", 2}, {"", "1", "", 1}, {"", "bad", "", 0}, {"", "99", "", 0}, {"beta", "", "", 1},
	} {
		f.Expect("answerInlineQuery", testkit.Result(t, true))
		q := &telego.InlineQuery{ID: "fixture", Query: tc.query, Offset: tc.offset}
		if err := root.HandleUpdate(t.Context(), f.Bot, telego.Update{InlineQuery: q}); err != nil {
			t.Fatal(err)
		}
		calls := f.Calls()
		var reply struct {
			Results    []json.RawMessage
			NextOffset string `json:"next_offset"`
		}
		if err := json.Unmarshal(calls[len(calls)-1].Body, &reply); err != nil || len(reply.Results) != tc.count || reply.Results == nil || reply.NextOffset != tc.next {
			t.Fatal(reply, err)
		}
	}
}
