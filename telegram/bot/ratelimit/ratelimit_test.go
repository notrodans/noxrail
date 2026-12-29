package ratelimit_test

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot/ratelimit"
)

func apiError(code, seconds int) *telegoapi.Error {
	return &telegoapi.Error{
		ErrorCode:  code,
		Parameters: &telegoapi.ResponseParameters{RetryAfter: seconds},
	}
}

func TestRetryAfter(t *testing.T) {
	var nilAPI *telegoapi.Error
	tests := []struct {
		name string
		err  error
		want time.Duration
	}{
		{"nil", nil, 0},
		{"typed nil", nilAPI, 0},
		{"unrelated", errors.New("429 retry after 10"), 0},
		{"wrong code", apiError(403, 10), 0},
		{"missing parameters", &telegoapi.Error{ErrorCode: 429}, 0},
		{"zero", apiError(429, 0), 0},
		{"negative", apiError(429, -1), 0},
		{"positive", apiError(429, 3), 3 * time.Second},
		{"wrapped", fmt.Errorf("send: %w", apiError(429, 60)), time.Minute},
	}
	if strconv.IntSize == 64 {
		seconds := int64(math.MaxInt64 / int64(time.Second))
		tests = append(tests, struct {
			name string
			err  error
			want time.Duration
		}{"overflow", apiError(429, int(seconds+1)), 0})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			delay, ok := ratelimit.RetryAfter(tc.err)
			if delay != tc.want || ok != (tc.want > 0) {
				t.Fatalf("delay=%v ok=%t want=%v", delay, ok, tc.want)
			}
		})
	}
}

func TestRetryAfterNativeBotAPIError(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = fmt.Fprint(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":33}}`)
	}))
	defer server.Close()
	bot, err := telego.NewBot("123456:"+strings.Repeat("x", 35), telego.WithAPIServer(server.URL), telego.WithHTTPClient(server.Client()), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	_, err = bot.SendMessage(t.Context(), &telego.SendMessageParams{ChatID: telego.ChatID{ID: 1}, Text: "fixture"})
	delay, ok := ratelimit.RetryAfter(err)
	if !ok || delay != 33*time.Second || calls != 1 {
		t.Fatalf("delay=%v ok=%t calls=%d err=%v", delay, ok, calls, err)
	}
}
