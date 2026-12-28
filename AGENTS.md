# Agent instructions

## Design principles (Casey Muratori)

Inspired by [Semantic Compression](https://caseymuratori.com/blog_0015) and
[Clean Code, Horrible Performance](https://www.computerenhance.com/p/clean-code-horrible-performance).

- Solve concrete, working use cases first. Extract shared behavior only when actual
  use reveals the right abstraction.
- Prefer direct control flow and concrete types. Do not add indirection, interfaces,
  or split functions solely to satisfy a design pattern.
- Make data and operations easy to inspect together. Prefer reducing conceptual
  complexity over reducing line count or eliminating all duplication.
- Consider the cost of allocations, copies, network calls and synchronization.
  Measure performance-sensitive changes; do not optimize speculatively.

## Project overview

Noxrail is a multi-module Go monorepo. Read [CONTEXT.md](CONTEXT.md) and
[VOCABULARY.md](VOCABULARY.md), then the corresponding module's AGENTS.md.

## Go and library design

- Write idiomatic, formatted Go. Prefer the standard library and native Telego types;
  introduce a dependency or wrapper only when it solves a concrete problem.
- Keep exported APIs small and easy to use correctly. Leave application policy,
  configuration and orchestration to callers.
- Document public contracts, ownership and invariants; avoid comments that restate code.
- Preserve native Telego routing, ingress acknowledgement and error propagation.
  Register handlers during startup, not concurrently with processing.
- Keep optional storage dependencies outside `telegram/bot`. Respect module contracts
  and update relevant documentation and tests with behavior changes.

## Verification

Follow [CONTRIBUTING.md](CONTRIBUTING.md) for quality checks and delivery.
Preserve coverage targets in `codecov.yml`. Run `mise run check` before proposing a
change; use `mise run fix` for explicit formatting. Report checks not run.
Use focused PRs; do not bypass CI or release immutable module tags without maintainer
authorization. Test against local fixtures, never real Telegram bot credentials.
