# Payments Stars

One-time Telegram Stars invoice payments using native Telego and
[Payments core](../core/README.md). The application owns orders, fulfillment,
provider dispatch authorization and financial persistence.

## Connect and create an invoice

Use the native authenticated `*telego.Bot` from your application. For testnet,
configure Telego with `WithTestServerPath()` and pass `stars.Testnet` instead of
`stars.Production`. `getMe` verifies the bot ID, not the environment setting.

```go
client, err := stars.New(ctx, bot, stars.Production)
if err != nil {
    return err
}
amount, err := payments.NewAmount(stars.Currency, "100")
if err != nil {
    return err
}
intent := payments.Intent{
    ID:      "unique-payment-intent-id",
    Account: client.Account(),
    Quote:   amount,
    Payer:   "123456", // optional authenticated Telegram user constraint
}
```

Import `github.com/notrodans/noxrail/payments/stars` and
`github.com/notrodans/noxrail/payments/core` (as `payments`). Prices are positive
whole Stars. Use a unique intent ID (up to 128 UTF-8 bytes); it is transmitted
verbatim as the invoice payload. Do not reuse IDs from other invoice flows.
Configure the transport not to retry provider writes automatically. Reserve one
invoice dispatch in a committed
transaction before calling the provider, for example with the
[PostgreSQL adapter](../store/postgres/README.md).

```go
invoice, err := client.CreateInvoice(ctx, intent, "Digital guide", "PDF guide")
if err != nil {
    return err
}
// Persist the confirmed invoice; present invoice.CheckoutURL to the buyer.
```

The provider validates invoice presentation fields. Its returned link is kept
as opaque text. A link is not proof of payment, does not guarantee expiry, and
may be used for multiple checkout attempts. Do not retry an uncertain create
automatically.

## Pre-checkout and payment evidence

In authenticated ingress for the same bot, load the intent using the query's
`InvoicePayload`. Compare provider terms before deciding whether the application
can still fulfill the order. Reply within Telegram's ten-second deadline.

```go
matches, err := client.CheckPreCheckout(intent, query)
if err != nil {
    return err
}
approved := matches && eligible // application-owned decision
answer := &telego.AnswerPreCheckoutQueryParams{
    PreCheckoutQueryID: query.ID,
    Ok:                 approved,
}
if !approved {
    answer.ErrorMessage = "This invoice cannot be paid."
}
return bot.AnswerPreCheckoutQuery(ctx, answer)
```

An approved checkout is not a payment. For an authenticated `SuccessfulPayment`
message, call `client.Receipt(message)`. Record the financial observation and
any eligible local fulfillment together before acknowledging ingress; replayed
or extra payments do not authorize a second grant. No payer is inferred from a
chat ID. Missing sender or correlation is not fabricated.

## Refunds and reconciliation

Use the original authenticated receipt with a known payer. Commit a durable
refund authorization before calling the native provider, then reconcile the
confirmed result. The refund request has no amount parameter: Stars refunds
return the original charge in full.

```go
params, err := client.RefundParams(receipt)
if err != nil {
    return err
}
return bot.RefundStarPayment(ctx, params)
```

A successful RPC or a lost response must not be used to manufacture a refund
observation or blindly retry. Telego's native refund method returns only an error,
not the raw boolean result. Use `client.Refund(message)` for an authenticated
`RefundedPayment`, or reconcile the original charge against provider history.

```go
page, err := client.History(ctx, offset, 100)
if err != nil {
    return err
}
for _, transaction := range page {
    observation, err := client.Observe(transaction)
    if err != nil {
        return err
    }
    // Persist the native transaction and mapped financial facts before advancing.
    if observation.Receipt != nil {
        // Record this receipt through the application's financial transaction.
    }
    if observation.Refund != nil {
        // Record this refund through the application's financial transaction.
    }
}
```

An incoming user invoice identifies a receipt; an outgoing user invoice identifies
a refund of its original charge. Missing directions, unrelated balance movements,
recurring purchases, fractional amounts and affiliate commissions cannot establish
unambiguous gross one-time invoice evidence. Unmapped records are returned as
native history for independent review. Unsupported or malformed service updates
must be routed or retained by the application, not treated as fulfilled orders.
History offsets can shift as new transactions arrive; the application owns
reconciliation overlap and durable progress. Neither success nor reconciliation
makes a charge irreversible; chargebacks may debit the bot's balance.

See the [Telegram Bot API](https://core.telegram.org/bots/api#payments) and
[Stars payment guide](https://core.telegram.org/bots/payments-stars).
Run the credential-free native HTTP integration test with
`GOWORK=off go test -run TestNativeHTTPFlow ./...` from this module.
