# Payments core

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

- Keep financial facts separate from order fulfillment and commercial policy.
- Use exact canonical decimal amounts; do not round or infer exchange rates.
- Preserve distinct receipts and contradictory observations.
- Keep PostgreSQL, provider SDKs, and application types outside this module.
- Test missing and conflicting evidence, not just the successful path.
