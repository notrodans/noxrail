// Package xrocket adapts the Current xRocket Pay HTTP API to Payments core.
package xrocket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	payments "github.com/notrodans/noxrail/payments/core"
)

type Environment string

const (
	Live        Environment = "live"
	Testnet     Environment = "testnet"
	Provider                = "xrocket"
	maxResponse             = 1 << 20
)

type Client struct {
	baseURL, token string
	http           *http.Client
	account        payments.Account
}

// New authenticates merchant identity in the selected fixed environment.
// Tokens and webhook secrets are distinct credentials.
func New(ctx context.Context, env Environment, token string) (*Client, error) {
	return NewWithTransport(ctx, env, token, nil)
}

// NewWithTransport keeps the fixed environment endpoint while accepting an
// application-owned trusted HTTP transport, including an offline test fixture.
// The transport handles credentials and must not redirect or replay writes.
func NewWithTransport(ctx context.Context, env Environment, token string, transport http.RoundTripper) (*Client, error) {
	var endpoint string
	switch env {
	case Live:
		endpoint = "https://pay.api.xrocket.exchange"
	case Testnet:
		endpoint = "https://pay.api.testnet.xrocket.exchange"
	default:
		return nil, errors.New("invalid xRocket environment")
	}
	return newClient(ctx, env, token, endpoint, transport)
}

func newClient(ctx context.Context, env Environment, token, endpoint string, transport http.RoundTripper) (*Client, error) {
	if token == "" || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, errors.New("invalid xRocket token")
	}
	if transport == nil {
		transport = &http.Transport{
			MaxResponseHeaderBytes: 64 << 10,
			IdleConnTimeout:        90 * time.Second,
		}
	}
	c := &Client{
		baseURL: endpoint,
		token:   token,
		http: &http.Client{
			Transport: transport,
			Timeout:   10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	var info struct {
		ID string `json:"id"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/app-info", nil, &info); err != nil {
		return nil, err
	}
	c.account = payments.Account{Provider: Provider, Environment: string(env), Merchant: info.ID}
	if err := c.account.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}
func (Client) Format(s fmt.State, _ rune)   { _, _ = io.WriteString(s, "xRocket client [redacted]") }
func (c *Client) Account() payments.Account { return c.account }
func (c *Client) CloseIdleConnections()     { c.http.CloseIdleConnections() }

// HTTPError exposes provider rejection facts without logging arbitrary response text.
type HTTPError struct {
	Status     int
	Problem    string
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("xRocket HTTP status %d", e.Status) }

// requestError preserves the original cause and exposes a redacted diagnostic.
type requestError struct {
	message string
	cause   error
}

func (e *requestError) Error() string { return e.message }
func (e *requestError) Unwrap() error { return e.cause }

func (c *Client) failure(stage string, cause error) error {
	detail := cause.Error()
	var request *url.Error
	if errors.As(cause, &request) {
		// net/http attaches the request URL, including private lookup IDs.
		detail = request.Err.Error()
		if request.URL != "" {
			detail = strings.ReplaceAll(detail, request.URL, "[redacted URL]")
		}
	}
	detail = strings.ReplaceAll(detail, c.token, "[redacted]")
	return &requestError{message: "xRocket " + stage + ": " + detail, cause: cause}
}

func (c *Client) request(ctx context.Context, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return c.failure("construct request", err)
	}
	req.GetBody = nil // never replay a write
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return c.failure("request", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return c.failure("read response", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		failure := &HTTPError{Status: resp.StatusCode}
		var problem struct {
			Type   string `json:"type"`
			Status int    `json:"status"`
		}
		if len(data) <= maxResponse && utf8.Valid(data) && json.Unmarshal(data, &problem) == nil && problem.Status == resp.StatusCode {
			failure.Problem = problem.Type
		}
		if seconds, e := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 64); e == nil && seconds <= uint64((1<<63-1)/time.Second) {
			failure.RetryAfter = time.Duration(seconds) * time.Second
		}
		return failure
	}
	if len(data) > maxResponse {
		return errors.New("xRocket response exceeds size limit")
	}
	// Avoid silent replacement of bytes in financial identifiers by encoding/json.
	if !utf8.Valid(data) {
		return errors.New("invalid xRocket response encoding")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return c.failure("decode response", err)
	}
	return nil
}
