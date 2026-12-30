package transaction

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	payments "github.com/notrodans/noxrail/payments/core"
)

// Any previously confirmed refund blocks a new allocation. An exact full
// reversal and contradictory financial evidence remain distinct outcomes.
func priorRefund(ctx context.Context, tx pgx.Tx, receipt payments.Receipt) (Disposition, error) {
	account := receipt.Key.Account
	rows, err := tx.Query(ctx, `SELECT o.refund_id,o.currency,o.amount,o.occurred_at,o.source,k.payment_id
		FROM payments.refund_observations o JOIN payments.refund_keys k USING(provider,environment,merchant,refund_id)
		WHERE o.provider=$1 AND o.environment=$2 AND o.merchant=$3 AND o.payment_id=$4`,
		account.Provider, account.Environment, account.Merchant, receipt.Key.ID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var result Disposition
	var firstRefundID string
	for rows.Next() {
		refund := payments.Refund{Key: receipt.Key}
		var boundPayment string
		if err := rows.Scan(&refund.ID, &refund.Amount.Currency, &refund.Amount.Value, &refund.OccurredAt, &refund.Source, &boundPayment); err != nil {
			return "", err
		}
		if boundPayment != receipt.Key.ID || !refund.FullRefund(receipt) ||
			(firstRefundID != "" && firstRefundID != refund.ID) {
			result = Conflict
		} else if result == "" {
			result = Reversed
		}
		if firstRefundID == "" {
			firstRefundID = refund.ID
		}
	}
	return result, rows.Err()
}

// RecordRefund retains an authenticated refund even before its payment is
// known. Only one exact full reversal of an already-matched payment can
// create a new refund match. Product revocation remains application-owned.
func RecordRefund(ctx context.Context, tx pgx.Tx, refund payments.Refund) (Result, error) {
	if err := refund.Validate(); err != nil {
		return Result{}, err
	}
	if err := lockPayment(ctx, tx, refund.Key); err != nil {
		return Result{}, err
	}
	account := refund.Key.Account
	// A refund identity is scoped to the merchant and bound to one charge.
	// Retain conflicting observations, but never reverse another payment.
	if _, err := tx.Exec(ctx, `INSERT INTO payments.refund_keys(provider,environment,merchant,refund_id,payment_id)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
		account.Provider, account.Environment, account.Merchant, refund.ID, refund.Key.ID); err != nil {
		return Result{}, fmt.Errorf("retain refund identity: %w", err)
	}
	var boundPayment string
	if err := tx.QueryRow(ctx, `SELECT payment_id FROM payments.refund_keys
		WHERE provider=$1 AND environment=$2 AND merchant=$3 AND refund_id=$4`,
		account.Provider, account.Environment, account.Merchant, refund.ID).Scan(&boundPayment); err != nil {
		return Result{}, err
	}
	args := []any{account.Provider, account.Environment, account.Merchant, refund.Key.ID,
		refund.ID, refund.Amount.Currency, refund.Amount.Value, refund.OccurredAt, refund.Source}
	result := Result{Disposition: Recorded}
	err := tx.QueryRow(ctx, `INSERT INTO payments.refund_observations(
		provider,environment,merchant,payment_id,refund_id,currency,amount,occurred_at,source)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING RETURNING id`, args...).Scan(&result.ObservationID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM payments.refund_observations
			WHERE provider=$1 AND environment=$2 AND merchant=$3 AND payment_id=$4 AND refund_id=$5
			AND currency=$6 AND amount=$7 AND occurred_at=$8 AND source=$9`, args...).Scan(&result.ObservationID)
	}
	if err != nil {
		return Result{}, fmt.Errorf("retain refund observation: %w", err)
	}
	if boundPayment != refund.Key.ID {
		result.Disposition = Conflict
		return result, nil
	}
	id, err := receiptID(ctx, tx, refund.Key)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}
	result.ReceiptID = id
	rows, err := tx.Query(ctx, `SELECT refund_id,currency,amount FROM payments.refund_observations
		WHERE provider=$1 AND environment=$2 AND merchant=$3 AND payment_id=$4`,
		account.Provider, account.Environment, account.Merchant, refund.Key.ID)
	if err != nil {
		return Result{}, err
	}
	conflicting := false
	for rows.Next() {
		var id string
		var amount payments.Amount
		if err := rows.Scan(&id, &amount.Currency, &amount.Value); err != nil {
			rows.Close()
			return Result{}, err
		}
		if id != refund.ID || amount != refund.Amount {
			conflicting = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Result{}, err
	}
	if conflicting {
		result.Disposition = Conflict
		return result, nil
	}
	if id == 0 {
		return result, nil
	}
	receipt := payments.Receipt{Key: refund.Key}
	err = tx.QueryRow(ctx, `SELECT m.intent_id,o.claimed_intent,o.invoice_id,o.payer,o.currency,o.amount,o.occurred_at,o.source
		FROM payments.matches m JOIN payments.receipt_observations o ON o.id=m.observation_id
		WHERE m.receipt_id=$1`, id).Scan(&result.IntentID, &receipt.ClaimedIntent, &receipt.InvoiceID,
		&receipt.Payer, &receipt.Amount.Currency, &receipt.Amount.Value, &receipt.OccurredAt, &receipt.Source)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return Result{}, err
	}
	if conflict, err := conflictingReceipts(ctx, tx, id, receipt); err != nil {
		return Result{}, err
	} else if conflict {
		result.Disposition = Conflict
		return result, nil
	}
	if !refund.FullRefund(receipt) {
		result.Disposition = Conflict
		return result, nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO payments.refund_matches(receipt_id,refund_observation_id)
		VALUES($1,$2) ON CONFLICT(receipt_id) DO NOTHING`, id, result.ObservationID)
	if err != nil {
		return Result{}, fmt.Errorf("match full refund: %w", err)
	}
	if tag.RowsAffected() == 0 {
		result.Disposition = Replay
	} else {
		result.Disposition = Matched
	}
	return result, nil
}
