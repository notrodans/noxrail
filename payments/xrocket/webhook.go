package xrocket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
	"unicode/utf8"
)

type WebhookVerifier struct{ secret string }

func NewWebhookVerifier(secret string) (WebhookVerifier, error) {
	if secret == "" {
		return WebhookVerifier{}, errors.New("missing xRocket webhook secret")
	}
	return WebhookVerifier{secret: secret}, nil
}
func (WebhookVerifier) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "xRocket webhook verifier [redacted]")
}

// Hint is authenticated delivery identity, not proof of settlement.
type Hint struct {
	DeliveryID, Event, InvoiceID, ClientInvoiceID string
	Digest                                        [32]byte
	OccurredAt                                    time.Time
}

// Verify authenticates exact raw bytes and freshness before parsing. Unknown
// event types return nil. Persist the hint and deduplicate before acknowledgement.
func (v WebhookVerifier) Verify(body []byte, version, timestamp, signature string, now time.Time) (*Hint, error) {
	if v.secret == "" || version != "v1" {
		return nil, errors.New("unverified xRocket webhook")
	}
	millis, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || timestamp != strconv.FormatInt(millis, 10) {
		return nil, errors.New("invalid xRocket signature timestamp")
	}
	signedAt := time.UnixMilli(millis)
	if signedAt.Before(now.Add(-5*time.Minute)) || signedAt.After(now.Add(5*time.Minute)) {
		return nil, errors.New("stale xRocket webhook")
	}
	sig, err := hex.DecodeString(signature)
	if err != nil {
		return nil, errors.New("invalid xRocket webhook signature")
	}
	mac := hmac.New(sha256.New, []byte(v.secret))
	_, _ = io.WriteString(mac, timestamp+".")
	_, _ = mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), sig) {
		return nil, errors.New("invalid xRocket webhook signature")
	}
	// Preserve delivery identifiers rather than silently replacing invalid bytes.
	if !utf8.Valid(body) {
		return nil, errors.New("invalid xRocket webhook encoding")
	}
	var envelope *struct {
		ID        string    `json:"id"`
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Data      struct {
			Event   string `json:"event"`
			Invoice struct {
				ID       string `json:"id"`
				ClientID string `json:"clientInvoiceId"`
			} `json:"invoice"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if envelope == nil {
		return nil, errors.New("missing xRocket webhook envelope")
	}
	if envelope.Type != "invoice" || (envelope.Data.Event != "invoice_status_changed" && envelope.Data.Event != "payment_status_changed") {
		return nil, nil
	}
	if envelope.ID == "" || envelope.Timestamp.IsZero() || envelope.Data.Invoice.ID == "" {
		return nil, errors.New("incomplete xRocket webhook hint")
	}
	return &Hint{DeliveryID: envelope.ID, Event: envelope.Data.Event, InvoiceID: envelope.Data.Invoice.ID, ClientInvoiceID: envelope.Data.Invoice.ClientID, Digest: sha256.Sum256(body), OccurredAt: envelope.Timestamp.Truncate(time.Microsecond)}, nil
}
