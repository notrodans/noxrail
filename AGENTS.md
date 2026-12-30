# Agent instructions

## Design principles

Follow [semantic compression](https://caseymuratori.com/blog_0015), not prescriptive
Clean Code rules. See [Clean Code, Horrible Performance][clean-code-critique] and
[On inlined code][inlined-code].

[clean-code-critique]: https://www.computerenhance.com/p/clean-code-horrible-performance
[inlined-code]: https://number-none.com/blow/john_carmack_on_inlined_code

- Solve concrete, working use cases first. Extract shared behavior when actual usage
  reveals the right abstraction; tolerate temporary duplication rather than guessing.
- Prefer direct control flow, explicit branches and concrete types. Add an interface,
  wrapper or layer only when it solves a real problem, not to satisfy a design pattern.
- Keep related operations, state changes and their ordering visible together. Extract
  functions when they clarify behavior; do not split code to meet a size rule.
- Shape data around the operations that use it. Consider allocations, copies, I/O and
  synchronization costs; measure performance-sensitive changes instead of guessing.

## Project overview

Noxrail is a multi-module Go monorepo. Read [CONTEXT.md](CONTEXT.md) and
[VOCABULARY.md](VOCABULARY.md), then the corresponding module's AGENTS.md.

## Go and library design

- Write idiomatic, formatted Go. Prefer the standard library and native Telego types;
  introduce a dependency or wrapper only when it solves a concrete problem.
- Keep exported APIs small and easy to use correctly. Leave application policy,
  configuration and orchestration to callers.
- Express application intent in the public API. Hide routine transport,
  persistence and concurrency mechanics behind tested operations; keep
  meaningful outcomes and business decisions explicit.
- Document public contracts, ownership and invariants; avoid comments that restate code.
- Trust established native contracts. Check untrusted inputs and local invariants at
  their owning boundaries; do not revalidate provider-owned formats or values that
  have already been established. Simplify conditions by meaning, not line count.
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
