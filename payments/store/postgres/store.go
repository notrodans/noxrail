// Package postgres provides durable storage for the independent payment model.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	payments "github.com/notrodans/noxrail/payments/core"

	"github.com/notrodans/noxrail/payments/store/postgres/internal/intentrow"
	"github.com/notrodans/noxrail/payments/store/postgres/transaction"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations exposes versioned SQL for the application's migration journal.
// The module never runs DDL implicitly or creates its own migration journal.
func Migrations() fs.FS {
	return migrations
}

// Store provides ordinary standalone operations. For composition with another
// owner, call the transaction package with the application's existing pgx.Tx.
type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Intent reads the latest persisted state without starting a transaction.
func (s *Store) Intent(ctx context.Context, id string) (transaction.IntentState, error) {
	intent, requested, invoice, err := intentrow.Scan(s.pool.QueryRow(ctx, intentrow.Select, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return transaction.IntentState{}, transaction.ErrIntentNotFound
	}
	if err != nil {
		return transaction.IntentState{}, err
	}
	return transaction.IntentState{Intent: intent, RequestedAt: requested, Invoice: invoice}, nil
}

func (s *Store) CreateIntent(ctx context.Context, intent payments.Intent) (transaction.IntentState, error) {
	var state transaction.IntentState
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		state, err = transaction.CreateIntent(ctx, tx, intent)
		return err
	})
	if err != nil {
		return transaction.IntentState{}, err
	}
	return state, nil
}

func (s *Store) ReserveInvoice(ctx context.Context, id string) (bool, error) {
	var reserved bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		reserved, err = transaction.ReserveInvoice(ctx, tx, id)
		return err
	})
	return reserved && err == nil, err
}

func (s *Store) BindInvoice(ctx context.Context, invoice payments.Invoice) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return transaction.BindInvoice(ctx, tx, invoice)
	})
}

func (s *Store) RecordReceipt(ctx context.Context, receipt payments.Receipt) (transaction.Result, error) {
	var result transaction.Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		result, err = transaction.RecordReceipt(ctx, tx, receipt)
		return err
	})
	if err != nil {
		return transaction.Result{}, err
	}
	return result, nil
}

func (s *Store) RecordRefund(ctx context.Context, refund payments.Refund) (transaction.Result, error) {
	var result transaction.Result
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		result, err = transaction.RecordRefund(ctx, tx, refund)
		return err
	})
	if err != nil {
		return transaction.Result{}, err
	}
	return result, nil
}
