# Changelog

## Unreleased

## v0.3.1

- Defer provider-owned polling and command menu limits to Telegram.
- Derive the media discriminator from its native Go type.
- Reject unrepresentable polling offsets before dispatch.
- Simplify contract checks without changing acknowledgement or transport guarantees.

## v0.3.0

- Derive ordinary dialogue keys and screen targets from native updates.
- Automatically bind inline actions to the observed dialogue revision.
- Provide payload-free and string callback codecs.
- Add revision-bound dialogue handles for explicit transitions without repeated keys.
- Add explicit native command sets, localized menus and immutable translation catalogs.
- Add access guards, bounded inbound throttling, safe observations and trace context propagation.
- Add stateless list pagination, calendar grids and media screens.
- Add bounded volatile album aggregation with explicit flush.
- Verify Mini App launch identity and freshness.
- Add local runtime readiness and a scripted Bot API test fixture.
- Provide runnable FAQ, dice, media group and inline search examples with optional live reload.
- Drain active polling handlers and stop webhook admission during shutdown.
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
