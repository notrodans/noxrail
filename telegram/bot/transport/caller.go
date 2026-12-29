// Package transport provides an opt-in strict Telego HTTP caller.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/mymmrac/telego/telegoapi"
)

const defaultMaxResponseBytes = 8 << 20

// Options configures a Caller. The client owns network timeouts and transport
// configuration. A nil client uses the standard HTTP transport. A zero
// MaxResponseBytes limits the response body after HTTP decompression to eight MiB.
type Options struct {
	Client           *http.Client
	MaxResponseBytes int64
}

// Caller validates HTTP status and the Bot API envelope before returning native
// Telego values. It is safe for concurrent calls with a concurrency-safe client.
type Caller struct {
	client           http.Client
	maxResponseBytes int64
}

var _ telegoapi.Caller = (*Caller)(nil)

// New copies the supplied client's configuration, disables redirects, and
// validates the response limit. Construct a Caller with New, not its zero value.
// Use a request context or client timeout to bound calls. A custom round tripper
// must not retry effects.
func New(opts Options) (*Caller, error) {
	if opts.MaxResponseBytes == 0 {
		opts.MaxResponseBytes = defaultMaxResponseBytes
	}
	if opts.MaxResponseBytes < 0 || opts.MaxResponseBytes == math.MaxInt64 {
		return nil, errors.New("transport: invalid response limit")
	}
	caller := &Caller{maxResponseBytes: opts.MaxResponseBytes}
	if opts.Client != nil {
		caller.client = *opts.Client
	}
	caller.client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return caller, nil
}

// Call sends one request using native JSON or streaming multipart data. A
// consistent API rejection is returned in Response for Telego to propagate
// as its native Error. All other failures return an ordinary error. Call does
// not retry requests or interpret method-specific results.
func (c *Caller) Call(ctx context.Context, endpoint string, data *telegoapi.RequestData) (*telegoapi.Response, error) {
	if c == nil || c.maxResponseBytes <= 0 {
		return nil, errors.New("transport: caller must be constructed with New")
	}
	var body io.Reader
	switch {
	case data == nil:
		return nil, errors.New("transport: missing request data")
	case data.BodyRaw != nil:
		body = bytes.NewReader(data.BodyRaw)
	case data.BodyStream != nil:
		body = data.BodyStream
	default:
		return nil, errors.New("transport: missing request body")
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, errors.New("transport: invalid request")
	}
	request.Header.Set(telegoapi.ContentTypeHeader, data.ContentType)
	// Do not give net/http a replayable body for outgoing effects.
	request.GetBody = nil

	response, err := c.client.Do(request)
	if err != nil {
		return nil, ioError("send request", err)
	}
	defer func() { _ = response.Body.Close() }()

	status := response.StatusCode
	success := status >= 200 && status < 300
	rejection := status >= 400 && status < 500
	if !success && !rejection {
		return nil, fmt.Errorf("transport: unexpected HTTP status %d", status)
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, c.maxResponseBytes+1))
	if err != nil {
		return nil, ioError("read response", err)
	}
	if int64(len(raw)) > c.maxResponseBytes {
		return nil, errors.New("transport: response exceeds size limit")
	}
	// The native bool cannot distinguish an explicit false from a missing ok.
	var envelope struct {
		telegoapi.Response
		OK *bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.OK == nil {
		return nil, fmt.Errorf("transport: invalid Bot API envelope (HTTP %d)", status)
	}
	envelope.Ok = *envelope.OK
	result := bytes.TrimSpace(envelope.Result)
	hasResult := len(result) != 0 && !bytes.Equal(result, []byte("null"))

	if success && envelope.Ok && hasResult && (envelope.Error == nil || envelope.ErrorCode == 0 && envelope.Parameters == nil) {
		if envelope.Error != nil {
			envelope.Description = redactToken(request.URL, envelope.Description)
		}
		return &envelope.Response, nil
	}
	if rejection && !envelope.Ok && !hasResult && envelope.Error != nil && envelope.ErrorCode == status {
		envelope.Description = redactToken(request.URL, envelope.Description)
		return &envelope.Response, nil
	}
	return nil, fmt.Errorf("transport: inconsistent Bot API envelope (HTTP %d)", status)
}

// ioError preserves common cancellation and I/O signals without including an
// untrusted error string or url.Error, whose URL contains the bot token.
func ioError(operation string, err error) error {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, io.ErrUnexpectedEOF, io.EOF} {
		if errors.Is(err, cause) {
			return fmt.Errorf("transport: %s: %w", operation, cause)
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return fmt.Errorf("transport: %s failed (%T)", operation, err)
}

// redactToken removes the credential even if a provider echoes the request path
// in a valid API error description.
func redactToken(endpoint *url.URL, description string) string {
	for _, segment := range strings.Split(endpoint.Path, "/") {
		token, ok := strings.CutPrefix(segment, "bot")
		if !ok || !strings.Contains(token, ":") {
			continue
		}
		for _, form := range []string{token, url.QueryEscape(token), strings.ReplaceAll(url.QueryEscape(token), "%3A", "%3a")} {
			description = strings.ReplaceAll(description, form, "[redacted]")
		}
	}
	return description
}
