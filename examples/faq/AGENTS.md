# Agent instructions

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

Prefer direct, idiomatic Go and native Telego handlers. Introduce abstractions only
when concrete use cases require them. Keep ownership and failure decisions explicit.
Do not log tokens or use live bot credentials in tests.

Run `mise run test` and `mise run build` before delivery.
