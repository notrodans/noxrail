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
token, context and native message handler. See the [echo example](telegram/bot/examples/echo/main.go)
for a complete runnable process. Use `runtime.Run` for custom polling or webhook options.

## Develop

Run the repository quality gates from its root:

```sh
mise run check
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for tooling, isolated fixtures, compatibility
checks and the release process.

## Run an example

Set TELEGRAM_TOKEN using a secret source rather than committing it to the repository.
The examples make real Telegram requests when run with a real token.

```sh
go run ./telegram/bot/examples/echo -mode polling
go run ./telegram/bot/examples/dialogue -mode polling
go run ./telegram/bot/examples/faq
go run ./telegram/bot/examples/dice
go run ./telegram/bot/examples/media-group
go run ./telegram/bot/examples/inline-search
```

Examples cover scenarios inspired by
[telega-gleam](https://github.com/bondiano/telega-gleam/tree/master/examples).
Each uses native Go handlers and the Telegram Bot API:

- [Echo](telegram/bot/examples/echo): polling and webhook ingress.
- [Dialogue](telegram/bot/examples/dialogue): typed session and stale buttons.
- [FAQ](telegram/bot/examples/faq): localization, menus, pagination and middleware.
- [Dice](telegram/bot/examples/dice): commands, start payloads and optional menu sync.
- [Media group](telegram/bot/examples/media-group): one photo or an album from HTTPS URLs.
- [Inline search](telegram/bot/examples/inline-search): paginated phrasebook results.

Use `-sync-commands` with FAQ or Dice to publish command menus explicitly.
Enable inline mode in BotFather before running Inline search. Tests use scripted
HTTP Bot API fixtures instead of real Telegram credentials.

Use the pinned [Air](https://github.com/air-verse/air) profile with a dedicated
development bot. Run one dev watcher at a time:

```sh
mise run dev      # Echo
mise run dev faq  # Select another example
```

Air watches bot source and Go module/workspace files. It restarts only the selected
example and allows the default shutdown budget before forced termination.
Use `mise run dev --help` for available examples.

The examples use the native Telego HTTP caller with a standard context-aware HTTP client.
Start only one ingress per bot. For webhook mode, configure a publicly accessible HTTPS
endpoint and matching setWebhook secret. Run the application behind the HTTPS reverse proxy:

```sh
go run ./telegram/bot/examples/echo -mode webhook -listen 127.0.0.1:8080 -path /telegram
```

Set TELEGRAM_WEBHOOK_SECRET first. The runtime binds the HTTP listener; the application
operator registers the external HTTPS webhook and secret in Bot API. Polling requires that
the bot has no outgoing webhook configured.

## Modules

- [telegram/bot](telegram/bot/CONTEXT.md): native routing, polling/webhook,
  commands, localization, typed callbacks, dialogue engine, middleware, diagnostics,
  UI, albums, Mini App authentication and test fixtures.
- [telegram/store/bbolt](telegram/store/bbolt/CONTEXT.md): persistent local dialogue state.
- [telegram/store/redis](telegram/store/redis/CONTEXT.md): optional Redis dialogue state.
- [telegram/store/postgres](telegram/store/postgres/CONTEXT.md): optional SQL dialogue state.
- [telegram/store/sqlite](telegram/store/sqlite/CONTEXT.md): optional local SQL dialogue state.

The repository's `go.work` resolves the local modules together. Each module has
its own `go.mod` and independently versioned Git tags. Test a module outside the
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
  - [ ] Receive real Telegram updates
  - [ ] Verify polling offset advancement
  - [ ] Replay failed updates
  - [ ] Recover after network timeout
  - [ ] Cancel in-flight long poll
- [ ] Webhook
  - [ ] Register HTTPS webhook
  - [ ] Reject invalid webhook secrets
  - [ ] Return 200 after dispatch
  - [ ] Return 500 on failure
  - [ ] Replay unacknowledged updates
  - [ ] Stop webhook listener gracefully
- [ ] User interactions
  - [ ] Dispatch native Telego handlers
  - [ ] Encode and decode callbacks
  - [ ] Reject malformed callback payloads
  - [ ] Navigate next/previous pages
  - [ ] Select and deselect items
  - [ ] Confirm and cancel actions
- [ ] Dialogue lifecycle
  - [ ] Complete multi-step dialogue
  - [ ] Expire inactive sessions
  - [ ] Reject conflicting revisions
  - [ ] Reject stale callbacks
  - [ ] Recover bbolt after restart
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

- [ ] Scaffold from reference application
- [ ] Select template by name
- [ ] Validate project names
- [ ] Set Go module path
- [ ] Pin Go module versions
- [ ] Generate runtime wiring
- [ ] Generate `main.go`
- [ ] Generate `.env.example`
- [ ] Generate `CONTEXT.md`
- [ ] Generate `VOCABULARY.md`
- [ ] Generate `AGENTS.md`
- [ ] Generate `Dockerfile`
- [ ] Reject existing target files
- [ ] Build generated bot
- [ ] Run generated bot tests
- [ ] Publish CLI release

### Later

#### MTProto

- [ ] Create `telegram/mtproto` module
- [ ] Initialize native [gotd/td](https://github.com/gotd/td) client
- [ ] Configure application credentials
- [ ] Encode session data
- [ ] Load persisted sessions
- [ ] Save updated sessions
- [ ] Complete authorized login
- [ ] Handle revoked authorization
- [ ] Stop client on cancellation
- [ ] Reconnect after transport failure
- [ ] Respect flood wait limits
- [ ] Mock transport failures
- [ ] Run single-client example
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
