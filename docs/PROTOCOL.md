# PicoLSP Custom Budget Protocol (Outline)

**Status:** Draft outline (Phase 0; finalized in Phase 7)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](IDEA.md), [PHASE_2.md](specs/PHASE_2.md),
[PHASE_7.md](specs/PHASE_7.md)

## Purpose

Optional, capability-negotiated extension to the standard LSP surface that lets
editor plugins display structured PICO-8 token/character budget data in status
bars and detail views. Standard LSP alone (code lens, diagnostics, hover) must
remain complete budget feedback; clients that do not negotiate this protocol
receive no custom messages and lose no core functionality.

## Outline of recorded decisions

- **Namespace/protocol version:** `picolsp`, protocol version `1`.
- **Negotiation:** client capability
  `capabilities.experimental.picolsp.budget = { versions: [1],
  notifications: true }`; server advertises supported versions in
  `capabilities.experimental.picolsp.budget`. Highest common version is used.
  No common version/capability → custom capabilities omitted, no custom
  messages sent. Server config `experimental.budgetNotifications: false`
  disables the custom protocol entirely: custom capabilities are omitted and
  no custom messages (push or pull) are sent; standard LSP remains complete.
- **Server → client notification:** `picolsp/budget` carrying a budget snapshot
  (protocolVersion, state `updated`/`removed`, unit `{uri, name, kind:
  cart|standalone}`, `tokens`/`characters` `{used, limit, remaining, over,
  level: ok|warning|limit}`, `warningThreshold`, sorted `contributors` array
  with `{label, kind, uri, tab?, tokens, chars}`). Pushed when a unit's budget/
  breakdown changes (coalesced, skipped when unchanged), on unit removal, and
  after config/meta changes.
- **Client → server command:** `picolsp.getBudget` via standard
  `workspace/executeCommand` with `[{"uri": "<document URI>"}]`, returning
  `{protocolVersion, snapshots: [...]}`: own snapshot for a cart/standalone
  unit, parent cart snapshots sorted by unit URI for an included `.lua`, empty
  for unrelated/unknown docs.
- **Versioning:** additive optional fields stay within v1; breaking changes
  bump protocol version; unknown fields ignored; plugin/server capability
  checks degrade gracefully. Full JSON schema, exact field requirements,
  examples, and lifecycle details are finalized in Phase 7 and written here.

## Open issues to finalize in Phase 7

- Exact schema names/field naming (`unit` vs `cart`), negotiation edge cases,
  notification/pull ordering and coalescing details, version compatibility
  messages, and test fixtures/mock-client suite.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
