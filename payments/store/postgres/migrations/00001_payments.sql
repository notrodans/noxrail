-- +goose Up
CREATE SCHEMA payments;

CREATE DOMAIN payments.positive_amount AS text
    CHECK (VALUE ~ '^(0|[1-9][0-9]{0,77})(\.[0-9]{0,37}[1-9])?$' AND VALUE <> '0');

CREATE TABLE payments.intents (
    id text PRIMARY KEY,
    provider text NOT NULL,
    environment text NOT NULL,
    merchant text NOT NULL,
    currency text NOT NULL,
    amount payments.positive_amount NOT NULL,
    payer text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    requested_at timestamptz,
    invoice_id text NOT NULL DEFAULT '',
    checkout_url text NOT NULL DEFAULT '',
    expires_at timestamptz,
    CHECK (
        (checkout_url = '' AND invoice_id = '' AND expires_at IS NULL)
        OR (checkout_url <> '' AND requested_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX intents_provider_invoice
    ON payments.intents (provider, environment, merchant, invoice_id)
    WHERE invoice_id <> '';

CREATE TABLE payments.receipts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider text NOT NULL,
    environment text NOT NULL,
    merchant text NOT NULL,
    payment_id text NOT NULL,
    UNIQUE (provider, environment, merchant, payment_id)
);

CREATE TABLE payments.receipt_observations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    receipt_id bigint NOT NULL REFERENCES payments.receipts(id),
    claimed_intent text NOT NULL,
    invoice_id text NOT NULL,
    payer text NOT NULL,
    currency text NOT NULL,
    amount payments.positive_amount NOT NULL,
    occurred_at timestamptz NOT NULL,
    source text NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (receipt_id, claimed_intent, invoice_id, payer, currency, amount, occurred_at, source),
    UNIQUE (id, receipt_id)
);

CREATE TABLE payments.matches (
    intent_id text PRIMARY KEY REFERENCES payments.intents(id),
    receipt_id bigint NOT NULL UNIQUE REFERENCES payments.receipts(id),
    observation_id bigint NOT NULL,
    matched_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    FOREIGN KEY (observation_id, receipt_id) REFERENCES payments.receipt_observations(id, receipt_id)
);

CREATE TABLE payments.refund_keys (
    provider text NOT NULL,
    environment text NOT NULL,
    merchant text NOT NULL,
    refund_id text NOT NULL,
    payment_id text NOT NULL,
    PRIMARY KEY (provider, environment, merchant, refund_id)
);

CREATE TABLE payments.refund_observations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider text NOT NULL,
    environment text NOT NULL,
    merchant text NOT NULL,
    payment_id text NOT NULL,
    refund_id text NOT NULL,
    currency text NOT NULL,
    amount payments.positive_amount NOT NULL,
    occurred_at timestamptz NOT NULL,
    source text NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (provider, environment, merchant, payment_id, refund_id, currency, amount, occurred_at, source),
    FOREIGN KEY (provider, environment, merchant, refund_id)
        REFERENCES payments.refund_keys(provider, environment, merchant, refund_id)
);

CREATE TABLE payments.refund_matches (
    receipt_id bigint PRIMARY KEY REFERENCES payments.matches(receipt_id),
    refund_observation_id bigint NOT NULL UNIQUE REFERENCES payments.refund_observations(id),
    matched_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
-- Forward-only: do not drop retained financial evidence as a downgrade.
