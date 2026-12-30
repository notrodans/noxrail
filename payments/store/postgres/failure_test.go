package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	payments "github.com/notrodans/noxrail/payments/core"
	"github.com/notrodans/noxrail/payments/store/postgres"
	"github.com/notrodans/noxrail/payments/store/postgres/transaction"
)

func TestReceiptAndRefundPersistenceFailure(t *testing.T) {
	for _, table := range []string{"receipt_observations", "matches", "refund_keys", "refund_observations", "refund_matches"} {
		t.Run(table, func(t *testing.T) {
			db := database(t)
			ctx := t.Context()
			store := postgres.New(db)
			i := intent("checkout")
			prepare(t, store, i)
			r := receipt(i, "charge")
			refund := payments.Refund{Key: r.Key, ID: "refund", Amount: r.Amount, OccurredAt: r.OccurredAt.Add(time.Minute), Source: "history"}
			isRefund := table == "refund_keys" || table == "refund_observations" || table == "refund_matches"
			var call func() (transaction.Result, error)
			wantReceipts := 0
			if isRefund {
				expectReceipt(t, store, r, transaction.Matched)
				wantReceipts = 1
				call = func() (transaction.Result, error) { return store.RecordRefund(ctx, refund) }
			} else {
				call = func() (transaction.Result, error) { return store.RecordReceipt(ctx, r) }
			}

			// Reject an otherwise valid write at a specific persistence boundary.
			// Any earlier writes in the same operation must roll back.
			if _, err := db.Exec(ctx, "ALTER TABLE payments."+table+" ADD CONSTRAINT forced_failure CHECK (false)"); err != nil {
				t.Fatal(err)
			}
			result, err := call()
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "forced_failure" || result != (transaction.Result{}) {
				t.Fatalf("failed write: %+v, %v", result, err)
			}
			count(t, db, "SELECT count(*) FROM payments.receipts", wantReceipts)
			count(t, db, "SELECT count(*) FROM payments.receipt_observations", wantReceipts)
			count(t, db, "SELECT count(*) FROM payments.matches", wantReceipts)
			count(t, db, "SELECT count(*) FROM payments.refund_keys", 0)
			count(t, db, "SELECT count(*) FROM payments.refund_observations", 0)
			count(t, db, "SELECT count(*) FROM payments.refund_matches", 0)

			if _, err := db.Exec(ctx, "ALTER TABLE payments."+table+" DROP CONSTRAINT forced_failure"); err != nil {
				t.Fatal(err)
			}
			result, err = call()
			if err != nil || result.Disposition != transaction.Matched {
				t.Fatalf("retry after rollback: %+v, %v", result, err)
			}
		})
	}
}

func TestIntentPersistenceFailure(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	store := postgres.New(db)
	i := intent("checkout")

	// Reject each state change independently and verify the preceding state
	// survives. This also verifies that errors retain their PostgreSQL cause.
	check := func(expression string, call func() error) {
		t.Helper()
		if _, err := db.Exec(ctx, "ALTER TABLE payments.intents ADD CONSTRAINT forced_failure CHECK ("+expression+")"); err != nil {
			t.Fatal(err)
		}
		var pgErr *pgconn.PgError
		if err := call(); !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "forced_failure" {
			t.Fatalf("failed write: %v", err)
		}
		if _, err := db.Exec(ctx, "ALTER TABLE payments.intents DROP CONSTRAINT forced_failure"); err != nil {
			t.Fatal(err)
		}
	}
	check("false", func() error {
		_, err := store.CreateIntent(ctx, i)
		return err
	})
	count(t, db, "SELECT count(*) FROM payments.intents", 0)
	if _, err := store.CreateIntent(ctx, i); err != nil {
		t.Fatal(err)
	}
	check("requested_at IS NULL", func() error {
		ok, err := store.ReserveInvoice(ctx, i.ID)
		if ok {
			t.Fatal("dispatch authorized despite failed update")
		}
		return err
	})
	state, err := store.Intent(ctx, i.ID)
	if err != nil || !state.RequestedAt.IsZero() {
		t.Fatalf("failed reservation persisted: %+v, %v", state, err)
	}
	if ok, err := store.ReserveInvoice(ctx, i.ID); err != nil || !ok {
		t.Fatalf("reserve: %t, %v", ok, err)
	}
	invoice := payments.Invoice{IntentID: i.ID, Account: i.Account, Quote: i.Quote, CheckoutURL: "https://example.test/checkout"}
	check("checkout_url = ''", func() error { return store.BindInvoice(ctx, invoice) })
	state, err = store.Intent(ctx, i.ID)
	if err != nil || state.Invoice != nil || state.RequestedAt.IsZero() {
		t.Fatalf("failed binding changed reservation: %+v, %v", state, err)
	}
	if err := store.BindInvoice(ctx, invoice); err != nil {
		t.Fatal(err)
	}
}

func TestClosedTransactionRetainsCause(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	i := intent("closed")
	r := receipt(i, "charge")
	refund := payments.Refund{Key: r.Key, ID: "refund", Amount: r.Amount, OccurredAt: r.OccurredAt, Source: "history"}
	for name, call := range map[string]func() error{
		"reserve": func() error { _, err := transaction.ReserveInvoice(ctx, tx, i.ID); return err },
		"receipt": func() error { _, err := transaction.RecordReceipt(ctx, tx, r); return err },
		"refund":  func() error { _, err := transaction.RecordRefund(ctx, tx, refund); return err },
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, pgx.ErrTxClosed) {
				t.Fatalf("closed transaction cause: %v", err)
			}
		})
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 0)
	count(t, db, "SELECT count(*) FROM payments.refund_keys", 0)
}

func TestRefundRequiresUnambiguousFinancialMatch(t *testing.T) {
	db := database(t)
	store := postgres.New(db)

	for _, tc := range []struct {
		name string
		base func(*testing.T, *postgres.Store, payments.Receipt)
		want transaction.Disposition
	}{
		{"unmatched", func(t *testing.T, s *postgres.Store, r payments.Receipt) {
			r.ClaimedIntent = ""
			expectReceipt(t, s, r, transaction.Incomplete)
		}, transaction.Recorded},
		{"conflicting receipt", func(t *testing.T, s *postgres.Store, r payments.Receipt) {
			expectReceipt(t, s, r, transaction.Matched)
			r.Amount.Value = "99"
			expectReceipt(t, s, r, transaction.Conflict)
		}, transaction.Conflict},
		{"partial refund", func(t *testing.T, s *postgres.Store, r payments.Receipt) {
			expectReceipt(t, s, r, transaction.Matched)
		}, transaction.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := intent(tc.name)
			prepare(t, store, i)
			r := receipt(i, tc.name)
			tc.base(t, store, r)
			refund := payments.Refund{Key: r.Key, ID: tc.name + "-refund", Amount: r.Amount, OccurredAt: r.OccurredAt, Source: "history"}
			if tc.name == "partial refund" {
				refund.Amount.Value = "50"
			}
			result := expectRefund(t, store, refund, tc.want)
			if result.ReceiptID <= 0 {
				t.Fatal("refund lost physical payment association")
			}
		})
	}
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 3)
	count(t, db, "SELECT count(*) FROM payments.refund_matches", 0)
}
