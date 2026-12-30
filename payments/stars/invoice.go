package stars

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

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
	if !displayText(title, 32) || !displayText(description, 255) {
		return payments.Invoice{}, errors.New("invalid Stars invoice title or description")
	}
	link, err := c.bot.CreateInvoiceLink(ctx, &telego.CreateInvoiceLinkParams{
		Title: title, Description: description, Payload: intent.ID, Currency: Currency,
		Prices: []telego.LabeledPrice{{Label: title, Amount: amount}},
	})
	if err != nil {
		return payments.Invoice{}, fmt.Errorf("create Stars invoice: %w", err)
	}
	if link == nil || !validCheckoutURL(*link) {
		return payments.Invoice{}, errors.New("invalid Telegram invoice link")
	}
	invoice := payments.Invoice{
		IntentID: intent.ID, Account: intent.Account, Quote: intent.Quote, CheckoutURL: *link,
	}
	return invoice, nil
}

func displayText(value string, maxRunes int) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= maxRunes
}

// validCheckoutURL allowlists the two HTTPS Telegram invoice-link forms and
// rejects additional routing information (including escaped path separators).
func validCheckoutURL(link string) bool {
	parsed, err := url.Parse(link)
	if err != nil || len(link) > 2048 || parsed.Scheme != "https" || parsed.Host != "t.me" ||
		parsed.User != nil || parsed.Opaque != "" || parsed.RawQuery != "" || parsed.ForceQuery ||
		strings.Contains(link, "#") || parsed.RawPath != "" {
		return false
	}
	slug, ok := strings.CutPrefix(parsed.Path, "/invoice/")
	if !ok {
		slug, ok = strings.CutPrefix(parsed.Path, "/$")
	}
	return ok && slug != "" && slug != "." && slug != ".." && !strings.ContainsAny(slug, "/\\%?#") &&
		strings.IndexFunc(slug, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

// CheckPreCheckout compares authenticated query terms with the frozen intent.
// A match does not authorize checkout: callers must check order eligibility
// and answer via the native bot within Telegram's ten-second deadline.
func (c *Client) CheckPreCheckout(intent payments.Intent, query *telego.PreCheckoutQuery) (bool, error) {
	amount, err := c.intentAmount(intent)
	if err != nil {
		return false, err
	}
	if query == nil || query.ID == "" || query.InvoicePayload != intent.ID || query.Currency != Currency ||
		query.TotalAmount != amount || query.ShippingOptionID != "" || query.OrderInfo != nil {
		return false, nil
	}
	payer := userPayer(&query.From)
	return payer != "" && (intent.Payer == "" || intent.Payer == payer), nil
}
