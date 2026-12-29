package ui

import (
	"context"
	"errors"

	"github.com/mymmrac/telego"
)

// Screen is the desired text and inline keyboard of one ordinary bot message.
// The application owns the content, localization and current message identity.
// Use either ParseMode or Entities, as with native Telego parameters.
type Screen struct {
	Text               string
	ParseMode          string
	Entities           []telego.MessageEntity
	Keyboard           telego.InlineKeyboardMarkup
	LinkPreviewOptions *telego.LinkPreviewOptions
}

// Target identifies the destination. A zero MessageID sends a new message;
// a positive MessageID edits that message. MessageThreadID applies only to sends.
type Target struct {
	ChatID          telego.ChatID
	MessageThreadID int
	MessageID       int
}

// Show performs exactly one send or edit using the native bot. It returns the
// positive message ID from the receipt, requiring the requested ID for an edit.
// Editing always replaces the inline keyboard; an empty keyboard clears it.
// Provider errors are returned unchanged, including "message is not modified".
// It never falls back to sending, retries, or stores the message ID.
func (s Screen) Show(ctx context.Context, bot *telego.Bot, target Target) (int, error) {
	if target.ChatID.String() == "" || target.MessageID < 0 || target.MessageThreadID < 0 {
		return 0, errors.New("ui: invalid screen target")
	}
	if target.MessageID == 0 {
		p := &telego.SendMessageParams{
			ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
			Text: s.Text, ParseMode: s.ParseMode, Entities: s.Entities, LinkPreviewOptions: s.LinkPreviewOptions,
		}
		if len(s.Keyboard.InlineKeyboard) != 0 {
			p.ReplyMarkup = &s.Keyboard
		}
		m, err := bot.SendMessage(ctx, p)
		if err != nil {
			return 0, err
		}
		if m == nil || m.MessageID <= 0 {
			return 0, errors.New("ui: sendMessage: missing positive message ID")
		}
		return m.MessageID, nil
	}
	if s.Keyboard.InlineKeyboard == nil {
		s.Keyboard.InlineKeyboard = [][]telego.InlineKeyboardButton{}
	}
	m, err := bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID: target.ChatID, MessageID: target.MessageID,
		Text: s.Text, ParseMode: s.ParseMode, Entities: s.Entities, ReplyMarkup: &s.Keyboard, LinkPreviewOptions: s.LinkPreviewOptions,
	})
	if err != nil {
		return 0, err
	}
	if m == nil || m.MessageID != target.MessageID {
		return 0, errors.New("ui: editMessageText: receipt does not identify requested message")
	}
	return m.MessageID, nil
}
