# Payments Stars context

The adapter maps one-time Stars invoices and confirmed transfers to Payments core.
It verifies the merchant with the native bot's `getMe` response. The application
configures the Telegram production or test environment and authenticates ingress.
Only updates and history from that bot account may be converted. Forwarded or
business-connection service messages are not evidence of its own payments.

An intent ID is the original invoice payload, at most 128 UTF-8 bytes. The quote
is canonical, positive whole XTR. Optional payer constraints use the canonical
decimal Telegram user ID, not a chat ID. Invoice links have no external invoice
ID or provider-confirmed expiry. Checkout validation compares frozen terms;
application eligibility and the pre-checkout response remain caller-owned.

A successful-payment update identifies a physical transfer by the Telegram
charge ID, not a payload, provider charge ID or message ID. A refund identifies
the original charge and has a separately scoped refund ID with the same value.
History only maps an unambiguous user invoice transaction with an exclusive
source or receiver, a positive whole amount and no reported affiliate commission
or recurring subscription. Unmapped native observations remain available to
caller-owned reconciliation. Missing amounts or unknown partners must not create
a financial match.

The application owns durable dispatch authorization, transaction composition,
commercial fulfillment, review of unmatched evidence and refund recovery. A
request error does not prove that the external operation did not happen. The
adapter never retries calls or issues settlement facts from a refund RPC result.
Recurring subscriptions, other Stars balance movements and chargeback policy are
outside the one-time invoice contract.
