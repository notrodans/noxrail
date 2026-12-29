package ui_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

func TestCalendarMonth(t *testing.T) {
	zone := time.FixedZone("fixture", 2*60*60)
	month := time.Date(2024, time.February, 17, 13, 0, 0, 0, zone)
	var dates []time.Time
	markup, err := ui.CalendarMonth(month, time.Monday, func(date time.Time) (telego.InlineKeyboardButton, error) {
		dates = append(dates, date)
		text, data := " ", "padding"
		if !date.IsZero() {
			text, data = strconv.Itoa(date.Day()), date.Format(time.DateOnly)
		}
		return telego.InlineKeyboardButton{Text: text, CallbackData: data}, nil
	})
	if err != nil || len(markup.InlineKeyboard) != 5 || len(dates) != 35 {
		t.Fatal(markup, err)
	}
	for _, row := range markup.InlineKeyboard {
		if len(row) != 7 {
			t.Fatal(row)
		}
	}
	for index, date := range dates {
		if index < 3 || index > 31 {
			if !date.IsZero() {
				t.Fatal(index, date)
			}
			continue
		}
		if date.Day() != index-2 || date.Location() != time.UTC || date.Hour() != 0 {
			t.Fatal(index, date)
		}
	}
	if markup.InlineKeyboard[4][3].CallbackData != "2024-02-29" {
		t.Fatal(markup)
	}
}

func TestCalendarMonthValidationAndRenderError(t *testing.T) {
	failure := errors.New("render error")
	render := func(time.Time) (telego.InlineKeyboardButton, error) {
		return telego.InlineKeyboardButton{}, failure
	}
	now := time.Now()
	for _, tc := range []struct {
		month time.Time
		week  time.Weekday
	}{
		{time.Time{}, time.Monday}, {now, time.Weekday(-1)}, {now, time.Weekday(7)},
	} {
		if _, err := ui.CalendarMonth(tc.month, tc.week, render); err == nil || errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
	if _, err := ui.CalendarMonth(now, time.Sunday, nil); err == nil {
		t.Fatal("nil renderer accepted")
	}
	if _, err := ui.CalendarMonth(now, time.Sunday, render); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
