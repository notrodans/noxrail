package ui_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/mymmrac/telego/telegoutil"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

func TestMediaScreenNativeWire(t *testing.T) {
	file := telego.InputFile{FileID: "fixture"}
	for _, tc := range []struct {
		method, field, mediaType string
		media                    telego.InputMedia
		custom                   string
	}{
		{"sendPhoto", "photo", "photo", &telego.InputMediaPhoto{Media: file, Caption: "Hello", HasSpoiler: true}, "has_spoiler"},
		{"sendVideo", "video", "video", &telego.InputMediaVideo{Media: file, Caption: "Hello", SupportsStreaming: true}, "supports_streaming"},
		{"sendAnimation", "animation", "animation", &telego.InputMediaAnimation{Media: file, Caption: "Hello", HasSpoiler: true}, "has_spoiler"},
		{"sendAudio", "audio", "audio", &telego.InputMediaAudio{Media: file, Caption: "Hello", Title: "Sample"}, "title"},
		{"sendDocument", "document", "document", &telego.InputMediaDocument{Media: file, Caption: "Hello", DisableContentTypeDetection: true}, "disable_content_type_detection"},
		{"sendLivePhoto", "live_photo", "live_photo", &telego.InputMediaLivePhoto{Media: file, Photo: telego.InputFile{FileID: "still"}, Caption: "Hello", HasSpoiler: true}, "has_spoiler"},
	} {
		t.Run(tc.mediaType, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var p map[string]any
				if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
					t.Error(err)
				}
				method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
				if p["chat_id"] != float64(42) {
					t.Errorf("chat: %#v", p)
				}
				if calls == 1 {
					if method != tc.method || p[tc.field] != "fixture" || p["caption"] != "Hello" || p[tc.custom] == nil || p["message_thread_id"] != float64(7) {
						t.Errorf("send: %s %#v", method, p)
					}
					if tc.mediaType == "live_photo" && p["photo"] != "still" {
						t.Error(p)
					}
					if _, ok := p["reply_markup"]; ok {
						t.Error("empty send keyboard included")
					}
				} else {
					m, ok := p["media"].(map[string]any)
					if !ok || method != "editMessageMedia" || m["type"] != tc.mediaType || m["media"] != "fixture" || m["caption"] != "Hello" || m[tc.custom] == nil || p["message_id"] != float64(73) {
						t.Errorf("edit: %s %#v", method, p)
					}
					if _, ok := p["message_thread_id"]; ok {
						t.Error("unexpected edit thread")
					}
					data, err := json.Marshal(p["reply_markup"])
					if err != nil || string(data) != `{"inline_keyboard":[]}` {
						t.Error(string(data), err)
					}
				}
				_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
			}))
			defer server.Close()
			before, _ := json.Marshal(tc.media)
			screen := ui.MediaScreen{Media: tc.media}
			target := ui.Target{ChatID: telego.ChatID{ID: 42}, MessageThreadID: 7}
			bot := screenBot(t, server)
			id, err := screen.Show(t.Context(), bot, target)
			if id != 73 || err != nil {
				t.Fatal(id, err)
			}
			target.MessageID = id
			id, err = screen.Show(t.Context(), bot, target)
			if id != 73 || err != nil || calls != 2 {
				t.Fatal(id, err, calls)
			}
			after, _ := json.Marshal(tc.media)
			if string(before) != string(after) || screen.Keyboard.InlineKeyboard != nil {
				t.Fatal("screen data mutated")
			}
		})
	}
}

func TestMediaScreenMultipartAndKeyboard(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		photo := "photo"
		if calls == 2 {
			photo = "fixture.jpg"
			if !strings.Contains(r.FormValue("media"), `"media":"attach://fixture.jpg"`) {
				t.Error(r.FormValue("media"))
			}
		}
		file, _, err := r.FormFile(photo)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = file.Close() }()
		content, err := io.ReadAll(file)
		if err != nil || string(content) != "photo fixture" {
			t.Error(string(content), err)
		}
		if value := r.FormValue("reply_markup"); !strings.Contains(value, `"callback_data":"next:2"`) {
			t.Error(value)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
	}))
	defer server.Close()
	bot := screenBot(t, server)
	target := ui.Target{ChatID: telego.ChatID{ID: 42}}
	for _, id := range []int{0, 73} {
		screen := ui.MediaScreen{
			Media:    &telego.InputMediaPhoto{Media: telegoutil.FileFromBytes([]byte("photo fixture"), "fixture.jpg")},
			Keyboard: telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{{Text: "Next", CallbackData: "next:2"}}}},
		}
		target.MessageID = id
		if receipt, err := screen.Show(t.Context(), bot, target); err != nil || receipt != 73 {
			t.Fatal(receipt, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestMediaScreenRejectsWithoutFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		messageID int
		status    int
		body      string
	}{
		{"missing", 0, 200, `{"ok":true,"result":{"message_id":0}}`},
		{"mismatch", 73, 200, `{"ok":true,"result":{"message_id":74}}`},
		{"boolean", 73, 200, `{"ok":true,"result":true}`},
		{"partial", 0, 200, `{"ok":true`},
		{"unchanged", 73, 400, `{"ok":false,"error_code":400,"description":"message is not modified"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			screen := ui.MediaScreen{Media: &telego.InputMediaPhoto{Media: telego.InputFile{FileID: "fixture"}}}
			id, err := screen.Show(t.Context(), screenBot(t, server), ui.Target{ChatID: telego.ChatID{ID: 42}, MessageID: tc.messageID})
			if id != 0 || err == nil || calls != 1 {
				t.Fatal(id, err, calls)
			}
			if tc.status == 400 {
				var apiErr *telegoapi.Error
				if !errors.As(err, &apiErr) || apiErr.ErrorCode != 400 {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestMediaScreenInvalidInput(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	bot := screenBot(t, server)
	target := ui.Target{ChatID: telego.ChatID{ID: 42}}
	for _, media := range []telego.InputMedia{
		nil, (*telego.InputMediaPhoto)(nil), (*telego.InputMediaVideo)(nil),
		(*telego.InputMediaAnimation)(nil), (*telego.InputMediaAudio)(nil),
		(*telego.InputMediaDocument)(nil), (*telego.InputMediaLivePhoto)(nil),
		&telego.InputMediaPhoto{Type: "video"},
		&telego.InputMediaVideo{Type: "photo"},
		&telego.InputMediaPhoto{},
	} {
		if _, err := (ui.MediaScreen{Media: media}).Show(t.Context(), bot, target); err == nil {
			t.Errorf("invalid media accepted: %T", media)
		}
	}
	screen := ui.MediaScreen{Media: &telego.InputMediaPhoto{Media: telego.InputFile{FileID: "fixture"}}}
	for _, target := range []ui.Target{{}, {ChatID: target.ChatID, MessageID: -1}, {ChatID: target.ChatID, MessageThreadID: -1}} {
		if _, err := screen.Show(t.Context(), bot, target); err == nil {
			t.Error("invalid target accepted")
		}
	}
	if _, err := screen.Show(t.Context(), nil, target); err == nil || calls != 0 {
		t.Fatal(err, calls)
	}
}

func TestMediaScreenNestedUploadsPreserveMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		var media map[string]any
		if err := json.Unmarshal([]byte(r.FormValue("media")), &media); err != nil {
			t.Error(err)
			return
		}
		for _, name := range []string{"thumbnail", "cover"} {
			attachment, ok := media[name].(string)
			if !ok || !strings.HasPrefix(attachment, "attach://") {
				t.Errorf("missing %s: %#v", name, media)
				continue
			}
			f, _, err := r.FormFile(strings.TrimPrefix(attachment, "attach://"))
			if err != nil {
				t.Error(err)
				continue
			}
			data, err := io.ReadAll(f)
			_ = f.Close()
			if err != nil || string(data) != name {
				t.Errorf("%s: %q %v", name, data, err)
			}
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":73}}`)
	}))
	defer server.Close()
	thumbnail := telegoutil.FileFromBytes([]byte("thumbnail"), "thumb.jpg")
	cover := telegoutil.FileFromBytes([]byte("cover"), "cover.jpg")
	media := &telego.InputMediaVideo{Media: telego.InputFile{FileID: "video"}, Thumbnail: &thumbnail, Cover: &cover}
	before, err := json.Marshal(media)
	if err != nil {
		t.Fatal(err)
	}
	id, err := (ui.MediaScreen{Media: media}).Show(t.Context(), screenBot(t, server), ui.Target{ChatID: telego.ChatID{ID: 42}, MessageID: 73})
	if err != nil || id != 73 {
		t.Fatal(id, err)
	}
	after, err := json.Marshal(media)
	if err != nil || string(before) != string(after) {
		t.Fatalf("nested input metadata changed: %s -> %s (%v)", before, after, err)
	}
}
