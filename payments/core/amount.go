// Package payments defines provider-independent financial facts and correlation
// rules. Orders, entitlement, and fulfillment belong to the application.
package payments

import (
	"errors"
	"regexp"
	"strings"
)

const (
	maxIntegerDigits  = 78
	maxFractionDigits = 38
)

var assetCode = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

// Amount is an exact, positive monetary value. Currency is an asset code in
// the provider's vocabulary, and Value is canonical decimal text. Use
// NewAmount to construct it without binary floating-point arithmetic.
type Amount struct {
	Currency string
	Value    string
}

// NewAmount accepts an unsigned decimal string and normalizes insignificant
// zeros. It never rounds, converts currencies, or accepts scientific notation.
func NewAmount(currency, value string) (Amount, error) {
	if !assetCode.MatchString(currency) || len(value) == 0 || len(value) > 128 {
		return Amount{}, errors.New("invalid payment amount")
	}
	integer, fraction, fractional := strings.Cut(value, ".")
	if !digits(integer) || fractional && !digits(fraction) {
		return Amount{}, errors.New("invalid decimal amount")
	}
	integer = strings.TrimLeft(integer, "0")
	fraction = strings.TrimRight(fraction, "0")
	if integer == "" {
		integer = "0"
	}
	if len(integer) > maxIntegerDigits || len(fraction) > maxFractionDigits ||
		(integer == "0" && fraction == "") {
		return Amount{}, errors.New("payment amount must be positive and within precision limits")
	}
	canonical := integer
	if fraction != "" {
		canonical += "." + fraction
	}
	return Amount{Currency: currency, Value: canonical}, nil
}

// Validate requires canonical representation so equality also means exact
// equality of amount and currency.
func (a Amount) Validate() error {
	canonical, err := NewAmount(a.Currency, a.Value)
	if err != nil {
		return err
	}
	if a != canonical {
		return errors.New("payment amount is not canonical")
	}
	return nil
}

func digits(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
