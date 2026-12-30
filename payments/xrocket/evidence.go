package xrocket

import (
	"errors"
	"time"

	payments "github.com/notrodans/noxrail/payments/core"
)

// Receipt returns an unambiguous single physical settlement from the page.
// A nil fact leaves unsupported/incomplete native evidence for review. The
// actual gross amount is retained even if it conflicts with the original quote.
func (page PaymentPage) Receipt(index int) (*payments.Receipt, error) {
	if index < 0 || index >= len(page.Items) {
		return nil, errors.New("xRocket payment index out of range")
	}
	p := page.Items[index]
	if p.Status != "paid" || p.FinalizedAt == nil || p.FinalizedAt.IsZero() || len(p.Transactions) != 1 {
		return nil, nil
	}
	tx := p.Transactions[0]
	if tx.Status != "confirmed" || tx.ID == "" {
		return nil, nil
	}
	amount, err := payments.NewAmount(p.PayCurrency, p.PayAmount)
	if err != nil {
		return nil, err
	}
	// The aggregate already gives the gross. When individual fields are
	// present, they must not contradict it; a blockchain record can supply
	// the same evidence when these optional fields are absent.
	if tx.PayCurrency != nil && *tx.PayCurrency != amount.Currency {
		return nil, nil
	}
	if tx.PayAmount != nil {
		individual, err := payments.NewAmount(amount.Currency, *tx.PayAmount)
		if err != nil {
			return nil, err
		}
		if amount != individual {
			return nil, nil
		}
	}
	switch tx.Type {
	case "internal":
		if tx.Tx != nil || tx.PayAmount == nil || tx.PayCurrency == nil {
			return nil, nil
		}
	case "blockchain":
		if tx.Tx == nil || tx.Tx.Status != "confirmed" || tx.Tx.Network == "" || tx.Tx.TxHash == "" {
			return nil, nil
		}
		chain, err := payments.NewAmount(tx.Tx.Currency, tx.Tx.Amount)
		if err != nil {
			return nil, err
		}
		if chain != amount {
			return nil, nil
		}
	default:
		return nil, nil
	}
	payer := ""
	if tx.Payer != nil {
		payer = tx.Payer.TelegramID
	}
	fact := payments.Receipt{
		Key:           payments.PaymentKey{Account: page.invoice.Account, ID: tx.Type + ":" + tx.ID},
		ClaimedIntent: page.invoice.IntentID,
		InvoiceID:     page.invoice.ExternalID,
		Payer:         payer,
		Amount:        amount,
		OccurredAt:    p.FinalizedAt.Truncate(time.Microsecond),
		Source:        "xrocket_history",
	}
	if err := fact.Validate(); err != nil {
		return nil, err
	}
	return &fact, nil
}
