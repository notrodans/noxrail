package stars

import (
	"context"
	"errors"
	"fmt"

	"github.com/mymmrac/telego"
	payments "github.com/notrodans/noxrail/payments/core"
)

// History returns a native page from the authenticated merchant's history.
// Callers own overlap, cursor persistence, retaining original observations and
// retry timing. A failed page must not advance the reconciliation cursor.
func (c *Client) History(ctx context.Context, offset, limit int) ([]telego.StarTransaction, error) {
	if offset < 0 || limit < 1 || limit > 100 {
		return nil, errors.New("invalid Stars history page parameters")
	}
	page, err := c.bot.GetStarTransactions(ctx, &telego.GetStarTransactionsParams{Offset: offset, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("read Stars history: %w", err)
	}
	if page == nil || page.Transactions == nil || len(page.Transactions) > limit {
		return nil, errors.New("invalid Stars history page")
	}
	return page.Transactions, nil
}

// Observation contains at most one mapped invoice fact. If both fields are nil,
// the original transaction is unrelated or insufficient for the one-time
// gross-payment model; retain it separately if relevant to reconciliation.
type Observation struct {
	Receipt *payments.Receipt
	Refund  *payments.Refund
}

// Observe converts an authenticated history transaction from this client's bot.
// Only exclusively directed, whole, one-time user invoice transactions with
// no reported affiliate commission can establish gross receipt/refund facts.
// A charge ID alone or an outgoing debit does not establish a purchase refund.
func (c *Client) Observe(transaction telego.StarTransaction) (Observation, error) {
	if transaction.Source != nil && transaction.Receiver != nil {
		return Observation{}, errors.New("ambiguous Stars transaction direction")
	}
	if transaction.NanostarAmount < 0 || transaction.NanostarAmount > 999999999 {
		return Observation{}, errors.New("invalid Stars transaction fractional amount")
	}
	partner := transaction.Source
	if partner == nil {
		partner = transaction.Receiver
	}
	user, ok := partner.(*telego.TransactionPartnerUser)
	if !ok || user == nil || user.Type != "user" || user.TransactionType != "invoice_payment" ||
		user.SubscriptionPeriod != 0 || user.Affiliate != nil || transaction.NanostarAmount != 0 || transaction.Amount <= 0 {
		return Observation{}, nil
	}
	payer := userPayer(&user.User)
	if payer == "" {
		return Observation{}, nil
	}
	if transaction.Source != nil {
		r, err := c.receipt(transaction.ID, user.InvoicePayload, payer, transaction.Amount, transaction.Date, SourceHistory)
		if err != nil {
			return Observation{}, err
		}
		return Observation{Receipt: &r}, nil
	}
	// Outgoing user invoice payments represent refunds. The documented ID is
	// the original transaction ID; do not infer a charge from the payload.
	r, err := c.refund(transaction.ID, transaction.Amount, transaction.Date, SourceHistory)
	if err != nil {
		return Observation{}, err
	}
	return Observation{Refund: &r}, nil
}
