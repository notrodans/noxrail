# Payments PostgreSQL

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

- Own SQL only for the payments schema; application fulfillment is not owned here.
- Use native pgx.Tx for transaction participants. Never commit or roll back
  a transaction supplied by a caller.
- Lock physical payment identity before the intent when recording evidence.
- Retain conflicting facts; do not treat a timeout, mismatch or replay as a new
  authorization to call a provider.
- Run real PostgreSQL integration tests for transaction, restore and concurrency claims.
