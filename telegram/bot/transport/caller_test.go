package transport_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/mymmrac/telego/telegoutil"
	"github.com/notrodans/noxrail/telegram/bot/ratelimit"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

const token = "123456:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
const success = `{"ok":true,"result":{"message_id":42}}`

func newBot(t *testing.T, server *httptest.Server, opts transport.Options) *telego.Bot {
	t.Helper()
	caller, err := transport.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := telego.NewBot(token, telego.WithAPIServer(server.URL),
		telego.WithAPICaller(caller), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func send(ctx context.Context, bot *telego.Bot) (*telego.Message, error) {
	return bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID: telego.ChatID{ID: 1}, Text: "fixture",
	})
}

func TestBotAPIEnvelope(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		success bool
		code    int
		delay   time.Duration
	}{
		{"success", 200, success, true, 0, 0},
		{"success with description", 200, `{"ok":true,"result":{"message_id":42},"description":"warning"}`, true, 0, 0},
		{"bad request", 400, `{"ok":false,"error_code":400,"description":"Bad Request"}`, false, 400, 0},
		{"blocked", 403, `{"ok":false,"error_code":403,"description":"Forbidden"}`, false, 403, 0},
		{"rate limit", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":33}}`, false, 429, 33 * time.Second},
		{"rate limit without delay", 429, `{"ok":false,"error_code":429}`, false, 429, 0},
		{"misleading success status", 200, `{"ok":false,"error_code":429,"parameters":{"retry_after":33}}`, false, 0, 0},
		{"mismatched error code", 403, `{"ok":false,"error_code":429,"parameters":{"retry_after":33}}`, false, 0, 0},
		{"missing ok", 429, `{"error_code":429,"parameters":{"retry_after":33}}`, false, 0, 0},
		{"null ok", 429, `{"ok":null,"error_code":429}`, false, 0, 0},
		{"missing code", 429, `{"ok":false}`, false, 0, 0},
		{"unexpected success", 403, success, false, 0, 0},
		{"contradictory code", 200, `{"ok":true,"result":{"message_id":42},"error_code":403}`, false, 0, 0},
		{"contradictory parameters", 200, `{"ok":true,"result":{"message_id":42},"parameters":{"retry_after":33}}`, false, 0, 0},
		{"contradictory result", 403, `{"ok":false,"error_code":403,"result":true}`, false, 0, 0},
		{"missing result", 200, `{"ok":true}`, false, 0, 0},
		{"null result", 200, `{"ok":true,"result":null}`, false, 0, 0},
		{"proxy error", 502, success, false, 0, 0},
		{"server rate limit", 503, `{"ok":false,"error_code":429,"parameters":{"retry_after":33}}`, false, 0, 0},
		{"invalid JSON", 200, `{"ok":true`, false, 0, 0},
		{"trailing JSON", 200, success + `{}`, false, 0, 0},
		{"null envelope", 200, `null`, false, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/bot"+token+"/sendMessage" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				var params telego.SendMessageParams
				if err := json.NewDecoder(r.Body).Decode(&params); err != nil || params.ChatID.ID != 1 || params.Text != "fixture" {
					t.Errorf("unexpected parameters: %+v, %v", params, err)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			msg, err := send(t.Context(), newBot(t, server, transport.Options{}))
			if tc.success {
				if err != nil || msg == nil || msg.MessageID != 42 {
					t.Fatalf("message=%+v err=%v", msg, err)
				}
			} else if err == nil {
				t.Fatal("expected failure")
			}
			var apiErr *telegoapi.Error
			if got := errors.As(err, &apiErr); got != (tc.code != 0) || got && apiErr.ErrorCode != tc.code {
				t.Fatalf("native API error=%v, expected code=%d; err=%v", apiErr, tc.code, err)
			}
			if delay, ok := ratelimit.RetryAfter(err); delay != tc.delay || ok != (tc.delay > 0) {
				t.Fatalf("delay=%v ok=%v expected=%v", delay, ok, tc.delay)
			}
			if calls.Load() != 1 {
				t.Fatalf("requests=%d, expected one", calls.Load())
			}
		})
	}
}

func TestResponseLimit(t *testing.T) {
	for _, size := range []int{len(success), len(success) - 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.(http.Flusher).Flush() // chunked response, no known Content-Length
				_, _ = io.WriteString(w, success)
			}))
			defer server.Close()
			msg, err := send(t.Context(), newBot(t, server, transport.Options{MaxResponseBytes: int64(size)}))
			if size == len(success) {
				if err != nil || msg == nil || msg.MessageID != 42 {
					t.Fatalf("message=%+v err=%v", msg, err)
				}
			} else if err == nil {
				t.Fatal("accepted oversized response")
			}
		})
	}
}

func TestNoRedirect(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var redirected atomic.Int32
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				redirected.Add(1)
				_, _ = io.WriteString(w, success)
			}))
			defer destination.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, destination.URL, status)
			}))
			defer server.Close()
			client := server.Client()
			_, err := send(t.Context(), newBot(t, server, transport.Options{Client: client}))
			if err == nil || redirected.Load() != 0 || client.CheckRedirect != nil {
				t.Fatalf("err=%v redirected=%d client mutated=%t", err, redirected.Load(), client.CheckRedirect != nil)
			}
		})
	}
}

func TestMultipart(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.ContentLength != -1 {
			t.Errorf("expected streaming upload; content length=%d", r.ContentLength)
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		values := map[string]string{}
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Error(err)
				return
			}
			data, err := io.ReadAll(part)
			if err != nil {
				t.Error(err)
				return
			}
			values[part.FormName()] = string(data)
			if part.FormName() == "document" && part.FileName() != "fixture.txt" {
				t.Errorf("filename=%q", part.FileName())
			}
			_ = part.Close()
		}
		if values["chat_id"] != "1" || values["document"] != "streamed fixture" {
			t.Errorf("unexpected multipart values: %v", values)
		}
		_, _ = io.WriteString(w, success)
	}))
	defer server.Close()
	bot := newBot(t, server, transport.Options{})
	msg, err := bot.SendDocument(t.Context(), &telego.SendDocumentParams{
		ChatID:   telego.ChatID{ID: 1},
		Document: telegoutil.FileFromReader(strings.NewReader("streamed fixture"), "fixture.txt"),
	})
	if err != nil || msg == nil || msg.MessageID != 42 || calls.Load() != 1 {
		t.Fatalf("message=%+v requests=%d err=%v", msg, calls.Load(), err)
	}
}

func TestCanceledRequest(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bot := newBot(t, server, transport.Options{})
	done := make(chan error, 1)
	go func() {
		_, err := send(ctx, bot)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), token) {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request did not stop")
	}
}

func TestTokenRedaction(t *testing.T) {
	t.Run("transport failure", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		}))
		defer server.Close()
		_, err := send(t.Context(), newBot(t, server, transport.Options{}))
		if err == nil || strings.Contains(err.Error(), token) {
			t.Fatalf("transport error leaks token or is absent: %v", err)
		}
	})
	t.Run("native error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": r.URL.Path + " " + url.QueryEscape(token) + " " + strings.ReplaceAll(url.QueryEscape(token), "%3A", "%3a")})
		}))
		defer server.Close()
		_, err := send(t.Context(), newBot(t, server, transport.Options{}))
		var apiErr *telegoapi.Error
		if !errors.As(err, &apiErr) || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), url.QueryEscape(token)) || strings.Contains(err.Error(), strings.ReplaceAll(url.QueryEscape(token), "%3A", "%3a")) {
			t.Fatalf("native error leaks token or is absent: %v", err)
		}
	})
}

func TestOptionsAndInvalidRequests(t *testing.T) {
	var zero transport.Caller
	if _, err := zero.Call(t.Context(), "", nil); err == nil {
		t.Error("zero caller accepted a request")
	}
	for _, size := range []int64{-1, math.MaxInt64} {
		if _, err := transport.New(transport.Options{MaxResponseBytes: size}); err == nil {
			t.Errorf("accepted invalid limit %d", size)
		}
	}
	caller, err := transport.New(transport.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []*telegoapi.RequestData{nil, {}} {
		if _, err := caller.Call(t.Context(), "http://example.invalid/bot"+token+"/sendMessage", data); err == nil {
			t.Error("accepted missing body")
		}
	}
	if _, err := caller.Call(t.Context(), "://"+token, &telegoapi.RequestData{BodyRaw: []byte("{}")}); err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("unexpected error: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCustomClientFailure(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("custom client must own request")
	}))
	defer server.Close()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.GetBody != nil {
			t.Error("request body must not be replayable")
		}
		_ = r.Body.Close()
		return nil, fmt.Errorf("proxy failed for %s", r.URL)
	})}
	_, err := send(t.Context(), newBot(t, server, transport.Options{Client: client}))
	if err == nil || strings.Contains(err.Error(), token) || requests != 1 {
		t.Fatalf("err=%v requests=%d", err, requests)
	}
}

func TestTruncatedResponseAndDeadline(t *testing.T) {
	t.Run("truncated", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, success)
		}))
		defer server.Close()
		_, err := send(t.Context(), newBot(t, server, transport.Options{}))
		if !errors.Is(err, io.ErrUnexpectedEOF) || calls.Load() != 1 {
			t.Fatalf("err=%v requests=%d", err, calls.Load())
		}
	})
	t.Run("deadline", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		}))
		defer server.Close()
		client := &http.Client{Timeout: 50 * time.Millisecond}
		_, err := send(t.Context(), newBot(t, server, transport.Options{Client: client}))
		if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), token) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestMigrationParameters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"migrated","parameters":{"migrate_to_chat_id":-1001234567890}}`)
	}))
	defer server.Close()
	_, err := send(t.Context(), newBot(t, server, transport.Options{}))
	var apiErr *telegoapi.Error
	if !errors.As(err, &apiErr) || apiErr.Parameters == nil || apiErr.Parameters.MigrateToChatID != -1001234567890 || apiErr.Description != "migrated" {
		t.Fatalf("native API parameters missing: %v", err)
	}
}

func TestNativeResultShapes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			_, _ = io.WriteString(w, `{"ok":true,"result":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	defer server.Close()
	bot := newBot(t, server, transport.Options{})
	if updates, err := bot.GetUpdates(t.Context(), &telego.GetUpdatesParams{}); err != nil || len(updates) != 0 {
		t.Fatalf("updates=%v err=%v", updates, err)
	}
	if err := bot.DeleteMessage(t.Context(), &telego.DeleteMessageParams{ChatID: telego.ChatID{ID: 1}, MessageID: 42}); err != nil {
		t.Fatal(err)
	}
	// Inline edits return a boolean. Telego's native decoder may allocate a
	// zero Message before decoding that boolean; preserve native behavior.
	native, err := telego.NewBot(token, telego.WithAPIServer(server.URL),
		telego.WithHTTPClient(server.Client()), telego.WithDiscardLogger())
	if err != nil {
		t.Fatal(err)
	}
	params := &telego.EditMessageTextParams{InlineMessageID: "fixture", Text: "edited"}
	want, err := native.EditMessageText(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bot.EditMessageText(t.Context(), params)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("inline result differs from native caller: err=%v", err)
	}
}

func TestSocketFailurePreservesCause(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("closed server received a request")
	}))
	server.Close()
	_, err := send(t.Context(), newBot(t, server, transport.Options{}))
	var opErr *net.OpError
	var syscallErr *os.SyscallError
	var urlErr *url.Error
	if !errors.Is(err, syscall.ECONNREFUSED) || !errors.As(err, &opErr) || !errors.As(err, &syscallErr) {
		t.Fatalf("socket cause was lost: %v", err)
	}
	if errors.As(err, &urlErr) || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), syscall.ECONNREFUSED.Error()) {
		t.Fatalf("credential-bearing or incomplete diagnostic: %v", err)
	}
}

func TestDNSFailurePreservesCause(t *testing.T) {
	for _, tc := range []struct {
		name string
		dns  *net.DNSError
		want string
	}{
		{"not found", &net.DNSError{Err: "fixture", Name: "fixture.invalid", IsNotFound: true}, "DNS name not found"},
		{"timeout", &net.DNSError{Err: "fixture", Name: "fixture.invalid", IsTimeout: true}, "DNS lookup timed out"},
		{"temporary", &net.DNSError{Err: "fixture", Name: "fixture.invalid", IsTemporary: true}, "temporary DNS failure"},
		{"other", &net.DNSError{Err: "fixture", Name: "fixture.invalid"}, "DNS lookup failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("failed DNS lookup reached server")
			}))
			defer server.Close()
			var calls atomic.Int32
			op := &net.OpError{Op: "dial", Net: "tcp", Err: tc.dns}
			client := &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
				calls.Add(1)
				return nil, op
			}}}
			_, err := send(t.Context(), newBot(t, server, transport.Options{Client: client}))
			var dnsErr *net.DNSError
			var opErr *net.OpError
			var urlErr *url.Error
			if !errors.As(err, &dnsErr) || dnsErr != tc.dns || !errors.As(err, &opErr) || opErr != op || calls.Load() != 1 {
				t.Fatalf("native DNS cause lost or request retried: %v (calls=%d)", err, calls.Load())
			}
			if errors.As(err, &urlErr) || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), tc.dns.Name) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unsafe or incomplete DNS diagnostic: %v", err)
			}
		})
	}
}

type failingResponseBody struct{ err error }

func (f failingResponseBody) Read([]byte) (int, error) { return 0, f.err }
func (f failingResponseBody) Close() error             { return nil }

func TestResponseReadPreservesSyscallCause(t *testing.T) {
	for _, cause := range []error{syscall.ECONNRESET, &os.SyscallError{Syscall: "read", Err: syscall.ECONNRESET}} {
		t.Run(fmt.Sprintf("%T", cause), func(t *testing.T) {
			var calls int
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				_ = r.Body.Close()
				return &http.Response{StatusCode: 200, Body: failingResponseBody{cause}}, nil
			})}
			caller, err := transport.New(transport.Options{Client: client})
			if err != nil {
				t.Fatal(err)
			}
			_, err = caller.Call(t.Context(), "http://fixture.invalid/bot"+token+"/sendMessage", &telegoapi.RequestData{BodyRaw: []byte("{}")})
			if !errors.Is(err, cause) || !errors.Is(err, syscall.ECONNRESET) || calls != 1 || !strings.Contains(err.Error(), "read response") || strings.Contains(err.Error(), token) {
				t.Fatalf("read cause lost or retried: %v calls=%d", err, calls)
			}
		})
	}
}

func TestUntrustedSocketCauseIsNotExposed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("custom client must own request")
	}))
	defer server.Close()
	for _, cause := range []error{
		&net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("private URL /bot%s/sendMessage", token)},
		&net.OpError{Op: "dial /bot" + token, Net: "tcp", Err: syscall.ECONNREFUSED},
		&net.DNSError{Err: "private URL /bot" + token, Name: "fixture.invalid", IsNotFound: true},
	} {
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			_ = r.Body.Close()
			return nil, cause
		})}
		_, err := send(t.Context(), newBot(t, server, transport.Options{Client: client}))
		var opErr *net.OpError
		var dnsErr *net.DNSError
		var urlErr *url.Error
		if err == nil || strings.Contains(err.Error(), token) || errors.As(err, &opErr) || errors.As(err, &dnsErr) || errors.As(err, &urlErr) {
			t.Fatalf("untrusted cause exposed: %v", err)
		}
	}
}
