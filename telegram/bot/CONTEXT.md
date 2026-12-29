# Telegram bot module

## Ingress

Both transports dispatch through the synchronous native Telego HandlerGroup.HandleUpdate
entry point (pinned Telego version; upstream marks this method experimental).
Webhook authenticates the secret header and enforces a configurable body limit.
Successful dispatch yields HTTP 200; failure yields 500. Invalid requests receive 4xx.
The polling loop advances its local offset only after successful dispatch and retries
a failure with bounded local backoff, without skipping later updates. A positive
Telegram API 429 delay takes precedence when it exceeds local backoff, even
above MaxBackoff. Cancellation interrupts the wait. Each getUpdates
request has a deadline exceeding the long-poll timeout by 10 seconds. Prefer Telego
WithHTTPClient (standard net/http) for prompt in-flight cancellation; the default
fasthttp caller honors deadlines, not cancellation of an outstanding call.
Applications that own maintenance between polling pages can use `polling.Fetch`
for one bounded request and `polling.DispatchBatch` for ordered dispatch with the
same successful-prefix offset contract. Fetch uses native parameters, supports
short polling and leaves retries, dispatch and offset advancement to the application.
The application may check ownership between fetching and dispatching.
A persistent failure can block polling until resolved. Telegram retains updates for
a limited time; this contract is not an unlimited delivery guarantee.

Ingress may dispatch an update again; it does not retry individual outgoing calls.
`ratelimit.RetryAfter(err)` extracts a positive, representable delay from a
native Telego 429 error, including wrapped errors. Applications own retry
decisions for outgoing effects and durable retry scheduling.
A handler should acknowledge a
deliberately handled business rejection by returning nil. Unexpected error details
are exposed to an application OnError observer; default logging includes update ID
and error type only. Replayed updates require application-level idempotency; external
side effects cannot be made exactly-once by HTTP acknowledgement.

## Outgoing transport

Use the optional `transport.New(transport.Options{Client: httpClient})` with
`telego.WithAPICaller(caller)` for strict HTTP Bot API calls. The caller copies
the HTTP client configuration, disables redirects, supports native JSON and
streamed multipart data, and bounds response size (eight MiB by default).
The caller accepts a successful HTTP response only with `ok:true` and a non-null
result. A 4xx response with `ok:false` and matching API error code preserves
native Telego error information, including rate-limit and migration parameters.
Other HTTP statuses, inconsistent envelopes and incomplete responses return
ordinary errors. Transport errors omit credential-bearing URL wrappers and
retain safe native socket, syscall and DNS causes for errors.Is and errors.As.
Diagnostics report the network reason without addresses or untrusted strings.
Unrecognized or credential-bearing causes expose only their type. Native API
descriptions redact the bot token. `transport.Diagnostic(err)` formats safe log
text from strict transport errors, native API codes, rate-limit delays and known
Go error facts. It does not modify the error or determine whether an operation
was applied. Keep the original error for `errors.Is` and `errors.As`; native API
codes from a non-strict caller are reported evidence, not verified HTTP results.
Unrecognized error messages and API descriptions are not included in the log text.
Use a request context or HTTP client timeout
appropriate to each operation. Keep Telego debug logs disabled in production.

The caller does not retry outgoing operations or validate method-specific
receipts. Custom HTTP transports must not add retries; applications own
idempotency, external effect reconciliation and retry policy.

## Callbacks and UI

A codec explicitly encodes/decodes typed Go data in a prefix namespace. The complete
wire payload must fit 64 bytes of valid UTF-8; decoding validates the exact prefix
and byte limit.
`Codec.Register` binds a typed handler to a native group and consumes malformed
payloads in its namespace without invoking the handler. It propagates handler
errors and performs no outgoing calls. Use `Codec.Handler` for explicit rejection
feedback; a nil invalid handler preserves decode errors. Callback UI feedback is
separate from ingress acknowledgement. Register specific routes before general handlers.
Callback payloads are untrusted; recheck authorization and state revisions.
UI components return native markup and do not own or mutate application state.
`ui.Screen.Show` sends or edits an ordinary text message using an explicit target.
A zero message ID sends; a positive ID edits. Editing replaces the inline keyboard,
including clearing it when empty. Only a positive send receipt or the exact edit
message ID succeeds. Provider errors propagate without fallback or retry. The
application owns message identity, authorization and any unchanged-result policy.
Use native Telego methods for other message types or delivery options.

## Dialogue

A dialogue key includes bot, chat, user, optional topic and flow. An Engine manages a
typed Session[Step, Data]; a Flow invokes the registered handler for an active step.
The session includes a unique generation, monotonically increasing version and
inactivity expiry. Start succeeds only if no live session exists. Transition and
Finish compare the complete revision atomically. False means no change was made.
The application chooses what to do on conflict; the engine does not blindly retry.

State expires logically even if an adapter retains stale records until housekeeping.
The in-memory and bbolt adapters offer PurgeExpired; Redis also uses key TTL.
The revision protects state writes only. Application operations requiring atomic
business-state changes must use a store implementation that shares that transaction,
and must not send an external effect before an uncommitted transition.

## Runtime

`bot.New` returns a native Telego bot with a standard context-aware HTTP client,
a 45-second request timeout, no redirects and SDK logging disabled. Supplied
native options can override these defaults; use a longer timeout for longer
polling or transfers. The native caller is not the optional strict caller. Returned
errors may contain sensitive details; sanitize them before logging.
`bot.RunPolling` selects the default polling runtime. For custom ingress options
or webhook mode use `runtime.Run`. Application code owns the router and context.

The runtime starts one ingress explicitly; webhook configuration at Telegram belongs
to the application operator. Use distinct bot deployments for independent applications.
