# Noxrail

Go libraries for building Telegram-first applications. Noxrail uses Telego for HTTP Bot API
and provides synchronous update ingress, typed interaction helpers and optional dialogue stores.

## Install

Use the Go version in [telegram/bot/go.mod](telegram/bot/go.mod) or newer:

```sh
go get github.com/notrodans/noxrail/telegram/bot@latest
```

Optional persistence adapters are independent modules:

```sh
go get github.com/notrodans/noxrail/telegram/store/bbolt@latest
go get github.com/notrodans/noxrail/telegram/store/redis@latest
go get github.com/notrodans/noxrail/telegram/store/postgres@latest
go get github.com/notrodans/noxrail/telegram/store/sqlite@latest
```

## Quick start

Use the native Telego router with Noxrail's default HTTP client and polling runtime:

```go
client, err := bot.New(token)
if err != nil {
    return err
}
root := &telegohandler.HandlerGroup{}
root.Use(middleware.Recover)
root.HandleMessage(handleMessage, telegohandler.AnyMessageWithText())
return bot.RunPolling(ctx, client, root)
```

Import `bot` from `github.com/notrodans/noxrail/telegram/bot`, `middleware` from its
`middleware` package, and `telegohandler` from Telego. The application supplies the
token, context and native message handler.
See the [echo example](examples/echo/main.go)
for a complete runnable process. Use `runtime.Run` for custom polling or webhook options.

## MTProto

The independent [MTProto module](telegram/mtproto/README.md) composes native gotd clients,
sequential login and private session storage.

```sh
go get github.com/notrodans/noxrail/telegram/mtproto@latest
```

## Develop

Run the repository quality gates from its root:

```sh
mise run check
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for tooling, isolated fixtures, compatibility
checks and the release process.

## Create a bot

Install the CLI:

```sh
go install github.com/notrodans/noxrail/cli/cmd/noxrail@latest
```

Create a standalone module:

```sh
noxrail new bot --module example.com/mybot mybot
cd mybot
cp .env.example .env
mise run test
mise run dev
```

Set a development token in `.env` before running the bot. To create a bot inside
an existing Go module, use context mode instead:

```sh
mkdir -p internal/contexts
noxrail new bot --context internal/contexts/supportbot
```

Context mode generates a runnable command and an ordinary Go bot package without
creating a nested module or editing parent manifests. Add the library dependency
in the parent module if needed. See the generated README for next steps.

## Run an example

Each example is a standalone project with its own Go module, executable, tests,
Air configuration and mise tasks. Choose an example and run it from its directory:

```sh
cd examples/echo
cp .env.example .env
mise run test
mise run dev
```

Use a dedicated development token. Each example supports polling and webhook:

- [Echo](examples/echo): polling and webhook ingress.
- [Dialogue](examples/dialogue): typed session and stale buttons.
- [FAQ](examples/faq): localization, menus, pagination and middleware.
- [Dice](examples/dice): commands, start payloads and optional menu sync.
- [Media group](examples/media-group): HTTPS photos and albums.
- [Inline search](examples/inline-search): paginated phrasebook results.

Examples were inspired by
[telega-gleam](https://github.com/bondiano/telega-gleam/tree/master/examples).
Tests use scripted HTTP Bot API fixtures. For webhook mode, use an exported token
and webhook secret, and register the external HTTPS endpoint separately:

```sh
GOWORK=off go run . -mode webhook -listen 127.0.0.1:8080 -path /telegram
```

## Modules

- [cli](cli/CONTEXT.md): standalone and context-mode bot generation.
- [telegram/bot](telegram/bot/CONTEXT.md): native routing, polling/webhook,
  commands, localization, typed callbacks, dialogue engine, middleware, diagnostics,
  UI, albums, Mini App authentication and test fixtures.
- [payments/core](payments/core/CONTEXT.md): independent financial facts and correlation.
- [payments/stars](payments/stars/CONTEXT.md): native Stars invoices and evidence.
- [payments/xrocket](payments/xrocket/CONTEXT.md): Current Pay invoice and receipt evidence.
- [payments/store/postgres](payments/store/postgres/CONTEXT.md): durable financial persistence.
- [telegram/mtproto](telegram/mtproto/CONTEXT.md): native MTProto client and session storage.
- [telegram/store/bbolt](telegram/store/bbolt/CONTEXT.md): persistent local dialogue state.
- [telegram/store/redis](telegram/store/redis/CONTEXT.md): optional Redis dialogue state.
- [telegram/store/postgres](telegram/store/postgres/CONTEXT.md): optional SQL dialogue state.
- [telegram/store/sqlite](telegram/store/sqlite/CONTEXT.md): optional local SQL dialogue state.

The repository's `go.work` resolves local libraries and example applications together
for testing. Libraries and CLI have independently versioned Git tags; examples are
standalone consumers, not published modules. Test a module outside the
workspace with `GOWORK=off go test -mod=readonly ./...` from its directory.
Release tags follow `<module-directory>/<version>`. See [releases](https://github.com/notrodans/noxrail/releases).

The dialogue example uses in-memory presentation state and does not create a durable
commercial record. Choose a persistent store for state that must survive restart.

## Roadmap

### Completed

#### Bot API core

- [x] Native Telego routing
- [x] Synchronous update dispatch
- [x] Polling offset acknowledgement
- [x] Telegram rate limit delay
- [x] Strict Bot API caller
- [x] Native network error causes
- [x] Authenticated webhook ingress
- [x] Typed callback codec
- [x] Generic dialogue engine
- [x] Atomic session revisions
- [x] Dialogue session expiry
- [x] In-memory dialogue store
- [x] bbolt dialogue store
- [x] Redis dialogue store
- [x] Panic recovery middleware
- [x] Explicit bot runtime
- [x] Pagination keyboard
- [x] Selection keyboard
- [x] Confirmation keyboard
- [x] Echo bot example
- [x] Dialogue bot example

#### Telegram toolbox

- [x] Native bot bootstrap
- [x] Typed callback registration
- [x] Stateless text screens
- [x] Stateless media screens
- [x] Bounded polling fetch
- [x] Safe error diagnostics
- [x] Graceful runtime shutdown
- [x] Local readiness indicator
- [x] Explicit command definitions
- [x] Scoped command synchronization
- [x] Translated command menus
- [x] Locale fallback catalogs
- [x] Access guard middleware
- [x] Bounded inbound throttling
- [x] Update telemetry middleware
- [x] Optional trace propagation
- [x] Dynamic list pagination
- [x] Native multiselect rendering
- [x] Stateless calendar grid
- [x] Bounded album buffering
- [x] Mini App authentication
- [x] Verify launch freshness
- [x] Scripted Bot API fixture
- [x] Record native requests
- [x] Inject transport failures
- [x] PostgreSQL dialogue store
- [x] SQLite dialogue store
- [x] SQL transaction integration
- [x] Local live reload
- [x] Localized FAQ example

#### Repository quality

- [x] Shared store contract tests
- [x] Standalone module builds
- [x] Race and fuzz tests
- [x] API compatibility tests
- [x] Dependency architecture checks
- [x] CI quality gates
- [x] Codecov OIDC uploads
- [x] Required patch coverage
- [x] Immutable release tags
- [x] Protected main branch
- [x] Pinned development tools
- [x] Configured local hooks
- [x] Context and agent documentation
- [x] Apache-2.0 license
- [x] Public Go Modules
- [x] Published module releases

### Next

#### Live Bot API tests

- [ ] Polling
  - [x] Receive real Telegram updates
  - [x] Verify polling offset advancement
  - [x] Replay failed updates
  - [ ] Recover after network timeout
  - [x] Cancel in-flight long poll
- [x] Webhook
  - [x] Register HTTPS webhook
  - [x] Reject invalid webhook secrets
  - [x] Return 200 after dispatch
  - [x] Return 500 on failure
  - [x] Replay unacknowledged updates
  - [x] Stop webhook listener gracefully
- [ ] User interactions
  - [x] Dispatch native Telego handlers
  - [x] Encode and decode callbacks
  - [x] Reject malformed callback payloads
  - [ ] Navigate next/previous pages
  - [ ] Select and deselect items
  - [x] Confirm actions
  - [ ] Cancel actions
- [ ] Dialogue lifecycle
  - [x] Complete multi-step dialogue
  - [ ] Expire inactive sessions
  - [ ] Reject conflicting revisions
  - [x] Reject stale callbacks
  - [x] Recover bbolt after restart
  - [ ] Reload persisted Redis sessions

#### Reference applications

- [ ] Support bot (local pilot)
  - [x] Create support forum topics
  - [x] Forward customer messages
  - [x] Relay operator replies
  - [x] Preserve media albums
  - [x] Persist topic mappings
  - [x] Deduplicate incoming updates
  - [x] Resume after restart
  - [ ] Deploy isolated support bot
  - [ ] Validate real support updates
- [ ] NFT Shop
  - [ ] List available NFTs
  - [ ] Browse NFT collections
  - [ ] Show NFT metadata
  - [ ] Render media previews
  - [ ] Paginate NFT results
  - [ ] Reject unavailable items
  - [ ] Encode product callbacks
  - [ ] Connect customer wallet
  - [ ] Verify wallet ownership
  - [ ] Confirm selected purchase
  - [ ] Persist order state
  - [ ] Create payment request
  - [ ] Verify payment provider events
  - [ ] Reject duplicate payment events
  - [ ] Verify NFT delivery
  - [ ] Display order history
  - [ ] Run sandbox checkout
  - [ ] Deploy isolated NFT Shop

#### CLI: `new`

- [x] Scaffold from bot template
- [x] Select bot template
- [x] Validate project names
- [x] Set Go module path
- [x] Generate within existing module
- [x] Local Air configuration
- [x] Local mise tasks
- [x] Pin Go module versions
- [x] Generate runtime wiring
- [x] Generate `main.go`
- [x] Generate `.env.example`
- [x] Generate `CONTEXT.md`
- [x] Generate `VOCABULARY.md`
- [x] Generate `AGENTS.md`
- [x] Generate `Dockerfile`
- [x] Reject existing target files
- [x] Build generated bot
- [x] Run generated bot tests
- [x] Standalone example projects
- [x] Prepare CLI release

#### MTProto

- [x] Create `telegram/mtproto` module
- [x] Initialize native [gotd/td](https://github.com/gotd/td) client
- [x] Configure application credentials
- [x] Encode session data
- [x] Load persisted sessions
- [x] Save updated sessions
- [x] Complete authorized login
- [x] Handle revoked authorization
- [x] Stop client on cancellation
- [x] Reconnect after transport failure
- [x] Inspect flood wait intervals
- [x] Mock transport failures
- [ ] Run single-client example
- [ ] Verify live user authorization
- [ ] Optional account management
  - [ ] Persist account authorization
  - [ ] Replace stored sessions
  - [ ] Revoke account access
- [ ] Optional account runtime
  - [ ] Acquire exclusive session ownership
  - [ ] Release session ownership
  - [ ] Coordinate concurrent client operations
  - [ ] Reauthenticate expired sessions
  - [ ] Emit connection state changes

#### Payments

- [x] Exact decimal amounts
- [x] Immutable payment intent
- [x] Provider account identity
- [x] Provider invoice facts
- [x] Confirmed receipt facts
- [x] Match receipt evidence
- [x] Full refund evidence
- [x] PostgreSQL financial store
- [x] Atomic receipt retention
- [x] Guard duplicate allocation
- [x] Persist invoice dispatch
- [x] Record refund observations
- [x] Native Stars integration
- [x] Invoice link creation
- [x] Pre-checkout validation
- [x] Payment update conversion
- [x] Refund update conversion
- [x] Read Stars history
- [x] Map history evidence
- [x] Full refund parameters
- [x] Verify xRocket webhooks
- [x] Reconcile xRocket receipts

### Later

#### CLI: `add`, `upgrade`

- [ ] Read versioned template manifests
- [ ] Load external template sources
- [ ] Validate template version pins
- [ ] `noxrail add` command
  - [ ] Select module by name
  - [ ] Preview `go.mod` changes
  - [ ] Preview configuration diff
  - [ ] List required migration files
  - [ ] Patch explicit application wiring
- [ ] `noxrail upgrade` command
  - [ ] Upgrade selected module version
  - [ ] Check exported API compatibility
  - [ ] Preview pending migrations
  - [ ] Preview dependency changes
- [ ] Controlled file updates
  - [ ] Show file diff
  - [ ] Preserve manually edited files
  - [ ] Reject conflicting file patches
  - [ ] Record generated file ownership
  - [ ] Repeat commands without duplicates
  - [ ] Test isolated module upgrades

#### Mini App components

- [ ] Verify Telegram initData signature
- [ ] Reject expired initData
- [ ] Render paginated product list
- [ ] Render product details
- [ ] Render order history
- [ ] Package reusable UI components
- [ ] Generate GraphQL client types
- [ ] Expose HTTP integration endpoints
- [ ] Build portable container image
- [ ] Document runtime environment variables

## License

[Apache License 2.0](LICENSE).
