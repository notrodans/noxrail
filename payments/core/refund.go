package payments

import (
	"errors"
	"time"
)

// Refund records an authenticated, confirmed reversal. Some providers use
// the original charge ID as the refund ID; refund and payment identity are
// therefore separate namespaces. Confirmed return of funds is not permission
// to revoke an unrelated entitlement.
type Refund struct {
	Key        PaymentKey
	ID         string
	Amount     Amount
	OccurredAt time.Time
	Source     string
}

// Validate checks the shape of an authenticated refund observation.
func (r Refund) Validate() error {
	if err := r.Key.Validate(); err != nil {
		return err
	}
	if !opaque(r.ID, 256) || !validTime(r.OccurredAt) || !assetCode.MatchString(r.Source) {
		return errors.New("invalid refund receipt")
	}
	return r.Amount.Validate()
}

// FullRefund reports an exact full reversal of this physical payment. A
// different charge or amount must remain separately recorded for review.
func (r Refund) FullRefund(receipt Receipt) bool {
	return r.Validate() == nil && receipt.Validate() == nil &&
		r.Key == receipt.Key && r.Amount == receipt.Amount
}
