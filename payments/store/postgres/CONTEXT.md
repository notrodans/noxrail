# Payments PostgreSQL context

The adapter persists immutable intents, single invoice dispatch authorizations,
bound provider invoices, distinct receipt and refund observations, and financial
matches. One intent matches at most one physical payment; additional payments
remain separately recorded. Physical payment identity is scoped to a verified
provider, environment and merchant. A refund ID is bound to one original charge
within its account.

The application applies the SQL migration in its own ordered journal and owns the
connection pool. An autonomous store opens a transaction and returns only after
commit. A composition adapter instead calls the narrow transaction package with
one already-open pgx.Tx. Participants never commit, roll back, call providers,
or send signals. Application decisions belong to application Go code.

Record receipt and refund observations even when they are incomplete or
contradictory. Known refunded evidence prevents a new match. A confirmed full
refund may match a previously matched charge once; partial and conflicting
observations remain visible for review.

The caller handles order association, fulfillment and reversal. For local atomic
fulfillment, use the transaction participant and application-owner writes in
the same transaction. For external fulfillment, commit the application's durable
work before executing the external effect. Do not infer that an error proves an
external transfer was absent.
