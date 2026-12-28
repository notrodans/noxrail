# Noxrail

Go libraries for building Telegram-first applications. Noxrail uses Telego for HTTP Bot API
and provides synchronous update ingress, typed interaction helpers and optional dialogue stores.

## Install

Use Go 1.26.12 or newer:

```sh
go get github.com/notrodans/noxrail/telegram/bot@v0.1.0
```

Optional persistence adapters are independent modules:

```sh
go get github.com/notrodans/noxrail/telegram/store/bbolt@v0.1.0
go get github.com/notrodans/noxrail/telegram/store/redis@v0.1.0
```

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
```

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
  typed callbacks, dialogue engine, middleware, UI and examples.
- [telegram/store/bbolt](telegram/store/bbolt/CONTEXT.md): persistent local dialogue state.
- [telegram/store/redis](telegram/store/redis/CONTEXT.md): optional Redis dialogue state.

The repository's `go.work` resolves the local modules together. Each module has
its own `go.mod` and independently versioned Git tags. Test a module outside the
workspace with `GOWORK=off go test -mod=readonly ./...` from its directory.
Release tags follow the module directory, for example `telegram/bot/v0.1.0`.

The dialogue example uses in-memory presentation state and does not create a durable
commercial record. Choose a persistent store for state that must survive restart.

## Roadmap

### Next

#### Live Bot API validation

- [ ] Polling
  - [ ] Real update ingestion
  - [ ] Successful prefix acknowledgement
  - [ ] Failed update replay
  - [ ] Network timeout recovery
  - [ ] In-flight cancellation
- [ ] Webhook
  - [ ] HTTPS deployment
  - [ ] Secret header verification
  - [ ] Successful response acknowledgement
  - [ ] Failed handler redelivery
  - [ ] Lost acknowledgement recovery
  - [ ] Graceful shutdown
- [ ] User interactions
  - [ ] Native router dispatch
  - [ ] Typed callback roundtrips
  - [ ] Invalid callback handling
  - [ ] Pagination navigation
  - [ ] Selection flows
  - [ ] Confirmation flows
- [ ] Dialogue lifecycle
  - [ ] Multi-step conversations
  - [ ] Session expiry
  - [ ] Concurrent revision conflicts
  - [ ] Stale callback rejection
  - [ ] bbolt restart recovery
  - [ ] Redis session recovery

#### Reference applications

- [ ] Support bot pilot
  - [ ] Native message routing
  - [ ] Forum topic handling
  - [ ] Album reply handling
  - [ ] Durable support records
  - [ ] Duplicate update handling
  - [ ] Restart recovery
  - [ ] Isolated deployment verification
- [ ] NFT Shop
  - [ ] NFT catalog
  - [ ] Collection browsing
  - [ ] NFT metadata display
  - [ ] Media previews
  - [ ] Catalog pagination
  - [ ] Item availability checks
  - [ ] Typed product callbacks
  - [ ] Wallet connection flow
  - [ ] Wallet ownership verification
  - [ ] Purchase confirmation
  - [ ] Persistent order records
  - [ ] Payment provider integration
  - [ ] Verified payment events
  - [ ] Duplicate purchase handling
  - [ ] NFT delivery verification
  - [ ] Order status history
  - [ ] Sandbox transaction tests
  - [ ] Runnable application example
- [ ] Review repeated application logic
- [ ] Extract proven shared behavior

#### API stabilization

- [ ] Review usage ergonomics
- [ ] Review exported API
- [ ] Review error contracts
- [ ] Review cancellation contracts
- [ ] Review resource ownership
- [ ] Strengthen regression coverage
- [ ] Verify module independence
- [ ] Finalize public GoDoc
- [ ] Update module changelogs
- [ ] Run release preflight
- [ ] Publish independent module releases
- [ ] Verify clean module downloads

#### CLI: `new`

- [ ] Extract verified scaffold
- [ ] Select reference template
- [ ] Validate project names
- [ ] Configure module paths
- [ ] Pin dependency versions
- [ ] Generate explicit Go composition
- [ ] Generate application entrypoint
- [ ] Generate environment example
- [ ] Generate context documentation
- [ ] Generate agent instructions
- [ ] Generate deployment configuration
- [ ] Prevent file overwrites
- [ ] Test generated applications
- [ ] Publish CLI release

### Later

#### MTProto

- [ ] Independent `telegram/mtproto` module
- [ ] Native [gotd/td](https://github.com/gotd/td) integration
- [ ] Connection configuration
- [ ] Session codecs
- [ ] Session storage contracts
- [ ] Authorization lifecycle
- [ ] Graceful client shutdown
- [ ] Connection recovery
- [ ] Respect provider limits
- [ ] Isolated test fixtures
- [ ] Single-client reference example
- [ ] Optional account management
  - [ ] Account authorization state
  - [ ] Session replacement
  - [ ] Account access contracts
- [ ] Optional account runtime
  - [ ] Single connection ownership
  - [ ] Concurrent operation coordination
  - [ ] Authorization recovery
  - [ ] Explicit lifecycle events

#### CLI: selective generation

- [ ] Versioned template sources
- [ ] External template support
- [ ] Verified template versions
- [ ] `noxrail add` command
  - [ ] Select capability
  - [ ] Plan dependency changes
  - [ ] Plan configuration changes
  - [ ] Plan migration additions
  - [ ] Update explicit composition
- [ ] `noxrail upgrade` command
  - [ ] Select dependency versions
  - [ ] Check compatibility
  - [ ] Preview contract changes
  - [ ] Preview migration changes
- [ ] Shared change guarantees
  - [ ] Preview file changes
  - [ ] Preserve application code
  - [ ] Detect manual conflicts
  - [ ] Track generated files
  - [ ] Repeatable generation
  - [ ] Test partial upgrades

#### Demand-driven integrations

- [ ] Validate Mini App reference
  - [ ] Verify Telegram init data
  - [ ] Reusable UI kit
  - [ ] Selective feature packages
  - [ ] Web GraphQL contracts
  - [ ] HTTP integration contracts
- [ ] Portable deployment contract
- [ ] Extract proven provider integrations
- [ ] Extract proven application modules

## License

[Apache License 2.0](LICENSE).
