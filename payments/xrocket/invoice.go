package xrocket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	payments "github.com/notrodans/noxrail/payments/core"
)

// Invoice preserves provider facts; status alone is not settlement evidence.
type Invoice struct {
	ID              string           `json:"id"`
	ClientInvoiceID string           `json:"clientInvoiceId"`
	PriceAmount     *string          `json:"priceAmount"`
	MinPayment      *string          `json:"minPayment"`
	PriceCurrency   string           `json:"priceCurrency"`
	PayCurrencies   []string         `json:"payCurrencies"`
	Status          string           `json:"status"`
	CreatedAt       time.Time        `json:"createdAt"`
	ExpiresAt       *time.Time       `json:"expiresAt"`
	ExpiresIn       *int64           `json:"expiresIn"`
	Links           Links            `json:"links"`
	Fact            payments.Invoice `json:"-"`
}
type Links struct {
	TelegramBotLink     string `json:"telegramBotLink"`
	TelegramMiniAppLink string `json:"telegramMiniAppLink"`
	WebLink             string `json:"webLink"`
}

func (c *Client) validateIntent(intent payments.Intent) error {
	if err := intent.Validate(); err != nil {
		return err
	}
	if intent.Account != c.account {
		return errors.New("intent belongs to a different merchant or environment")
	}
	if utf8.RuneCountInString(intent.ID) > 100 {
		return errors.New("xRocket client invoice ID exceeds lookup limit")
	}
	return nil
}

// CreateInvoice performs one fixed-price same-asset dispatch. Persist a dispatch
// reservation first. On error or response loss recover by client ID, not replay.
func (c *Client) CreateInvoice(ctx context.Context, intent payments.Intent, expiresIn time.Duration) (Invoice, error) {
	if err := c.validateIntent(intent); err != nil {
		return Invoice{}, err
	}
	if expiresIn < 0 || expiresIn%time.Millisecond != 0 {
		return Invoice{}, errors.New("invalid xRocket invoice lifetime")
	}
	body, err := json.Marshal(struct {
		ClientInvoiceID string   `json:"clientInvoiceId"`
		PriceAmount     string   `json:"priceAmount"`
		PriceCurrency   string   `json:"priceCurrency"`
		PayoutCurrency  string   `json:"payoutCurrency"`
		PayCurrencies   []string `json:"payCurrencies"`
		ExpiresIn       int64    `json:"expiresIn"`
		NumPayments     int      `json:"numPayments"`
	}{
		ClientInvoiceID: intent.ID,
		PriceAmount:     intent.Quote.Value,
		PriceCurrency:   intent.Quote.Currency,
		PayoutCurrency:  intent.Quote.Currency,
		PayCurrencies:   []string{intent.Quote.Currency},
		ExpiresIn:       expiresIn.Milliseconds(),
		NumPayments:     1,
	})
	if err != nil {
		return Invoice{}, err
	}
	var invoice Invoice
	if err := c.request(ctx, http.MethodPost, "/api/v1/invoices", body, &invoice); err != nil {
		return Invoice{}, err
	}
	invoice.Fact, err = c.bind(intent, invoice)
	return invoice, err
}

// Recover reads the original invoice by its client ID, validating frozen terms.
// Absence does not prove that the earlier create failed.
func (c *Client) Recover(ctx context.Context, intent payments.Intent) (Invoice, error) {
	if err := c.validateIntent(intent); err != nil {
		return Invoice{}, err
	}
	var invoice Invoice
	if err := c.request(ctx, http.MethodGet, "/api/v1/invoice?"+url.Values{"clientInvoiceId": {intent.ID}}.Encode(), nil, &invoice); err != nil {
		return Invoice{}, err
	}
	var err error
	invoice.Fact, err = c.bind(intent, invoice)
	return invoice, err
}

// bind compares an authenticated readback with the original immutable intent.
func (c *Client) bind(intent payments.Intent, invoice Invoice) (payments.Invoice, error) {
	if invoice.ID == "" || invoice.ClientInvoiceID != intent.ID || invoice.PriceAmount == nil || invoice.MinPayment != nil {
		return payments.Invoice{}, errors.New("xRocket invoice identity or quote mismatch")
	}
	amount, err := payments.NewAmount(invoice.PriceCurrency, *invoice.PriceAmount)
	if err != nil {
		return payments.Invoice{}, err
	}
	if amount != intent.Quote {
		return payments.Invoice{}, errors.New("xRocket invoice quote mismatch")
	}
	if len(invoice.PayCurrencies) != 0 && (len(invoice.PayCurrencies) != 1 || invoice.PayCurrencies[0] != amount.Currency) {
		return payments.Invoice{}, errors.New("xRocket invoice currency mismatch")
	}
	result := payments.Invoice{IntentID: intent.ID, Account: c.account, Quote: amount, ExternalID: invoice.ID, CheckoutURL: invoice.Links.TelegramBotLink}
	if invoice.ExpiresAt != nil {
		result.ExpiresAt = invoice.ExpiresAt.Truncate(time.Microsecond)
	}
	if err := result.Validate(); err != nil {
		return payments.Invoice{}, err
	}
	return result, nil
}

// PaymentPage retains one authenticated page; the query invoice is bound to the
// page because individual payment rows do not echo invoice identity.
type PaymentPage struct {
	Items   []Payment
	Next    *string
	invoice payments.Invoice
}

type Payment struct {
	ID              string        `json:"id"`
	Status          string        `json:"status"`
	FinalizedAt     *time.Time    `json:"finalizedAt"`
	PayAmount       string        `json:"payAmount"`
	PayCurrency     string        `json:"payCurrency"`
	ReceiveAmount   string        `json:"receiveAmount"`
	ReceiveCurrency string        `json:"receiveCurrency"`
	Transactions    []Transaction `json:"transactions"`
}
type Transaction struct {
	ID              string      `json:"id"`
	Type            string      `json:"type"`
	Status          string      `json:"status"`
	PayAmount       *string     `json:"payAmount"`
	PayCurrency     *string     `json:"payCurrency"`
	ReceiveAmount   *string     `json:"receiveAmount"`
	ReceiveCurrency *string     `json:"receiveCurrency"`
	CreatedAt       time.Time   `json:"createdAt"`
	FinalizedAt     *time.Time  `json:"finalizedAt"`
	Tx              *Blockchain `json:"tx"`
	Payer           *Payer      `json:"payer"`
}
type Blockchain struct {
	Network  string `json:"network"`
	TxHash   string `json:"txHash"`
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
}
type Payer struct {
	TelegramID       string `json:"telegramId"`
	TelegramUsername string `json:"telegramUsername"`
}

// Payments reads one page for an authenticated invoice of this client. The
// caller retains native observations and traverses until the nullable next cursor.
func (c *Client) Payments(ctx context.Context, invoice payments.Invoice, cursor *string, limit int) (PaymentPage, error) {
	if invoice.Account != c.account || invoice.ExternalID == "" || invoice.IntentID == "" {
		return PaymentPage{}, errors.New("missing xRocket invoice identity")
	}
	q := url.Values{"invoiceId": {invoice.ExternalID}, "limit": {strconv.Itoa(limit)}}
	if cursor != nil {
		q.Set("cursor", *cursor)
	}
	var wire struct {
		Items      []Payment `json:"items"`
		Pagination struct {
			Next json.RawMessage `json:"next"`
		} `json:"pagination"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/invoice/payments?"+q.Encode(), nil, &wire); err != nil {
		return PaymentPage{}, err
	}
	if wire.Items == nil || len(wire.Pagination.Next) == 0 {
		return PaymentPage{}, errors.New("missing xRocket payment page")
	}
	page := PaymentPage{Items: wire.Items, invoice: invoice}
	if err := json.Unmarshal(wire.Pagination.Next, &page.Next); err != nil {
		return PaymentPage{}, err
	}
	return page, nil
}
