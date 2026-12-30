# Payments xRocket

Fixed-price invoices and reconciliation using the Current xRocket Pay HTTP API
and [Payments core](../core/README.md).

```go
client, err := xrocket.New(ctx, xrocket.Testnet, token)
if err != nil {
    return err
}
defer client.CloseIdleConnections()
amount, err := payments.NewAmount("USDT", "10")
if err != nil {
    return err
}
intent := payments.Intent{ID: "unique-intent", Account: client.Account(), Quote: amount}
```

Import `github.com/notrodans/noxrail/payments/xrocket` and
`github.com/notrodans/noxrail/payments/core` as `payments`. Choose `xrocket.Live`
for production. Use separate tokens for each environment and store the verified
merchant account with the intent. For offline fixtures or an application-owned
trusted transport, use `NewWithTransport(ctx, environment, token, transport)`.
The endpoint remains fixed; transport code must preserve credential isolation
and must not retry writes.

Persist the immutable intent and one dispatch reservation before creation:

```go
invoice, err := client.CreateInvoice(ctx, intent, time.Hour)
if err != nil {
    return err
}
// Persist invoice.Fact. Present its CheckoutURL to the buyer.
```

Payment and payout currencies are the quote currency. IDs must fit the
provider's 100-character lookup limit and the core byte limit. The link is
provider-owned opaque text. A lost response or a duplicate reply is not
permission to repeat creation; call `client.Recover(ctx, intent)` by original ID
until the owning recovery policy resolves it. A 404 is not proof of no write.
`HTTPError` exposes status, problem type and Retry-After; network and decode
causes are preserved through `errors.Is` and `errors.As`.

## Reconcile

Use the persisted bound financial fact, independent of webhook delivery:

```go
page, err := client.Payments(ctx, invoice.Fact, cursor, 100)
if err != nil {
    return err
}
for i := range page.Items {
    // Retain the native row before mapping, even if mapping fails.
    receipt, err := page.Receipt(i)
    if err != nil {
        // Record review of the original evidence; do not grant.
        return err
    }
    // Commit mapped facts before advancing page.Next.
    if receipt != nil {
        // Record the receipt and eligible local fulfillment atomically.
    }
}
```

A nil receipt means that the native row cannot establish one unambiguous
physical payment. Preserve it for review. Net proceeds are not gross payment;
never add aggregate and constituent transfer amounts. The application owns
reconciliation overlap and records each distinct confirmed physical payment
using its stable transaction key. An invoice's paid status alone is not proof.
If the product requires a known payer, an absent payer cannot satisfy it.

## Webhooks

Configure a separate webhook secret. Read a bounded raw request body and verify
before decoding or acknowledging:

```go
verifier, err := xrocket.NewWebhookVerifier(webhookSecret)
if err != nil {
    return err
}
hint, err := verifier.Verify(body, version, timestamp, signature, time.Now())
if err != nil {
    return err
}
// If hint is non-nil, durably accept it and schedule REST reconciliation.
```

Pass `Signature-Version`, `Signature-Timestamp` and `Signature` headers as
received. Scope deliveries to the app/environment; deduplicate by delivery ID
and compare the body digest. The provider may retry in a different order with
a fresh signature. Unknown events are ignored, never used to fulfill orders.

See the [Pay API](https://docs.xrocket.exchange/api/pay/reference/pay-rest-api),
[invoice events](https://docs.xrocket.exchange/api/pay/webhooks/invoice) and
[signature reference](https://docs.xrocket.exchange/api/pay/webhooks/signature).
No invoice refund endpoint is available; deletion does not refund a payment.
