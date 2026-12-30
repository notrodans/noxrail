package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	payments "github.com/notrodans/noxrail/payments/core"
)

// Disposition describes the effect of this observation in the local financial
// ledger, not the status of a commercial order.
type Disposition string

const (
	Matched    Disposition = "matched"
	Replay     Disposition = "replay"
	Incomplete Disposition = "incomplete"
	Mismatched Disposition = "mismatched"
	Additional Disposition = "additional"
	Conflict   Disposition = "conflict"
	Reversed   Disposition = "refund_already_recorded"
	Recorded   Disposition = "recorded"
)

// Result identifies retained evidence and, if relevant, its matched intent.
// Matched denotes a new financial match in the enclosing transaction. It does
// not by itself permit an external product effect.
type Result struct {
	Disposition   Disposition
	ReceiptID     int64
	ObservationID int64
	IntentID      string
}

// Both receipt and refund paths lock the complete physical-payment identity,
// including when no receipt row exists. Hash collisions only serialize work;
// unique constraints enforce actual identity.
func lockPayment(ctx context.Context, tx pgx.Tx, key payments.PaymentKey) error {
	identity, err := json.Marshal(key)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 5813))`, string(identity)); err != nil {
		return fmt.Errorf("lock physical payment: %w", err)
	}
	return nil
}

func receiptID(ctx context.Context, tx pgx.Tx, key payments.PaymentKey) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM payments.receipts
		WHERE provider=$1 AND environment=$2 AND merchant=$3 AND payment_id=$4`,
		key.Account.Provider, key.Account.Environment, key.Account.Merchant, key.ID).Scan(&id)
	return id, err
}

func retainReceipt(ctx context.Context, tx pgx.Tx, receipt payments.Receipt) (Result, error) {
	account := receipt.Key.Account
	var result Result
	if _, err := tx.Exec(ctx, `INSERT INTO payments.receipts(provider,environment,merchant,payment_id)
		VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, account.Provider, account.Environment, account.Merchant, receipt.Key.ID); err != nil {
		return result, fmt.Errorf("retain payment identity: %w", err)
	}
	id, err := receiptID(ctx, tx, receipt.Key)
	if err != nil {
		return result, err
	}
	result.ReceiptID = id
	args := []any{id, receipt.ClaimedIntent, receipt.InvoiceID, receipt.Payer,
		receipt.Amount.Currency, receipt.Amount.Value, receipt.OccurredAt, receipt.Source}
	err = tx.QueryRow(ctx, `INSERT INTO payments.receipt_observations(
		receipt_id,claimed_intent,invoice_id,payer,currency,amount,occurred_at,source)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING id`, args...).Scan(&result.ObservationID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM payments.receipt_observations WHERE receipt_id=$1
			AND claimed_intent=$2 AND invoice_id=$3 AND payer=$4 AND currency=$5 AND amount=$6 AND occurred_at=$7 AND source=$8`,
			args...).Scan(&result.ObservationID)
	}
	if err != nil {
		return Result{}, fmt.Errorf("retain payment observation: %w", err)
	}
	return result, nil
}

// The merged view is used only to find contradictions among all retained
// observations. It is not a manufactured receipt or a source of correlation.
func conflictingReceipts(ctx context.Context, tx pgx.Tx, id int64, receipt payments.Receipt) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT claimed_intent,invoice_id,payer,currency,amount,occurred_at,source
		FROM payments.receipt_observations WHERE receipt_id=$1`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	seen := receipt
	for rows.Next() {
		prior := payments.Receipt{Key: receipt.Key}
		if err := rows.Scan(&prior.ClaimedIntent, &prior.InvoiceID, &prior.Payer,
			&prior.Amount.Currency, &prior.Amount.Value, &prior.OccurredAt, &prior.Source); err != nil {
			return false, err
		}
		if !seen.Compatible(prior) {
			return true, nil
		}
		if seen.ClaimedIntent == "" {
			seen.ClaimedIntent = prior.ClaimedIntent
		}
		if seen.InvoiceID == "" {
			seen.InvoiceID = prior.InvoiceID
		}
		if seen.Payer == "" {
			seen.Payer = prior.Payer
		}
	}
	return false, rows.Err()
}

// RecordReceipt retains verified evidence even when it cannot match. An intent
// can match at most one charge. A distinct extra charge remains in the ledger,
// and the application decides whether fulfillment or review is appropriate.
func RecordReceipt(ctx context.Context, tx pgx.Tx, receipt payments.Receipt) (Result, error) {
	if err := receipt.Validate(); err != nil {
		return Result{}, err
	}
	if err := lockPayment(ctx, tx, receipt.Key); err != nil {
		return Result{}, err
	}
	result, err := retainReceipt(ctx, tx, receipt)
	if err != nil {
		return Result{}, err
	}
	err = tx.QueryRow(ctx, `SELECT intent_id FROM payments.matches WHERE receipt_id=$1`, result.ReceiptID).Scan(&result.IntentID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}
	if conflict, err := conflictingReceipts(ctx, tx, result.ReceiptID, receipt); err != nil {
		return Result{}, err
	} else if conflict {
		result.Disposition = Conflict
		return result, nil
	}
	if result.IntentID != "" {
		result.Disposition = Replay
		return result, nil
	}
	if disposition, err := priorRefund(ctx, tx, receipt); err != nil {
		return Result{}, err
	} else if disposition != "" {
		result.Disposition = disposition
		return result, nil
	}
	if receipt.ClaimedIntent == "" {
		result.Disposition = Incomplete
		return result, nil
	}
	state, err := lockIntent(ctx, tx, receipt.ClaimedIntent)
	if errors.Is(err, ErrIntentNotFound) {
		result.Disposition = Incomplete
		return result, nil
	}
	if err != nil {
		return Result{}, err
	}
	match, err := payments.MatchReceipt(state.Intent, state.Invoice, receipt)
	if err != nil {
		return Result{}, err
	}
	switch match {
	case payments.Mismatched:
		result.Disposition = Mismatched
		return result, nil
	case payments.Incomplete:
		result.Disposition = Incomplete
		return result, nil
	case payments.Matched:
		if state.RequestedAt.IsZero() {
			result.Disposition = Incomplete
			return result, nil
		}
	default:
		return Result{}, errors.New("invalid financial match result")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO payments.matches(intent_id,receipt_id,observation_id)
		VALUES($1,$2,$3) ON CONFLICT(intent_id) DO NOTHING`, state.Intent.ID, result.ReceiptID, result.ObservationID)
	if err != nil {
		return Result{}, fmt.Errorf("record financial match: %w", err)
	}
	if tag.RowsAffected() == 0 {
		result.Disposition = Additional
		return result, nil
	}
	result.Disposition, result.IntentID = Matched, state.Intent.ID
	return result, nil
}
