// Package transaction participates in an already-open PostgreSQL transaction.
// The caller owns commit, rollback, and the associated commercial operation.
package transaction

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	payments "github.com/notrodans/noxrail/payments/core"

	"github.com/notrodans/noxrail/payments/store/postgres/internal/intentrow"
)

var (
	ErrIntentNotFound      = errors.New("payment intent not found")
	ErrIntentConflict      = errors.New("payment intent terms conflict")
	ErrInvoiceConflict     = errors.New("payment invoice binding conflict")
	ErrDispatchNotReserved = errors.New("invoice dispatch not reserved")
)

// IntentState is the persisted financial intent and its invoice evidence.
// RequestedAt records authorization for a single external dispatch, not proof
// that a provider created an invoice.
type IntentState struct {
	Intent      payments.Intent
	RequestedAt time.Time
	Invoice     *payments.Invoice
}

func lockIntent(ctx context.Context, tx pgx.Tx, id string) (IntentState, error) {
	intent, requested, invoice, err := intentrow.Scan(tx.QueryRow(ctx, intentrow.Select+" FOR UPDATE", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return IntentState{}, ErrIntentNotFound
	}
	if err != nil {
		return IntentState{}, fmt.Errorf("lock payment intent: %w", err)
	}
	return IntentState{Intent: intent, RequestedAt: requested, Invoice: invoice}, nil
}

// CreateIntent creates or reloads the same immutable terms. Reusing an ID for
// different terms is an explicit conflict; no order identity is required.
func CreateIntent(ctx context.Context, tx pgx.Tx, intent payments.Intent) (IntentState, error) {
	if err := intent.Validate(); err != nil {
		return IntentState{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payments.intents(id,provider,environment,merchant,currency,amount,payer)
		VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(id) DO NOTHING`, intent.ID,
		intent.Account.Provider, intent.Account.Environment, intent.Account.Merchant,
		intent.Quote.Currency, intent.Quote.Value, intent.Payer); err != nil {
		return IntentState{}, fmt.Errorf("create payment intent: %w", err)
	}
	state, err := lockIntent(ctx, tx, intent.ID)
	if err != nil {
		return IntentState{}, err
	}
	if state.Intent != intent {
		return IntentState{}, ErrIntentConflict
	}
	return state, nil
}

// ReserveInvoice records one dispatch authorization. Call the provider only
// after the outer transaction commits. A false result is not permission to
// repeat a previous request, including after a network error.
func ReserveInvoice(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	state, err := lockIntent(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if !state.RequestedAt.IsZero() {
		return false, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE payments.intents SET requested_at=statement_timestamp()
		WHERE id=$1 AND requested_at IS NULL`, id)
	if err != nil {
		return false, fmt.Errorf("reserve invoice dispatch: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return false, ErrDispatchNotReserved
	}
	return true, nil
}

// BindInvoice retains a provider-confirmed invoice after dispatch. A repeated
// identical result is safe; a different route or quote cannot replace it.
func BindInvoice(ctx context.Context, tx pgx.Tx, invoice payments.Invoice) error {
	if err := invoice.Validate(); err != nil {
		return err
	}
	state, err := lockIntent(ctx, tx, invoice.IntentID)
	if err != nil {
		return err
	}
	if state.RequestedAt.IsZero() {
		return ErrDispatchNotReserved
	}
	if !invoice.Matches(state.Intent) {
		return ErrInvoiceConflict
	}
	if previous := state.Invoice; previous != nil {
		if previous.ExternalID != invoice.ExternalID || previous.CheckoutURL != invoice.CheckoutURL ||
			!previous.ExpiresAt.Equal(invoice.ExpiresAt) {
			return ErrInvoiceConflict
		}
		return nil
	}
	var expires *time.Time
	if !invoice.ExpiresAt.IsZero() {
		expires = &invoice.ExpiresAt
	}
	_, err = tx.Exec(ctx, `UPDATE payments.intents SET invoice_id=$2,checkout_url=$3,expires_at=$4 WHERE id=$1`,
		invoice.IntentID, invoice.ExternalID, invoice.CheckoutURL, expires)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "intents_provider_invoice" {
			return fmt.Errorf("%w: %w", ErrInvoiceConflict, err)
		}
		return fmt.Errorf("bind payment invoice: %w", err)
	}
	return nil
}
