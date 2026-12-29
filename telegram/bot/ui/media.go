package ui

import (
	"context"
	"errors"

	"github.com/mymmrac/telego"
)

// MediaScreen is the desired content of one non-inline media message. It
// supports native photo, video, animation, audio, document and live photo
// media. Use native methods for other message types and delivery options.
// The application owns the content and supplies fresh readers for uploads.
type MediaScreen struct {
	Media    telego.InputMedia
	Keyboard telego.InlineKeyboardMarkup
}

// Show sends or edits exactly once, like Screen.Show. An edit replaces the
// keyboard, including clearing an empty keyboard. An edit must return the
// requested message ID; a send must return a positive ID. Provider errors
// propagate unchanged; the caller decides whether to reconcile any uncertain
// effect. Inline messages and editing entire albums are not supported.
func (s MediaScreen) Show(ctx context.Context, bot *telego.Bot, target Target) (int, error) {
	if bot == nil || target.ChatID.String() == "" || target.MessageID < 0 || target.MessageThreadID < 0 {
		return 0, errors.New("ui: invalid media screen target")
	}
	var media telego.InputMedia
	var markup telego.ReplyMarkup
	if len(s.Keyboard.InlineKeyboard) != 0 {
		markup = &s.Keyboard
	}

	var message *telego.Message
	var err error
	switch value := s.Media.(type) {
	case *telego.InputMediaPhoto:
		if value == nil || !validMediaType(value.Type, telego.MediaTypePhoto) {
			return 0, errors.New("ui: invalid photo")
		}
		m := *value
		m.Type = telego.MediaTypePhoto
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendPhoto(ctx, &telego.SendPhotoParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				Photo: m.Media, Caption: m.Caption, ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				ShowCaptionAboveMedia: m.ShowCaptionAboveMedia, HasSpoiler: m.HasSpoiler, ReplyMarkup: markup,
			})
		}
	case *telego.InputMediaVideo:
		if value == nil || !validMediaType(value.Type, telego.MediaTypeVideo) {
			return 0, errors.New("ui: invalid video")
		}
		m := *value
		m.Type = telego.MediaTypeVideo
		m.Thumbnail, m.Cover = copyFile(m.Thumbnail), copyFile(m.Cover)
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendVideo(ctx, &telego.SendVideoParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				Video: m.Media, Thumbnail: m.Thumbnail, Cover: m.Cover, StartTimestamp: m.StartTimestamp,
				Caption: m.Caption, ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				Width: m.Width, Height: m.Height, Duration: m.Duration, SupportsStreaming: m.SupportsStreaming,
				ShowCaptionAboveMedia: m.ShowCaptionAboveMedia, HasSpoiler: m.HasSpoiler, ReplyMarkup: markup,
			})
		}
	case *telego.InputMediaAnimation:
		if value == nil || !validMediaType(value.Type, telego.MediaTypeAnimation) {
			return 0, errors.New("ui: invalid animation")
		}
		m := *value
		m.Type = telego.MediaTypeAnimation
		m.Thumbnail = copyFile(m.Thumbnail)
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendAnimation(ctx, &telego.SendAnimationParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				Animation: m.Media, Thumbnail: m.Thumbnail, Caption: m.Caption,
				ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				Width: m.Width, Height: m.Height, Duration: m.Duration,
				ShowCaptionAboveMedia: m.ShowCaptionAboveMedia, HasSpoiler: m.HasSpoiler, ReplyMarkup: markup,
			})
		}
	case *telego.InputMediaAudio:
		if value == nil || !validMediaType(value.Type, telego.MediaTypeAudio) {
			return 0, errors.New("ui: invalid audio")
		}
		m := *value
		m.Type = telego.MediaTypeAudio
		m.Thumbnail = copyFile(m.Thumbnail)
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendAudio(ctx, &telego.SendAudioParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				Audio: m.Media, Thumbnail: m.Thumbnail, Caption: m.Caption,
				ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				Duration: m.Duration, Performer: m.Performer, Title: m.Title, ReplyMarkup: markup,
			})
		}
	case *telego.InputMediaDocument:
		if value == nil || !validMediaType(value.Type, telego.MediaTypeDocument) {
			return 0, errors.New("ui: invalid document")
		}
		m := *value
		m.Type = telego.MediaTypeDocument
		m.Thumbnail = copyFile(m.Thumbnail)
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendDocument(ctx, &telego.SendDocumentParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				Document: m.Media, Thumbnail: m.Thumbnail, Caption: m.Caption,
				ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				DisableContentTypeDetection: m.DisableContentTypeDetection, ReplyMarkup: markup,
			})
		}
	case *telego.InputMediaLivePhoto:
		if value == nil || !validMediaType(value.Type, telego.MediaTypeLivePhoto) {
			return 0, errors.New("ui: invalid live photo")
		}
		m := *value
		m.Type = telego.MediaTypeLivePhoto
		media = &m
		if target.MessageID == 0 {
			message, err = bot.SendLivePhoto(ctx, &telego.SendLivePhotoParams{
				ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
				LivePhoto: m.Media, Photo: m.Photo, Caption: m.Caption,
				ParseMode: m.ParseMode, CaptionEntities: m.CaptionEntities,
				ShowCaptionAboveMedia: m.ShowCaptionAboveMedia, HasSpoiler: m.HasSpoiler, ReplyMarkup: markup,
			})
		}
	default:
		return 0, errors.New("ui: unsupported media screen type")
	}

	if target.MessageID > 0 {
		if s.Keyboard.InlineKeyboard == nil {
			s.Keyboard.InlineKeyboard = [][]telego.InlineKeyboardButton{}
		}
		message, err = bot.EditMessageMedia(ctx, &telego.EditMessageMediaParams{
			ChatID: target.ChatID, MessageID: target.MessageID,
			Media: media, ReplyMarkup: &s.Keyboard,
		})
	}
	if err != nil {
		return 0, err
	}
	if message == nil || message.MessageID <= 0 || target.MessageID > 0 && message.MessageID != target.MessageID {
		return 0, errors.New("ui: invalid media message receipt")
	}
	return message.MessageID, nil
}

func validMediaType(value, expected string) bool {
	return value == "" || value == expected
}

// Native Telego attaches nested file parameters by mutating their metadata.
func copyFile(file *telego.InputFile) *telego.InputFile {
	if file == nil {
		return nil
	}
	result := *file
	return &result
}
