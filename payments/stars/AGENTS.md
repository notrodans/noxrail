# Payments Stars

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

- Use native Telego types and the authenticated bot account for financial facts.
- Treat invoice payloads as correlation, not authority to fulfill orders.
- Never infer gross invoice amounts or refund identity from ambiguous history.
- Keep commercial policy, database writes and external-effect recovery in callers.
- Test provider behavior with local fixtures, never real credentials.
