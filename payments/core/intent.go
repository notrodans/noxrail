package payments

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Account scopes provider identifiers to the authenticated merchant and
// environment. The provider adapter verifies the configured account.
type Account struct {
	Provider    string
	Environment string
	Merchant    string
}

// Validate checks identity format, not provider authorization.
func (a Account) Validate() error {
	if !assetCode.MatchString(a.Provider) || !assetCode.MatchString(a.Environment) ||
		!opaque(a.Merchant, 256) {
		return errors.New("invalid payment account")
	}
	return nil
}

// Intent is an immutable request to receive a specific amount. Its ID belongs
// to Payments; the application may associate it with any commercial entity.
// Payer is an optional provider-specific identity constraint.
type Intent struct {
	ID      string
	Account Account
	Quote   Amount
	Payer   string
}

// Validate checks immutable financial terms, not commercial eligibility.
func (i Intent) Validate() error {
	if err := i.Account.Validate(); err != nil {
		return err
	}
	if !opaque(i.ID, 128) || !optionalOpaque(i.Payer, 256) {
		return errors.New("invalid payment intent identity")
	}
	if err := i.Quote.Validate(); err != nil {
		return fmt.Errorf("intent quote: %w", err)
	}
	return nil
}

// Invoice is a provider-confirmed way to pay an intent. ExternalID is
// optional because some providers (including Stars invoice links) only
// return a checkout URL. The provider adapter validates that URL and expiry.
type Invoice struct {
	IntentID    string
	Account     Account
	Quote       Amount
	ExternalID  string
	CheckoutURL string
	ExpiresAt   time.Time
}

// Validate checks the shape of a provider-confirmed invoice. The provider
// adapter authenticates its correlation and validates its checkout route.
func (i Invoice) Validate() error {
	if err := i.Account.Validate(); err != nil {
		return err
	}
	if !opaque(i.IntentID, 128) || !optionalOpaque(i.ExternalID, 256) ||
		!opaque(i.CheckoutURL, 2048) || (!i.ExpiresAt.IsZero() && !validTime(i.ExpiresAt)) {
		return errors.New("invalid payment invoice")
	}
	return i.Quote.Validate()
}

// Matches checks immutable correlation and quote, not whether a provider link
// is current or whether the associated commercial order can be fulfilled.
func (i Invoice) Matches(intent Intent) bool {
	return i.IntentID == intent.ID && i.Account == intent.Account && i.Quote == intent.Quote
}

func opaque(value string, limit int) bool {
	return value != "" && len(value) <= limit && utf8.ValidString(value) &&
		strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}

func optionalOpaque(value string, limit int) bool {
	return value == "" || opaque(value, limit)
}

// PostgreSQL stores timestamps at microsecond precision. Provider adapters
// normalize their timestamps before constructing financial observations.
func validTime(t time.Time) bool {
	return !t.IsZero() && t.Year() >= 1 && t.Year() <= 9999 && t.Nanosecond()%1000 == 0
}
