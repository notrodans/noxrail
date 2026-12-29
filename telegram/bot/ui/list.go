package ui

import (
	"errors"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/callback"
)

// PageBounds calculates the half-open slice for a zero-based page of a local
// collection. An empty collection has one empty page. Invalid or stale page
// indexes return an error instead of silently choosing another page.
func PageBounds(total, page, size int) (start, end, pages int, err error) {
	if total < 0 || page < 0 || size <= 0 {
		return 0, 0, 0, errors.New("ui: invalid page")
	}
	pages = total / size
	if total%size != 0 {
		pages++
	}
	pages = max(1, pages)
	if page >= pages {
		return 0, 0, 0, errors.New("ui: invalid page")
	}
	start = page * size
	return start, start + min(size, total-start), pages, nil
}

// SelectionPage composes the choices of an already loaded page, navigation,
// and optional native footer rows. Selected choices render with checkmarks.
// The caller owns selection state, authorization, data queries and page count.
// Use distinct callback namespaces for choices and navigation.
func SelectionPage[T any](choices []Choice[T], page, pages int, choiceCodec callback.Codec[T], pageCodec callback.Codec[int], footer ...[]telego.InlineKeyboardButton) (telego.InlineKeyboardMarkup, error) {
	keys, err := Selection(choices, choiceCodec)
	if err != nil {
		return telego.InlineKeyboardMarkup{}, err
	}
	nav, err := Pagination(page, pages, pageCodec)
	if err != nil {
		return telego.InlineKeyboardMarkup{}, err
	}
	keys.InlineKeyboard = append(keys.InlineKeyboard, nav.InlineKeyboard...)
	keys.InlineKeyboard = append(keys.InlineKeyboard, footer...)
	return keys, nil
}
