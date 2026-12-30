# Payments xRocket context

The adapter authenticates one provider application and environment through
`GET /api/v1/app-info`. It creates fixed-price, single-payment, same-asset
invoices and recovers them using the original client invoice ID. The returned
native invoice includes a validated core invoice fact. Persist that fact;
read payments with its bound account and provider invoice ID.

One payment page preserves native aggregate and transaction evidence. Only a
paid terminal aggregate and one confirmed physical transaction with matching
gross amount and currency become a receipt. A blockchain transfer additionally
requires matching confirmed chain evidence. Optional duplicate transaction
amounts may be absent but must agree when present. Internal and blockchain IDs use
separate namespaces; the aggregate ID never determines physical identity.
An observed gross payment may differ from the original quote. Do not infer
payer identity from an invoice customer or a username. Retain the authenticated
payer ID as supplied.

A signed webhook is a delivery hint; authenticate exact body bytes with the
application's separate secret and timestamp. Persist the delivery ID, digest
and reconciliation work before acknowledgement; replay by REST independently.
The caller owns dispatch reservations, durable storage, business eligibility,
review and fulfillment. An error never proves a write did not happen.

The Current API has no invoice refund operation. Payouts and withdrawals are
separate provider effects and are outside this module's initial contract.
