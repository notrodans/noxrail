# Vocabulary

- **Application**: independently composed executable owning business behavior.
- **Module**: independently versioned Go dependency.
- **Ingress**: receipt and acknowledgement of an update.
- **Handler**: native Telego operation triggered by an incoming update.
- **Dialogue**: user interaction/presentation state, distinct from business state.
- **Store**: adapter that persists a dialogue record and enforces atomic revision checks.
- **MTProto client**: native gotd client with one explicit lifetime.
- **Authorization session**: Telegram credentials persisted by the MTProto client.
- **Payment intent**: frozen financial terms independent of commercial orders.
- **Receipt**: confirmed provider payment observation.
