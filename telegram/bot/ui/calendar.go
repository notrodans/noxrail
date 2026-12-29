package ui

import (
	"errors"
	"time"

	"github.com/mymmrac/telego"
)

// CalendarMonth renders a month as rows of seven native buttons. Render receives
// a civil date represented at UTC midnight, or zero for padding before/after the
// month. The supplied month's location determines its year and month. The application chooses every button, including padding, selected dates
// and callback encoding. Headers and navigation remain ordinary native rows.
func CalendarMonth(month time.Time, weekStart time.Weekday, render func(time.Time) (telego.InlineKeyboardButton, error)) (telego.InlineKeyboardMarkup, error) {
	if month.IsZero() || weekStart < time.Sunday || weekStart > time.Saturday || render == nil {
		return telego.InlineKeyboardMarkup{}, errors.New("ui: invalid calendar month")
	}
	year, m, _ := month.Date()
	location := time.UTC
	first := time.Date(year, m, 1, 0, 0, 0, 0, location)
	days := time.Date(year, m+1, 0, 0, 0, 0, 0, location).Day()
	leading := (int(first.Weekday()) - int(weekStart) + 7) % 7
	weeks := (leading + days + 6) / 7
	rows := make([][]telego.InlineKeyboardButton, 0, weeks)
	for week := range weeks {
		row := make([]telego.InlineKeyboardButton, 0, 7)
		for column := range 7 {
			day := week*7 + column - leading + 1
			var date time.Time
			if day > 0 && day <= days {
				date = time.Date(year, m, day, 0, 0, 0, 0, location)
			}
			button, err := render(date)
			if err != nil {
				return telego.InlineKeyboardMarkup{}, err
			}
			row = append(row, button)
		}
		rows = append(rows, row)
	}
	return telego.InlineKeyboardMarkup{InlineKeyboard: rows}, nil
}
