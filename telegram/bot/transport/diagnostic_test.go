package transport_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"

	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

func TestDiagnosticPreservesOriginalError(t *testing.T) {
	private := errors.New("customer text " + token)
	native := &telegoapi.Error{ErrorCode: 429, Description: private.Error(), Parameters: &telegoapi.ResponseParameters{RetryAfter: 7}}
	wrapped := fmt.Errorf("request %s: %w", token, native)
	if got := transport.Diagnostic(wrapped); got != "Telegram API 429: retry after 7s" {
		t.Fatal(got)
	}
	var apiErr *telegoapi.Error
	if !errors.As(wrapped, &apiErr) || apiErr != native || apiErr.Description != private.Error() {
		t.Fatal("original API error changed")
	}
	cause := &url.Error{Op: "Post", URL: "https://fixture.invalid/bot" + token, Err: private}
	if got := transport.Diagnostic(cause); got != "operation failed (*errors.errorString)" || !errors.Is(cause, private) {
		t.Fatal(got)
	}
	if got := transport.Diagnostic(&telegoapi.Error{ErrorCode: 403, Description: private.Error()}); got != "Telegram API 403" {
		t.Fatal(got)
	}
	if got := transport.Diagnostic(nil); got != "" {
		t.Fatal(got)
	}
}

func TestDiagnosticStandardCauses(t *testing.T) {
	var malformed any
	syntax := json.Unmarshal([]byte(`{"a":`), &malformed)
	var wrong int
	mismatch := json.Unmarshal([]byte(`"`+token+`"`), &wrong)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%s: %w", token, context.Canceled), "context canceled"},
		{fmt.Errorf("%s: %w", token, io.ErrUnexpectedEOF), "unexpected EOF"},
		{&net.OpError{Op: "connect " + token, Err: syscall.ECONNREFUSED}, syscall.ECONNREFUSED.Error()},
		{&net.DNSError{Err: token, Name: token, IsNotFound: true}, "DNS name not found"},
		{syntax, "invalid JSON at byte 5"},
		{mismatch, fmt.Sprintf("invalid JSON value at byte %d", len(token)+2)},
	} {
		got := transport.Diagnostic(tc.err)
		if got != tc.want || strings.Contains(got, token) {
			t.Fatalf("%T: %q want %q", tc.err, got, tc.want)
		}
	}
}

func TestDiagnosticStrictTransportFacts(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
		native     bool
	}{
		{502, token, "transport: unexpected HTTP status 502", false},
		{200, `{"ok":false,"error_code":429,"parameters":{"retry_after":7}}`, "transport: inconsistent Bot API envelope (HTTP 200)", false},
		{200, `{"ok":true`, "transport: invalid Bot API envelope (HTTP 200)", false},
		{429, `{"ok":false,"error_code":429,"parameters":{"retry_after":7},"description":"private ` + token + `"}`, "Telegram API 429: retry after 7s", true},
	} {
		t.Run(tc.want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			_, err := send(t.Context(), newBot(t, srv, transport.Options{}))
			var apiErr *telegoapi.Error
			if err == nil || errors.As(err, &apiErr) != tc.native || transport.Diagnostic(err) != tc.want {
				t.Fatalf("%v: %q", err, transport.Diagnostic(err))
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	_, err := send(t.Context(), newBot(t, server, transport.Options{}))
	if got := transport.Diagnostic(err); !strings.Contains(got, syscall.ECONNREFUSED.Error()) || strings.Contains(got, token) || !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatal(got, err)
	}
}
