package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	payments "github.com/notrodans/noxrail/payments/core"
	"github.com/notrodans/noxrail/payments/store/postgres"
	"github.com/notrodans/noxrail/payments/store/postgres/transaction"
)

func database(t *testing.T) *pgxpool.Pool {
	t.Helper()
	initdb, err := exec.LookPath("initdb")
	if err != nil {
		config, err := exec.LookPath("pg_config")
		if err != nil {
			t.Skip("PostgreSQL binaries unavailable")
		}
		output, err := exec.CommandContext(t.Context(), config, "--bindir").Output()
		if err != nil {
			t.Fatal(err)
		}
		initdb = filepath.Join(strings.TrimSpace(string(output)), "initdb")
		if _, err := os.Stat(initdb); err != nil {
			t.Skip("PostgreSQL binaries unavailable")
		}
	}
	dir, err := os.MkdirTemp("", "noxrail-payments-pg-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	data := filepath.Join(dir, "data")
	if out, err := exec.CommandContext(t.Context(), initdb, "-D", data, "--no-locale", "--auth=trust", "--username=noxrail").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v: %s", err, out)
	}
	pgctl := filepath.Join(filepath.Dir(initdb), "pg_ctl")
	if out, err := exec.CommandContext(t.Context(), pgctl, "-D", data, "-l", filepath.Join(dir, "postgres.log"), "-o", "-h '' -k "+dir+" -p 5432 -c fsync=off", "-w", "start").CombinedOutput(); err != nil {
		t.Fatalf("pg_ctl: %v: %s", err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, pgctl, "-D", data, "-m", "fast", "-w", "stop").CombinedOutput(); err != nil {
			t.Errorf("pg_ctl stop: %v: %s", err, out)
		}
	})
	pool, err := pgxpool.New(t.Context(), fmt.Sprintf("host=%s port=5432 user=noxrail dbname=postgres sslmode=disable", dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migration, err := fs.ReadFile(postgres.Migrations(), "migrations/00001_payments.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), string(migration)); err != nil {
		t.Fatal(err)
	}
	return pool
}

func intent(id string) payments.Intent {
	return payments.Intent{
		ID: id, Account: payments.Account{Provider: "stars", Environment: "test", Merchant: "123"},
		Quote: payments.Amount{Currency: "XTR", Value: "100"}, Payer: "456",
	}
}

func receipt(i payments.Intent, id string) payments.Receipt {
	return payments.Receipt{
		Key: payments.PaymentKey{Account: i.Account, ID: id}, ClaimedIntent: i.ID, Payer: i.Payer,
		Amount: i.Quote, OccurredAt: time.Unix(1000, 0), Source: "webhook",
	}
}

func prepare(t *testing.T, store *postgres.Store, i payments.Intent) {
	t.Helper()
	if _, err := store.CreateIntent(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ReserveInvoice(t.Context(), i.ID); err != nil || !ok {
		t.Fatalf("reserve invoice: %t %v", ok, err)
	}
}

func expectReceipt(t *testing.T, store *postgres.Store, r payments.Receipt, want transaction.Disposition) transaction.Result {
	t.Helper()
	result, err := store.RecordReceipt(t.Context(), r)
	if err != nil || result.Disposition != want || result.ReceiptID <= 0 || result.ObservationID <= 0 {
		t.Fatalf("receipt = %+v, %v; want %s", result, err, want)
	}
	return result
}

func expectRefund(t *testing.T, store *postgres.Store, r payments.Refund, want transaction.Disposition) transaction.Result {
	t.Helper()
	result, err := store.RecordRefund(t.Context(), r)
	if err != nil || result.Disposition != want || result.ObservationID <= 0 {
		t.Fatalf("refund = %+v, %v; want %s", result, err, want)
	}
	return result
}

func count(t *testing.T, db *pgxpool.Pool, query string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRow(t.Context(), query).Scan(&got); err != nil || got != want {
		t.Fatalf("count = %d, %v; want %d (%s)", got, err, want, query)
	}
}

func TestIntentAndInvoiceLifecycle(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	ctx := t.Context()
	i := intent("intent")
	first, err := store.CreateIntent(ctx, i)
	if err != nil || first.Intent != i || !first.RequestedAt.IsZero() {
		t.Fatalf("create: %+v %v", first, err)
	}
	again, err := store.CreateIntent(ctx, i)
	if err != nil || again.Intent != first.Intent {
		t.Fatalf("replay: %+v %v", again, err)
	}
	changed := i
	changed.Quote.Value = "200"
	if _, err := store.CreateIntent(ctx, changed); !errors.Is(err, transaction.ErrIntentConflict) {
		t.Fatalf("intent conflict: %v", err)
	}
	if _, err := store.Intent(ctx, "missing"); !errors.Is(err, transaction.ErrIntentNotFound) {
		t.Fatalf("missing intent: %v", err)
	}
	if _, err := store.ReserveInvoice(ctx, "missing"); !errors.Is(err, transaction.ErrIntentNotFound) {
		t.Fatalf("missing reserve: %v", err)
	}
	invoice := payments.Invoice{IntentID: i.ID, Account: i.Account, Quote: i.Quote, ExternalID: "physical-invoice", CheckoutURL: "https://example.test/invoice", ExpiresAt: time.Unix(2000, 0).UTC()}
	if err := store.BindInvoice(ctx, invoice); !errors.Is(err, transaction.ErrDispatchNotReserved) {
		t.Fatalf("binding without reservation: %v", err)
	}
	var group sync.WaitGroup
	var wins atomic.Int32
	for range 16 {
		group.Go(func() {
			ok, err := store.ReserveInvoice(ctx, i.ID)
			if err != nil {
				t.Error(err)
			}
			if ok {
				wins.Add(1)
			}
		})
	}
	group.Wait()
	if wins.Load() != 1 {
		t.Fatalf("dispatch permits: %d", wins.Load())
	}
	for range 2 {
		if err := store.BindInvoice(ctx, invoice); err != nil {
			t.Fatal(err)
		}
	}
	state, err := store.Intent(ctx, i.ID)
	if err != nil || state.Invoice == nil || state.RequestedAt.IsZero() || *state.Invoice != invoice {
		t.Fatalf("bound invoice: %+v %v", state, err)
	}
	changedInvoice := invoice
	changedInvoice.CheckoutURL = "https://example.test/other"
	if err := store.BindInvoice(ctx, changedInvoice); !errors.Is(err, transaction.ErrInvoiceConflict) {
		t.Fatalf("replacement: %v", err)
	}
	other := intent("other")
	prepare(t, store, other)
	changedInvoice = invoice
	changedInvoice.IntentID = other.ID
	if err := store.BindInvoice(ctx, changedInvoice); !errors.Is(err, transaction.ErrInvoiceConflict) {
		t.Fatalf("cross-intent external invoice: %v", err)
	}
}

func TestReceiptRetentionAndMatching(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	i := intent("one")
	prepare(t, store, i)
	r := receipt(i, "charge")
	first := expectReceipt(t, store, r, transaction.Matched)
	if first.IntentID != i.ID {
		t.Fatal("wrong match")
	}
	history := r
	history.Source = "history"
	history.Payer = ""
	history.OccurredAt = history.OccurredAt.Add(time.Second)
	replay := expectReceipt(t, store, history, transaction.Replay)
	if replay.ReceiptID != first.ReceiptID || replay.ObservationID == first.ObservationID {
		t.Fatal("history and webhook must share payment, not observation")
	}
	expectReceipt(t, store, receipt(i, "extra"), transaction.Additional)
	conflict := r
	conflict.Amount.Value = "99"
	expectReceipt(t, store, conflict, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.receipts", 2)
	count(t, db, "SELECT count(*) FROM payments.receipt_observations", 4)
	count(t, db, "SELECT count(*) FROM payments.matches", 1)

	unknown := receipt(intent("missing"), "unknown")
	expectReceipt(t, store, unknown, transaction.Incomplete)
	noPayer := intent("later")
	prepare(t, store, noPayer)
	incomplete := receipt(noPayer, "known-later")
	incomplete.Payer = ""
	expectReceipt(t, store, incomplete, transaction.Incomplete)
	complete := receipt(noPayer, "known-later")
	expectReceipt(t, store, complete, transaction.Matched)
	wrong := intent("wrong")
	prepare(t, store, wrong)
	bad := receipt(wrong, "wrong-quote")
	bad.Amount.Value = "999"
	expectReceipt(t, store, bad, transaction.Mismatched)
	unreserved := intent("unreserved")
	if _, err := store.CreateIntent(t.Context(), unreserved); err != nil {
		t.Fatal(err)
	}
	expectReceipt(t, store, receipt(unreserved, "not-reserved"), transaction.Incomplete)
	count(t, db, "SELECT count(*) FROM payments.matches", 2)
}

func TestConfirmedPaymentApplicationTransaction(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	store := postgres.New(db)
	if _, err := db.Exec(ctx, `CREATE TABLE client_grants (purchase_id text PRIMARY KEY, receipt_id bigint UNIQUE NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	i := intent("checkout")
	prepare(t, store, i)
	r := receipt(i, "charge")
	injected := errors.New("application write failed")
	apply := func(r payments.Receipt, fail bool) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			result, err := transaction.RecordReceipt(ctx, tx, r)
			if err != nil {
				return err
			}
			if result.Disposition == transaction.Matched {
				if _, err = tx.Exec(ctx, `INSERT INTO client_grants VALUES('purchase', $1) ON CONFLICT(purchase_id) DO NOTHING`, result.ReceiptID); err != nil {
					return err
				}
				if fail {
					return injected
				}
			}
			return nil
		})
	}
	if err := apply(r, true); !errors.Is(err, injected) {
		t.Fatalf("rollback: %v", err)
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 0)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
	count(t, db, "SELECT count(*) FROM client_grants", 0)
	var group sync.WaitGroup
	for _, event := range []payments.Receipt{r, receipt(i, "extra"), r} {
		group.Go(func() {
			if err := apply(event, false); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	count(t, db, "SELECT count(*) FROM payments.receipts", 2)
	count(t, db, "SELECT count(*) FROM payments.matches", 1)
	count(t, db, "SELECT count(*) FROM client_grants", 1)

	// A different provider and different intent may fund the same order.
	other := intent("second-provider")
	other.Account = payments.Account{Provider: "xrocket", Environment: "testnet", Merchant: "app"}
	other.Quote = payments.Amount{Currency: "USDT", Value: "5.25"}
	other.Payer = ""
	prepare(t, store, other)
	if err := apply(receipt(other, "other-charge"), false); err != nil {
		t.Fatal(err)
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 3)
	count(t, db, "SELECT count(*) FROM payments.matches", 2)
	count(t, db, "SELECT count(*) FROM client_grants", 1)
}

func TestRefundOrderAndReplay(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	store := postgres.New(db)
	i := intent("refund-before")
	prepare(t, store, i)
	r := receipt(i, "charge-a")
	refund := payments.Refund{Key: r.Key, ID: "refund-a", Amount: r.Amount, OccurredAt: r.OccurredAt.Add(time.Minute), Source: "webhook"}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if result, err := transaction.RecordRefund(ctx, tx, refund); err != nil || result.Disposition != transaction.Recorded {
		t.Fatalf("early refund: %+v %v", result, err)
	}
	type response struct {
		r   transaction.Result
		err error
	}
	done := make(chan response, 1)
	go func() { r, err := store.RecordReceipt(ctx, r); done <- response{r, err} }()
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.err != nil || out.r.Disposition != transaction.Reversed {
		t.Fatalf("late receipt: %+v", out)
	}
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
	count(t, db, "SELECT count(*) FROM payments.receipts", 1)

	other := intent("refund-after")
	prepare(t, store, other)
	r = receipt(other, "charge-b")
	p := expectReceipt(t, store, r, transaction.Matched)
	refund = payments.Refund{Key: r.Key, ID: "refund-b", Amount: r.Amount, OccurredAt: r.OccurredAt.Add(time.Minute), Source: "webhook"}
	result := expectRefund(t, store, refund, transaction.Matched)
	if result.ReceiptID != p.ReceiptID || result.IntentID != other.ID {
		t.Fatal("refund did not correlate to original payment")
	}
	expectRefund(t, store, refund, transaction.Replay)
	history := refund
	history.Source = "history"
	expectRefund(t, store, history, transaction.Replay)
	partial := refund
	partial.Amount.Value = "50"
	expectRefund(t, store, partial, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 4)
	count(t, db, "SELECT count(*) FROM payments.refund_matches", 1)
}

func TestLateInvoiceReadbackAndMismatch(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	i := intent("xrocket")
	i.Account = payments.Account{Provider: "xrocket", Environment: "testnet", Merchant: "app"}
	i.Quote = payments.Amount{Currency: "USDT", Value: "8.49"}
	i.Payer = ""
	prepare(t, store, i)
	r := receipt(i, "physical")
	r.InvoiceID = "provider-invoice"
	expectReceipt(t, store, r, transaction.Incomplete)
	invoice := payments.Invoice{IntentID: i.ID, Account: i.Account, Quote: i.Quote, ExternalID: r.InvoiceID, CheckoutURL: "https://example.test/invoice"}
	if err := store.BindInvoice(t.Context(), invoice); err != nil {
		t.Fatal(err)
	}
	expectReceipt(t, store, r, transaction.Matched)
	r.Key.ID = "another-charge"
	r.InvoiceID = "wrong-invoice"
	expectReceipt(t, store, r, transaction.Mismatched)
	count(t, db, "SELECT count(*) FROM payments.matches", 1)
	count(t, db, "SELECT count(*) FROM payments.receipts", 2)
}

func TestSameRefundCannotReverseDifferentCharge(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	a, b := intent("a"), intent("b")
	prepare(t, store, a)
	prepare(t, store, b)
	ra, rb := receipt(a, "a-charge"), receipt(b, "b-charge")
	expectReceipt(t, store, ra, transaction.Matched)
	expectReceipt(t, store, rb, transaction.Matched)
	refund := payments.Refund{ID: "refund-one", Key: ra.Key, Amount: ra.Amount, OccurredAt: ra.OccurredAt, Source: "history"}
	expectRefund(t, store, refund, transaction.Matched)
	refund.Key = rb.Key
	expectRefund(t, store, refund, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.refund_matches", 1)
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 2)
}

func TestCommitFailureRollsBackFinancialMatch(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	store := postgres.New(db)
	if _, err := db.Exec(ctx, `CREATE TABLE client_orders(id text PRIMARY KEY);
	CREATE TABLE client_grants (order_id text REFERENCES client_orders(id) DEFERRABLE INITIALLY DEFERRED, receipt_id bigint UNIQUE NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	i := intent("checkout")
	prepare(t, store, i)
	r := receipt(i, "charge")
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		result, err := transaction.RecordReceipt(ctx, tx, r)
		if err != nil {
			return err
		}
		if result.Disposition != transaction.Matched {
			return errors.New("new receipt not matched")
		}
		_, err = tx.Exec(ctx, `INSERT INTO client_grants VALUES('missing-order',$1)`, result.ReceiptID)
		return err
	})
	if err == nil {
		t.Fatal("expected deferred constraint failure at commit")
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 0)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
	count(t, db, "SELECT count(*) FROM client_grants", 0)
	expectReceipt(t, store, r, transaction.Matched)
}

func TestRefundMismatchBeforeReceipt(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	i := intent("checkout")
	prepare(t, store, i)
	r := receipt(i, "charge")
	refund := payments.Refund{ID: "partial", Key: r.Key, Amount: payments.Amount{Currency: "XTR", Value: "1"}, OccurredAt: r.OccurredAt, Source: "webhook"}
	expectRefund(t, store, refund, transaction.Recorded)
	expectReceipt(t, store, r, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
	count(t, db, "SELECT count(*) FROM payments.receipts", 1)
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 1)
}

func TestConflictBeforeMatchIsRetained(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	a, b := intent("a"), intent("b")
	prepare(t, store, a)
	prepare(t, store, b)
	r := receipt(a, "charge")
	r.Payer = ""
	expectReceipt(t, store, r, transaction.Incomplete)
	r = receipt(b, "charge")
	expectReceipt(t, store, r, transaction.Conflict)
	r = receipt(a, "charge")
	expectReceipt(t, store, r, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.receipts", 1)
	count(t, db, "SELECT count(*) FROM payments.receipt_observations", 3)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
}

func TestInvalidInputAndPersistenceFailure(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	ctx := t.Context()
	i := intent("invalid")
	bad := i
	bad.Quote.Value = "0"
	if _, err := store.CreateIntent(ctx, bad); err == nil {
		t.Fatal("invalid intent accepted")
	}
	badInvoice := payments.Invoice{IntentID: i.ID, Account: i.Account, Quote: i.Quote}
	if err := store.BindInvoice(ctx, badInvoice); err == nil {
		t.Fatal("invalid invoice accepted")
	}
	prepare(t, store, i)
	badInvoice.CheckoutURL = "https://example.test/x"
	badInvoice.Quote.Value = "1000"
	if err := store.BindInvoice(ctx, badInvoice); !errors.Is(err, transaction.ErrInvoiceConflict) {
		t.Fatalf("invoice quote: %v", err)
	}
	badInvoice.Quote = i.Quote
	badInvoice.IntentID = "missing"
	if err := store.BindInvoice(ctx, badInvoice); !errors.Is(err, transaction.ErrIntentNotFound) {
		t.Fatalf("invoice missing: %v", err)
	}

	r := receipt(i, "not-retained")
	r.Source = ""
	if _, err := store.RecordReceipt(ctx, r); err == nil {
		t.Fatal("invalid receipt accepted")
	}
	refund := payments.Refund{Key: r.Key, ID: "", Amount: r.Amount, OccurredAt: r.OccurredAt, Source: "history"}
	if _, err := store.RecordRefund(ctx, refund); err == nil {
		t.Fatal("invalid refund accepted")
	}
	if _, err := db.Exec(ctx, `ALTER TABLE payments.receipts ADD CONSTRAINT probe_failure CHECK(payment_id<>'not-retained')`); err != nil {
		t.Fatal(err)
	}
	r.Source = "history"
	if _, err := store.RecordReceipt(ctx, r); err == nil {
		t.Fatal("constraint failure hidden")
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 0)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.Intent(canceled, i.ID); err == nil {
		t.Fatal("canceled read succeeded")
	}
	if _, err := store.CreateIntent(canceled, intent("canceled")); err == nil {
		t.Fatal("canceled create succeeded")
	}
	if ok, err := store.ReserveInvoice(canceled, i.ID); err == nil || ok {
		t.Fatal("canceled reservation granted")
	}
	badInvoice.IntentID = i.ID
	if err := store.BindInvoice(canceled, badInvoice); err == nil {
		t.Fatal("canceled bind succeeded")
	}
	if _, err := store.RecordReceipt(canceled, receipt(i, "cancel")); err == nil {
		t.Fatal("canceled receipt succeeded")
	}
	refund.ID = "cancel-refund"
	if _, err := store.RecordRefund(canceled, refund); err == nil {
		t.Fatal("canceled refund succeeded")
	}
	count(t, db, "SELECT count(*) FROM payments.receipts", 0)
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 0)
}

func TestConflictingEarlyRefundObservations(t *testing.T) {
	db := database(t)
	store := postgres.New(db)
	i := intent("one")
	prepare(t, store, i)
	r := receipt(i, "charge")
	refund := payments.Refund{Key: r.Key, ID: "refund1", Amount: r.Amount, OccurredAt: r.OccurredAt, Source: "history"}
	expectRefund(t, store, refund, transaction.Recorded)
	refund.ID = "refund2"
	expectRefund(t, store, refund, transaction.Conflict)
	expectReceipt(t, store, r, transaction.Conflict)
	count(t, db, "SELECT count(*) FROM payments.refund_observations", 2)
	count(t, db, "SELECT count(*) FROM payments.matches", 0)
}
