package payments

import (
	"errors"
	"time"
)

// PaymentKey identifies one physical payment within the authenticated
// provider account. An invoice ID or webhook delivery ID is not a payment ID.
type PaymentKey struct {
	Account Account
	ID      string
}

// Validate checks the scope and identity format.
func (k PaymentKey) Validate() error {
	if err := k.Account.Validate(); err != nil {
		return err
	}
	if !opaque(k.ID, 256) {
		return errors.New("invalid provider payment identity")
	}
	return nil
}

// Receipt records an authenticated, confirmed transfer. ClaimedIntent,
// InvoiceID, and Payer may be absent from an observation. Their absence does
// not prove a contradiction. Amount is the gross payment, not net proceeds.
// Source distinguishes provider observations, such as webhook and readback.
type Receipt struct {
	Key           PaymentKey
	ClaimedIntent string
	InvoiceID     string
	Payer         string
	Amount        Amount
	OccurredAt    time.Time
	Source        string
}

// Validate checks the shape of already authenticated financial facts.
func (r Receipt) Validate() error {
	if err := r.Key.Validate(); err != nil {
		return err
	}
	if !optionalOpaque(r.ClaimedIntent, 128) || !optionalOpaque(r.InvoiceID, 256) ||
		!optionalOpaque(r.Payer, 256) || !validTime(r.OccurredAt) || !assetCode.MatchString(r.Source) {
		return errors.New("invalid payment receipt")
	}
	return r.Amount.Validate()
}

// Compatible reports whether two validated observations can describe the same transfer.
// Source and time need not agree: a history timestamp and a webhook timestamp
// may differ. The caller retains both original observations.
func (r Receipt) Compatible(other Receipt) bool {
	return r.Key == other.Key && r.Amount == other.Amount &&
		compatibleText(r.ClaimedIntent, other.ClaimedIntent) &&
		compatibleText(r.InvoiceID, other.InvoiceID) &&
		compatibleText(r.Payer, other.Payer)
}

func compatibleText(a, b string) bool {
	return a == "" || b == "" || a == b
}

// Match describes financial correlation only. A match does not authorize
// order fulfillment, and distinct receipts still need durable adjudication.
type Match string

const (
	Matched    Match = "matched"
	Incomplete Match = "incomplete"
	Mismatched Match = "mismatched"
)

// MatchReceipt checks a single verified receipt against immutable intent and
// optional bound invoice facts. It does not infer absent identities or treat
// a matching quote as proof of a provider transfer.
func MatchReceipt(intent Intent, invoice *Invoice, receipt Receipt) (Match, error) {
	if err := intent.Validate(); err != nil {
		return "", err
	}
	if err := receipt.Validate(); err != nil {
		return "", err
	}
	if invoice != nil {
		if err := invoice.Validate(); err != nil {
			return "", err
		}
		if !invoice.Matches(intent) {
			return "", errors.New("bound invoice does not match intent")
		}
	}
	if intent.Account != receipt.Key.Account || intent.Quote != receipt.Amount ||
		(receipt.ClaimedIntent != "" && receipt.ClaimedIntent != intent.ID) ||
		(intent.Payer != "" && receipt.Payer != "" && intent.Payer != receipt.Payer) {
		return Mismatched, nil
	}
	if invoice != nil && invoice.ExternalID != "" && receipt.InvoiceID != "" &&
		invoice.ExternalID != receipt.InvoiceID {
		return Mismatched, nil
	}
	if receipt.ClaimedIntent == "" || (intent.Payer != "" && receipt.Payer == "") {
		return Incomplete, nil
	}
	// An external invoice identity requires an authenticated local binding.
	// Conversely, an expected external invoice ID must be present in the receipt.
	if invoice == nil || invoice.ExternalID == "" {
		if receipt.InvoiceID != "" {
			return Incomplete, nil
		}
	} else if receipt.InvoiceID == "" {
		return Incomplete, nil
	}
	return Matched, nil
}
