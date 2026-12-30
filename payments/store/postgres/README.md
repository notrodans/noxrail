# Payments PostgreSQL

The PostgreSQL adapter owns financial persistence in the `payments` schema.
Apply [the SQL migration](migrations/00001_payments.sql) in the application's
existing migration journal. Copy and number it with the other application
migrations; no runtime constructor applies DDL.

Use the ordinary `Store` for independent financial operations. When the
application needs to atomically record a financial match and change its own
data, use the narrow `transaction` package within an already-open native
pgx transaction.

```go
err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
    result, err := transaction.RecordReceipt(ctx, tx, receipt)
    if err != nil {
        return err
    }
    if result.Disposition == transaction.Matched {
        // The application evaluates its order and records its own decision
        // with the same transaction. No external calls occur here.
        return orders.ApplyPayment(ctx, tx, result.IntentID, result.ReceiptID)
    }
    return nil
})
```

The example is an application-owned composition adapter, not a Payments
application service. Its order operation and business rejection rules are
provided by the application. A business rejection must retain the financial
evidence and record the application's outcome; an infrastructure failure
rolls back all required writes. The transaction participant never commits
or rolls back its caller's transaction.

Do not record a receipt autonomously and then expect a second call to re-emit
a new match. Use the transaction entry point for atomic local fulfillment,
or arrange a durable application-owned follow-up.

## Invoice lifecycle

Create or reuse an immutable intent, reserve invoice dispatch, and commit before
making the provider request. Bind only a provider-confirmed invoice result.
The reservation survives a lost response and does not authorize another create.

## Verification

Integration tests start private PostgreSQL servers over UNIX sockets with
synthetic data. They cover replay, concurrent distinct receipts, competing
dispatch reservations, commit failure and rollback, mismatched evidence,
and refunds before or after a receipt.
