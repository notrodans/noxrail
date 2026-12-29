# Changelog

## Unreleased

- Add int64 callback payloads and native typed registration that consumes malformed input.
- Add stateless text screens with explicit send/edit targets and verified message IDs.
- Serialize empty pagination keyboards as an empty array.
- Add native bot construction and default polling entry point.
- Format safe transport and Bot API diagnostics without replacing the original error.
- Expose a bounded polling fetch for application-owned loops.

## v0.2.0

- Preserve safe socket, syscall and DNS error causes in HTTP transport diagnostics.
- Add an optional strict HTTP caller with bounded responses and streamed uploads.
- Respect Telegram retry-after in polling; expose a native error delay helper.
- Require Go 1.26.12 to include standard-library security fixes.
- Distribute new releases under Apache-2.0.

## v0.1.0

- Native Telego ingress with synchronous polling and webhook acknowledgement.
- Typed callback codec, dialogue state, in-memory store, and UI helpers.
- Explicit bot runtime and examples.
