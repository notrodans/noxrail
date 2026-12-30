# MTProto module

Read [CONTEXT.md](CONTEXT.md) and [VOCABULARY.md](VOCABULARY.md).

- Use native gotd client, types, lifecycle, update dispatcher and RPC errors.
- Keep authentication explicit. Never log credentials or session bytes.
- Preserve provider errors; do not retry uncertain external effects.
- Test using native RPC fixtures and a local MTProto server.
- Keep Bot API, dialogue stores and application account policies outside this module.
