// Package intentrow shares the SQL read contract between the ordinary
// reader and the lock-owning transaction participant.
package intentrow

import (
	"time"

	"github.com/jackc/pgx/v5"
	payments "github.com/notrodans/noxrail/payments/core"
)

const Select = `SELECT id, provider, environment, merchant, currency, amount, payer,
 requested_at, invoice_id, checkout_url, expires_at
 FROM payments.intents WHERE id=$1`

func Scan(row pgx.Row) (payments.Intent, time.Time, *payments.Invoice, error) {
	var intent payments.Intent
	var requested, expires *time.Time
	var external, link string
	if err := row.Scan(&intent.ID, &intent.Account.Provider, &intent.Account.Environment,
		&intent.Account.Merchant, &intent.Quote.Currency, &intent.Quote.Value, &intent.Payer,
		&requested, &external, &link, &expires); err != nil {
		return payments.Intent{}, time.Time{}, nil, err
	}
	var at time.Time
	if requested != nil {
		at = requested.UTC()
	}
	if link == "" {
		return intent, at, nil, nil
	}
	invoice := &payments.Invoice{
		IntentID: intent.ID, Account: intent.Account, Quote: intent.Quote,
		ExternalID: external, CheckoutURL: link,
	}
	if expires != nil {
		invoice.ExpiresAt = expires.UTC()
	}
	return intent, at, invoice, nil
}
