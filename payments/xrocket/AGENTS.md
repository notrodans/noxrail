# Payments xRocket

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

- Use Current Pay API and fixed production or testnet endpoints.
- Preserve authenticated provider facts; reconcile ambiguous writes by client ID.
- Verify exact raw webhook bytes before decoding; hints are not settlements.
- Keep commercial policy, persistence and refund authorization caller-owned.
- Test using local fixtures, never real credentials.
