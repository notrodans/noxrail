package stars

import (
	"context"
	"errors"
	"fmt"

	"github.com/mymmrac/telego"
	payments "github.com/notrodans/noxrail/payments/core"
)

// CreateInvoice creates a one-time invoice link using the intent ID verbatim
// as the payload. Reserve the external dispatch durably before calling this
// method; an error after sending does not authorize another create.
func (c *Client) CreateInvoice(ctx context.Context, intent payments.Intent, title, description string) (payments.Invoice, error) {
	amount, err := c.intentAmount(intent)
	if err != nil {
		return payments.Invoice{}, err
	}
	link, err := c.bot.CreateInvoiceLink(ctx, &telego.CreateInvoiceLinkParams{
		Title: title, Description: description, Payload: intent.ID, Currency: Currency,
		Prices: []telego.LabeledPrice{{Label: title, Amount: amount}},
	})
	if err != nil {
		return payments.Invoice{}, fmt.Errorf("create Stars invoice: %w", err)
	}
	if link == nil {
		return payments.Invoice{}, errors.New("invalid Telegram invoice link")
	}
	invoice := payments.Invoice{
		IntentID: intent.ID, Account: intent.Account, Quote: intent.Quote, CheckoutURL: *link,
	}
	if err := invoice.Validate(); err != nil {
		return payments.Invoice{}, err
	}
	return invoice, nil
}

// CheckPreCheckout compares authenticated query terms with the frozen intent.
// A match does not authorize checkout: callers must check order eligibility
// and answer via the native bot within Telegram's ten-second deadline.
func (c *Client) CheckPreCheckout(intent payments.Intent, query *telego.PreCheckoutQuery) (bool, error) {
	amount, err := c.intentAmount(intent)
	if err != nil {
		return false, err
	}
	if query == nil || query.InvoicePayload != intent.ID || query.Currency != Currency || query.TotalAmount != amount {
		return false, nil
	}
	payer := userPayer(&query.From)
	return payer != "" && (intent.Payer == "" || intent.Payer == payer), nil
}
