// Package testkit provides a scripted HTTP Bot API fixture for tests using
// real Telego clients, without Telegram credentials or a live Telegram server.
package testkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/notrodans/noxrail/telegram/bot"
)

const token = "123456:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

// Call is a recorded Bot API request. Body is the complete JSON or multipart
// wire payload; Header is a detached copy of the original HTTP headers.
type Call struct {
	Method string
	Header http.Header
	Body   []byte
}

// Fixture serves the methods explicitly scripted by Expect. It captures all
// valid API requests, but implements no Telegram state or delivery guarantees.
// Queue responses before issuing calls; responses for different methods may
// be consumed concurrently. A request consumes its response on arrival, not
// on successful delivery. Fixture is safe for concurrent use after New returns.
type Fixture struct {
	Bot *telego.Bot

	server   *httptest.Server
	mu       sync.Mutex
	replies  map[string][]http.HandlerFunc
	calls    []Call
	failures []error
}

// New starts a local HTTP Bot API server and constructs a native bot using
// Noxrail defaults. Test cleanup closes the server and verifies every script
// was consumed without unexpected requests. Finish or cancel long-running
// handlers before cleanup. The token is fictitious.
func New(t testing.TB) *Fixture {
	t.Helper()
	f := newFixture()
	t.Cleanup(func() {
		f.server.Close()
		if err := f.Verify(); err != nil {
			t.Error(err)
		}
	})
	b, err := bot.New(token, telego.WithAPIServer(f.URL()))
	if err != nil {
		t.Fatalf("testkit: construct fixture bot: %v", err)
	}
	f.Bot = b
	return f
}

func newFixture() *Fixture {
	f := &Fixture{replies: make(map[string][]http.HandlerFunc)}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// URL returns the local API endpoint. Use it with Bot.Token to construct a
// native client with different transport options, such as a strict Caller.
func (f *Fixture) URL() string { return f.server.URL }

// Expect appends responses for a method, such as sendMessage or getUpdates.
// Responses are ordinary HTTP handlers and receive the original request with
// its body restored, allowing custom failures and cancellation scenarios.
// Empty or nil scripts are invalid expectations, reported by Verify.
func (f *Fixture) Expect(method string, replies ...http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if method == "" || strings.Contains(method, "/") || len(replies) == 0 {
		f.failures = append(f.failures, fmt.Errorf("testkit: invalid script for %q", method))
		return
	}
	for _, reply := range replies {
		if reply == nil {
			f.failures = append(f.failures, fmt.Errorf("testkit: nil response for %q", method))
			return
		}
	}
	f.replies[method] = append(f.replies[method], replies...)
}

// Calls returns an independent snapshot in recording order. Concurrent
// clients have no guaranteed ordering relative to one another.
func (f *Fixture) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Call, len(f.calls))
	for i, call := range f.calls {
		out[i] = Call{Method: call.Method, Header: call.Header.Clone(), Body: bytes.Clone(call.Body)}
	}
	return out
}

// Verify reports unexpected requests, invalid scripts, or unconsumed
// responses. New calls Verify automatically during test cleanup.
func (f *Fixture) Verify() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	failures := append([]error(nil), f.failures...)
	methods := make([]string, 0, len(f.replies))
	for method, replies := range f.replies {
		if len(replies) != 0 {
			methods = append(methods, method)
		}
	}
	sort.Strings(methods)
	for _, method := range methods {
		failures = append(failures, fmt.Errorf("testkit: %s has %d unconsumed responses", method, len(f.replies[method])))
	}
	return errors.Join(failures...)
}

func (f *Fixture) serve(w http.ResponseWriter, r *http.Request) {
	method, ok := strings.CutPrefix(r.URL.Path, "/bot"+token+"/")
	if !ok || r.Method != http.MethodPost || method == "" || strings.Contains(method, "/") {
		f.mu.Lock()
		f.failures = append(f.failures, errors.New("testkit: invalid Bot API request"))
		f.mu.Unlock()
		Reply(http.StatusBadRequest, `{"ok":false,"error_code":400}`)(w, r)
		return
	}
	// Fixtures are controlled by tests; retain the entire wire payload so
	// assertions can distinguish native JSON and multipart requests.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.mu.Lock()
		f.failures = append(f.failures, fmt.Errorf("testkit: read %s body: %w", method, err))
		f.mu.Unlock()
		Reply(http.StatusBadRequest, `{"ok":false,"error_code":400}`)(w, r)
		return
	}

	f.mu.Lock()
	f.calls = append(f.calls, Call{Method: method, Header: r.Header.Clone(), Body: body})
	replies := f.replies[method]
	if len(replies) == 0 {
		f.failures = append(f.failures, fmt.Errorf("testkit: unexpected %s", method))
		f.mu.Unlock()
		Reply(http.StatusBadRequest, `{"ok":false,"error_code":400,"description":"unexpected fixture request"}`)(w, r)
		return
	}
	reply := replies[0]
	f.replies[method] = replies[1:]
	f.mu.Unlock()

	r.Body = io.NopCloser(bytes.NewReader(body))
	reply(w, r)
}

// Reply sends an exact response status and body. Use it for malformed
// envelopes or provider outages as well as ordinary scripted responses.
func Reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// Result constructs a successful Bot API envelope with a native result value.
func Result(t testing.TB, result any) http.HandlerFunc {
	t.Helper()
	body, err := json.Marshal(struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{true, result})
	if err != nil {
		t.Fatalf("testkit: marshal result: %v", err)
	}
	return Reply(http.StatusOK, string(body))
}

// Reject constructs an HTTP 4xx Bot API refusal with the native error code
// and parameters. Use Reply for inconsistent status/body or transport errors.
func Reject(t testing.TB, failure telegoapi.Error) http.HandlerFunc {
	t.Helper()
	if failure.ErrorCode < 400 || failure.ErrorCode >= 500 {
		t.Fatalf("testkit: rejection must use a 4xx code, got %d", failure.ErrorCode)
	}
	body, err := json.Marshal(struct {
		OK bool `json:"ok"`
		telegoapi.Error
	}{false, failure})
	if err != nil {
		t.Fatalf("testkit: marshal refusal: %v", err)
	}
	return Reply(failure.ErrorCode, string(body))
}
