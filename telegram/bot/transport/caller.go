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
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"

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
		return nil, &failure{message: "transport: invalid response limit"}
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
		return nil, &failure{message: "transport: caller must be constructed with New"}
	}
	var body io.Reader
	switch {
	case data == nil:
		return nil, &failure{message: "transport: missing request data"}
	case data.BodyRaw != nil:
		body = bytes.NewReader(data.BodyRaw)
	case data.BodyStream != nil:
		body = data.BodyStream
	default:
		return nil, &failure{message: "transport: missing request body"}
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, &failure{message: "transport: invalid request"}
	}
	request.Header.Set(telegoapi.ContentTypeHeader, data.ContentType)
	// Do not give net/http a replayable body for outgoing effects.
	request.GetBody = nil

	response, err := c.client.Do(request)
	if err != nil {
		return nil, ioError("send request", request.URL, err)
	}
	defer func() { _ = response.Body.Close() }()

	status := response.StatusCode
	success := status >= 200 && status < 300
	rejection := status >= 400 && status < 500
	if !success && !rejection {
		return nil, &failure{message: fmt.Sprintf("transport: unexpected HTTP status %d", status)}
	}

	raw, err := io.ReadAll(io.LimitReader(response.Body, c.maxResponseBytes+1))
	if err != nil {
		return nil, ioError("read response", request.URL, err)
	}
	if int64(len(raw)) > c.maxResponseBytes {
		return nil, &failure{message: "transport: response exceeds size limit"}
	}
	// The native bool cannot distinguish an explicit false from a missing ok.
	var envelope struct {
		telegoapi.Response
		OK *bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.OK == nil {
		return nil, &failure{message: fmt.Sprintf("transport: invalid Bot API envelope (HTTP %d)", status)}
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
	return nil, &failure{message: fmt.Sprintf("transport: inconsistent Bot API envelope (HTTP %d)", status)}
}

// failure carries only locally constructed diagnostic text and, where safe,
// native cause evidence. It does not classify an API operation outcome.
type failure struct {
	message string
	cause   error
}

func (e *failure) Error() string { return e.message }
func (e *failure) Unwrap() error { return e.cause }

// ioError excludes the token-bearing URL wrapper and arbitrary transport
// descriptions. It retains standard cancellation, socket and DNS evidence
// when that evidence does not echo the bot credential.
func ioError(operation string, endpoint *url.URL, err error) error {
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, io.ErrUnexpectedEOF, io.EOF, os.ErrDeadlineExceeded} {
		if errors.Is(err, cause) {
			return &failure{message: "transport: " + operation + ": " + cause.Error(), cause: cause}
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr != nil {
		err = urlErr.Err
	}
	leaf := err
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr != nil {
		err, leaf = opErr, opErr.Err
	}
	if detail, ok := socketDiagnostic(leaf); ok {
		// Retain the native error only if its conventional formatting does
		// not contain the credential (custom transports may reflect it).
		text := err.Error()
		if redactToken(endpoint, text) == text {
			return &failure{message: "transport: " + operation + ": " + detail, cause: err}
		}
	}
	return &failure{message: fmt.Sprintf("transport: %s failed (%T)", operation, err)}
}

// socketDiagnostic uses standard errno messages and DNS flags rather than
// addresses, endpoints or arbitrary nested error strings.
func socketDiagnostic(err error) (string, bool) {
	// Do not accept arbitrary wrappers as verified standard socket causes.
	//nolint:errorlint // Only direct known-safe native error shapes are retained.
	switch e := err.(type) {
	case syscall.Errno:
		return e.Error(), true
	case *os.SyscallError:
		if e != nil {
			//nolint:errorlint // A wrapped errno may contain credential-bearing diagnostics.
			if errno, ok := e.Err.(syscall.Errno); ok {
				return errno.Error(), true
			}
		}
	case *net.DNSError:
		if e != nil && e.UnwrapErr == nil {
			switch {
			case e.IsNotFound:
				return "DNS name not found", true
			case e.IsTimeout:
				return "DNS lookup timed out", true
			case e.IsTemporary:
				return "temporary DNS failure", true
			default:
				return "DNS lookup failed", true
			}
		}
	}
	return "", false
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
