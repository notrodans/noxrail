package stars

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mymmrac/telego"
	payments "github.com/notrodans/noxrail/payments/core"
)

const (
	SourceUpdate  = "telegram_update"
	SourceHistory = "telegram_history"
)

// Receipt converts a successful-payment service message authenticated by the
// caller (from this client's bot). It never substitutes the chat ID for the
// payer or maps a recurring subscription into a one-time invoice.
func (c *Client) Receipt(message *telego.Message) (payments.Receipt, error) {
	if message == nil || message.SuccessfulPayment == nil || message.RefundedPayment != nil ||
		message.BusinessConnectionID != "" || message.ForwardOrigin != nil {
		return payments.Receipt{}, errors.New("expected a successful Stars payment message")
	}
	p := message.SuccessfulPayment
	if p.Currency != Currency || p.IsRecurring || p.IsFirstRecurring || p.SubscriptionExpirationDate != 0 || p.ShippingOptionID != "" || p.OrderInfo != nil {
		return payments.Receipt{}, errors.New("unsupported Stars payment terms")
	}
	payer := ""
	if message.SenderChat == nil {
		payer = userPayer(message.From)
	}
	return c.receipt(p.TelegramPaymentChargeID, p.InvoicePayload, payer, p.TotalAmount, message.Date, SourceUpdate)
}

// Refund converts an authenticated RefundedPayment service message. Telegram
// uses the original charge ID for a full refund; payment and refund keys have
// separate namespaces. The sender of this message need not be the payer.
func (c *Client) Refund(message *telego.Message) (payments.Refund, error) {
	if message == nil || message.RefundedPayment == nil || message.SuccessfulPayment != nil ||
		message.BusinessConnectionID != "" || message.ForwardOrigin != nil {
		return payments.Refund{}, errors.New("expected a refunded Stars payment message")
	}
	p := message.RefundedPayment
	if p.Currency != Currency {
		return payments.Refund{}, errors.New("refund currency must be XTR")
	}
	return c.refund(p.TelegramPaymentChargeID, p.TotalAmount, message.Date, SourceUpdate)
}

func (c *Client) receipt(charge, payload, payer string, amount int, date int64, source string) (payments.Receipt, error) {
	value, err := payments.NewAmount(Currency, strconv.Itoa(amount))
	if err != nil {
		return payments.Receipt{}, err
	}
	if date <= 0 {
		return payments.Receipt{}, errors.New("invalid Stars payment timestamp")
	}
	r := payments.Receipt{
		Key: payments.PaymentKey{Account: c.account, ID: charge}, ClaimedIntent: payload,
		Payer: payer, Amount: value, OccurredAt: time.Unix(date, 0).UTC(), Source: source,
	}
	if err := r.Validate(); err != nil {
		return payments.Receipt{}, err
	}
	return r, nil
}

func (c *Client) refund(charge string, amount int, date int64, source string) (payments.Refund, error) {
	value, err := payments.NewAmount(Currency, strconv.Itoa(amount))
	if err != nil {
		return payments.Refund{}, err
	}
	if date <= 0 {
		return payments.Refund{}, errors.New("invalid Stars refund timestamp")
	}
	r := payments.Refund{
		Key: payments.PaymentKey{Account: c.account, ID: charge}, ID: charge,
		Amount: value, OccurredAt: time.Unix(date, 0).UTC(), Source: source,
	}
	if err := r.Validate(); err != nil {
		return payments.Refund{}, err
	}
	return r, nil
}

// RefundParams returns the native full-refund request for a previously
// authenticated receipt of this merchant. The caller authorizes the refund
// durably and dispatches bot.RefundStarPayment outside its transaction. A nil
// RPC error is not refund evidence; reconcile the resulting provider facts.
func (c *Client) RefundParams(receipt payments.Receipt) (*telego.RefundStarPaymentParams, error) {
	if err := receipt.Validate(); err != nil {
		return nil, err
	}
	if receipt.Key.Account != c.account {
		return nil, errors.New("receipt belongs to a different merchant or environment")
	}
	if _, err := integerStars(receipt.Amount); err != nil {
		return nil, fmt.Errorf("invalid refundable payment: %w", err)
	}
	id, ok := payerID(receipt.Payer)
	if !ok {
		return nil, errors.New("refund requires an authenticated payer identity")
	}
	return &telego.RefundStarPaymentParams{UserID: id, TelegramPaymentChargeID: receipt.Key.ID}, nil
}
