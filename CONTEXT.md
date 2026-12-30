# Repository context

Noxrail is a collection of reusable libraries; an application composes them explicitly
and owns its data, deployment, authorization, idempotency and business decisions.

The bot module owns HTTP Bot API ingress and presentation-state contracts. Its store
interface has separate memory, bbolt, Redis, PostgreSQL and SQLite implementations.
The bot module does not import concrete storage adapter modules. Applications can use other storage
implementations through the public dialogue.Store contract.

The bot also provides optional presentation, localization, command, middleware,
Mini App identity and test helpers. Product authorization, persistence and deployment
remain application-owned. Contracts and invariants live beside each module.
This root describes only common
composition and dependency boundaries.

The MTProto module owns native gotd client construction, sequential sign-in and
private session storage. It is independent of HTTP Bot API and dialogue storage.
Applications own account identity, session leases and external-effect policy.

Payments core owns exact financial facts and correlation. Provider, storage and
commercial fulfillment code compose it; it has no dependency on them.
The independent PostgreSQL adapter owns financial persistence and participates
in explicit application-owned transactions. The independent Stars adapter uses native
Telego and maps authenticated one-time invoice evidence without importing storage.
The xRocket adapter authenticates Current Pay invoices and reconciles confirmed
physical payments; webhook hints trigger caller-owned REST recovery.

The CLI module generates application-owned source and development configuration.
Applications do not import the CLI.
