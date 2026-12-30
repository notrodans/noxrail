# Payments core

Financial types and correlation for independently developed applications.
The module has no provider, PostgreSQL or application dependencies.

## Exact financial terms

```go
amount, err := payments.NewAmount("USDT", "8.490000")
if err != nil {
    return err
}

intent := payments.Intent{
    ID: "payment-attempt-1",
    Account: payments.Account{
        Provider: "xrocket",
        Environment: "testnet",
        Merchant: "verified-app-id",
    },
    Quote: amount,
}
if err := intent.Validate(); err != nil {
    return err
}
```

Import `github.com/notrodans/noxrail/payments/core` as `payments`.
The amount is represented as exact decimal text; the provider adapter owns
asset precision and conversion policy. Do not use floating-point values as inputs.

## Settlement and correlation

Construct a `Receipt` only from authenticated, confirmed transfer evidence.
The provider account and payment ID identify the physical payment, independently
of its invoice or the application's order. A receipt can contain missing
correlation fields; use `MatchReceipt` with the intent and its bound invoice
to distinguish a match, incomplete evidence and a mismatch.

Use `Receipt.Compatible` before reconciling observations of the same payment.
It compares stable financial facts while allowing different sources and times.
Preserve each distinct observation. A `Refund` is separate confirmed evidence
and can be checked against its original charge with `FullRefund`.

Amounts and identities are validated by their types. Observation timestamps
must have microsecond precision so they can be persisted without rounding.

The module does not process transactions, call payment providers, persist
records or grant products. The application owns order association and fulfillment;
the storage adapter owns locking, durable deduplication and atomic recording.
