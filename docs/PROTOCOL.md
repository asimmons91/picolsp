# PicoLSP Custom Protocols

**Status:** Stable (budget protocol v1; Phase 7; editing helper protocol v1;
Phase 11)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](IDEA.md), [PHASE_2.md](specs/PHASE_2.md),
[PHASE_7.md](specs/PHASE_7.md), [PHASE_11.md](specs/PHASE_11.md),
[schemas/picolsp-budget.schema.json](schemas/picolsp-budget.schema.json)

## 1. Purpose

PicoLSP exposes two optional, capability-negotiated extensions to the standard
LSP surface:

- The **budget protocol** (§§2–7) lets editor plugins display structured
  PICO-8 token/character budget data in status bars and detail views. Standard
  LSP alone (code lens, diagnostics, hover) remains complete budget feedback;
  clients that do not negotiate this protocol receive no custom messages and
  lose no core functionality.
- The **editing helper protocol** (§8, `picolsp/enter`) lets the owned editor
  plugins obtain parser-exact smart-Enter edit plans for PICO-8 code while
  retaining synchronous plugin-local fallbacks. It is independent of the
  budget protocol and `experimental.budgetNotifications`.

The budget protocol is read-only display data: there are no client → server
budget mutations. The editing helper returns edit plans only; clients remain
responsible for applying them atomically.

Standard-LSP note: `completionProvider.triggerCharacters` is
`[".", ":", "@"]`. The `@` trigger belongs to standard LuaCATS annotation
completion ([annotation-completion.md](specs/annotation-completion.md)) and
requires no custom protocol negotiation.

## 2. Names, versions, and capability negotiation

- Namespace: `picolsp`.
- Protocol version: integer `1`.
- Server → client notification: `picolsp/budget`.
- Client → server command: `picolsp.getBudget` via standard
  `workspace/executeCommand`.
- Unknown JSON keys are ignored by both sides. Additive optional fields stay
  within version 1; breaking changes bump the protocol version list.

### 2.1 Client capability

Sent in `initialize` params:

```json
{
  "capabilities": {
    "experimental": {
      "picolsp": {
        "budget": { "versions": [1], "notifications": true }
      }
    }
  }
}
```

- `versions` is a non-empty array of supported integer protocol versions.
- `notifications` requests push updates; omitted/false means pull-only.
- An absent or invalid capability means no negotiation (standard LSP only).

### 2.2 Server capability

Returned in `InitializeResult.capabilities.experimental` when negotiated:

```json
{
  "experimental": {
    "picolsp": {
      "budget": { "versions": [1], "notifications": true }
    }
  }
}
```

`notifications` advertises that the server supports pushing snapshots. The
server also adds `picolsp.getBudget` to
`capabilities.executeCommandProvider.commands` (merging with any other
commands) when negotiated.

### 2.3 Negotiation and configuration gating

1. Compute the highest common version in the intersection of the client and
   server version lists. The current server supports `[1]`.
2. If the client capability is absent/invalid, there is no common version, or
   server config `experimental.budgetNotifications` is disabled, no custom
   capabilities are advertised (`executeCommandProvider` entry omitted and
   `capabilities.experimental` omitted), and no custom messages are sent.
   Standard LSP remains complete.
3. Otherwise the capabilities above are advertised. `picolsp/budget`
   notifications are sent only if the client set `notifications: true`; with
   `false`, `picolsp.getBudget` remains available for pull.

`experimental.budgetNotifications` defaults to `true`. Because LSP settings
are pulled after `initialize`, plugin clients omit their budget capability
when their own `picolsp.experimental.budgetNotifications` setting is false.
The server also reads workspace-root `.picolsp.json` files during
`initialize`: if workspace folders exist and every root explicitly disables
the protocol, custom capabilities are omitted. In mixed-root workspaces the
protocol is advertised and gated per unit at runtime using each unit's
effective configuration (disabled units send no notifications and are not
returned by pull; a pull for a disabled document URI returns an LSP
`RequestFailed` error with a clear configuration message).

If effective configuration becomes false after initialization, notifications
for affected units stop immediately and stale tracking is dropped so that
re-enabling later emits a fresh snapshot. If the protocol was not negotiated
at initialize, custom messaging stays unavailable for that session.

## 3. Snapshot payload

### 3.1 `updated` snapshot

```json
{
  "protocolVersion": 1,
  "state": "updated",
  "unit": {
    "uri": "file:///work/game.p8",
    "name": "game.p8",
    "kind": "cart"
  },
  "tokens": {
    "used": 7420, "limit": 8192, "remaining": 772, "over": 0,
    "level": "ok"
  },
  "characters": {
    "used": 41200, "limit": 65535, "remaining": 24335, "over": 0,
    "level": "ok"
  },
  "warningThreshold": 90,
  "contributors": [
    {
      "label": "Tab 1 (init)", "kind": "cart-tab",
      "uri": "file:///work/game.p8", "tab": 0,
      "tokens": 3000, "chars": 18000, "occurrences": 1
    },
    {
      "label": "lib.lua", "kind": "file",
      "uri": "file:///work/lib.lua",
      "tokens": 4420, "chars": 23200, "occurrences": 1
    }
  ]
}
```

Fields:

- `protocolVersion`: integer `1`.
- `state`: `"updated"` or `"removed"`.
- `unit.kind`: `"cart"` (`.p8` cartridge) or `"standalone"` (standalone
  `.lua` unit). `unit.name` is the root file basename. `unit.uri` is the
  canonical `file://` document URI of the unit root.
- `tokens` / `characters`: `{used, limit, remaining, over, level}` with
  fixed PICO-8 limits (`8192` tokens, `65535` characters).
  - `remaining = max(limit - used, 0)`.
  - `over = max(used - limit, 0)`.
  - `level`: `"limit"` when `used > limit`; `"warning"` when not over limit,
    `budget.warnings` is enabled, and `used*100 >= limit*warningThreshold`;
    otherwise `"ok"`.
- `warningThreshold`: effective `budget.warningThreshold` (1–100).
- `contributors`: exactly the Phase 2 breakdown entries, sorted by tokens
  descending, chars descending, label ascending, key ascending, with nonzero
  contributions only. `label` and `kind` mirror the breakdown
  (`"cart-tab"` or `"file"`); `tab` is the 0-based tab ordinal and is present
  only for `kind: "cart-tab"`.
- `occurrences` (additive optional v1 field): integer ≥ 1 giving the number
  of include expansion sites attributed to this contributor (for a
  `cart-tab` or standalone root, 1). Servers populate it; clients default a
  missing value to 1. It exists so included-`.lua` breakdowns can render
  `(occurrences: n)` from snapshots alone without another server call.

### 3.2 `removed` snapshot

Sent/returned when a unit is deleted/closed or ceases to have a budget
context. The payload contains only:

```json
{
  "protocolVersion": 1,
  "state": "removed",
  "unit": { "uri": "file:///work/game.p8", "name": "game.p8", "kind": "cart" }
}
```

Clients delete the stored snapshot for `unit.uri`. `removed` entries are never
included in `picolsp.getBudget` responses.

### 3.3 JSON Schema

The machine-readable schema is
[`schemas/picolsp-budget.schema.json`](schemas/picolsp-budget.schema.json)
(`$defs.budgetSnapshot` for `picolsp/budget`, `$defs.getBudgetResponse` for
the pull response). Both updated and removed snapshots allow unknown
additional properties for forward compatibility.

## 4. Notification lifecycle

`picolsp/budget` (server → client, params = snapshot) is pushed when:

- a unit's snapshot is first analyzed or its budget, breakdown, levels,
  warning threshold, or contributors change;
- a unit is removed or ceases to have a budget context (`state: "removed"`);
- a configuration or meta change affects the unit.

Rules:

- Updates are coalesced per analysis pass: one pass emits at most one
  notification per unit.
- A notification is skipped when the serialized snapshot is unchanged from the
  last successfully emitted snapshot for that unit.
- Only units whose state changed emit; ordering is deterministic by unit URI
  within a pass, and per-unit notifications are ordered as emitted.
- Plugins override stored state by latest `unit.uri`; `removed` deletes it.
- Notifications require negotiation and client `notifications: true`.
  Configuration disabling suppresses custom messages.

## 5. Pull command

Request (`workspace/executeCommand`):

```json
{
  "command": "picolsp.getBudget",
  "arguments": [{ "uri": "file:///work/lib.lua" }]
}
```

Response:

```json
{
  "protocolVersion": 1,
  "snapshots": [
    {
      "protocolVersion": 1,
      "state": "updated",
      "unit": { "uri": "file:///work/a.p8", "name": "a.p8", "kind": "cart" },
      "tokens": { "used": 43, "limit": 8192, "remaining": 8149, "over": 0, "level": "ok" },
      "characters": { "used": 282, "limit": 65535, "remaining": 65253, "over": 0, "level": "ok" },
      "warningThreshold": 90,
      "contributors": []
    }
  ]
}
```

Response selection by requested document URI:

- `.p8` cart document → `[snapshot]` for that cart (empty if the cart has no
  `__lua__` budget context or is unsupported).
- `.lua` included by parent units → snapshots of each parent cart/unit sorted
  by `unit.uri` ascending (no `removed` entries; no own standalone snapshot
  when included).
- Configured standalone `.lua` (or open `pico8-lua` not included by any cart)
  → its own `snapshot` with `unit.kind: "standalone"`.
- Binary cart (`.p8.png`/`.p8.rom`), unrelated/inert `.lua`, unknown URI →
  `{"protocolVersion":1,"snapshots":[]}`.
- Missing, extra (>1), non-object, missing/empty/non-string `uri` argument,
  or malformed JSON → JSON-RPC `InvalidParams`.
- Pull does not force analysis for unopened unrelated documents beyond what
  the workspace snapshot already knows; open documents are always analyzed.
- Calling pull when the protocol was not negotiated or when effective config
  disables it returns a clear LSP `RequestFailed` error.

The command is read-only. Clients may pull on activation/active-editor
changes to seed state; push notifications keep it updated.

## 6. Client behavior summary

- Store the latest snapshot per `unit.uri`; apply `updated`, delete on
  `removed`.
- Select active context: cart/standalone snapshot for the active buffer; for
  an included `.lua`, all matching parent snapshots sorted by `unit.uri`
  ascending (primary = first, `(+N)` suffix when multiple); unrelated buffers
  show no status.
- Compact text:
  `<prefix> <tokenUsed>/<tokenLimit> tok · <charUsed>/<charLimit> ch<flags><parents>`
  with `PICO-8` / `PICO-8 (standalone)` prefixes and ` !` / ` !!` flags.
- Markdown breakdown from snapshot fields only; included-file summaries use
  `contributors` entries matching the active URI and their `occurrences`
  (default 1).
- Version compatibility: inspect `serverInfo.version` and the server budget
  versions. Server version too old or no common budget version → clear error
  naming plugin version, required minimum server version, and detected
  version, disabling custom budget features while standard LSP stays enabled
  if initialized. Missing/unparseable version → warn once and proceed
  cautiously, enabling custom features only if capabilities negotiate.

## 7. Versioning and change log

- Additive optional JSON fields (such as `occurrences`) stay within protocol
  version 1; clients ignore unknown fields and servers ignore unknown client
  capability/argument fields.
- Breaking changes bump the protocol version list and
  `protocolVersion`/`serverInfo` budgets.
- Editing helper protocol versions are negotiated independently under
  `experimental.picolsp.editing.versions`; the current version is `1`.
- Version `1` also adds server CLI `picolsp version --json` schema v1 for
  plugin version checks:

```json
{"schemaVersion":1,"serverVersion":"0.6.2","pico8Version":"0.2.7","budgetProtocolVersions":[1]}
```

## 8. Editing helper protocol (`picolsp/enter`, optional v1)

### 8.1 Capability negotiation

Client capability in `initialize`:

```json
{
  "capabilities": {
    "experimental": {
      "picolsp": {
        "editing": { "versions": [1] }
      }
    }
  }
}
```

Server capability returned in `InitializeResult.capabilities.experimental`
when negotiated:

```json
{
  "experimental": {
    "picolsp": {
      "editing": { "versions": [1] }
    }
  }
}
```

- `versions` is a non-empty list of unique positive integer versions. Duplicate,
  non-integer, empty, or malformed lists negotiate no common version.
- Negotiation uses the highest common version with the server's `[1]` list and
  is independent of the budget protocol and
  `experimental.budgetNotifications`.
- Clients must not send `picolsp/enter` unless the capability was negotiated.
  Unknown JSON keys are ignored; additive optional fields stay in version 1.

### 8.2 Request

Method: `picolsp/enter`.

```json
{
  "textDocument": { "uri": "file:///work/game.p8", "version": 7 },
  "position": { "line": 3, "character": 12 },
  "options": { "tabSize": 2, "insertSpaces": true }
}
```

- `textDocument.version` must match the server's open-document overlay
  version; a mismatch returns `ContentModified` (-32801).
- `position` uses the negotiated LSP position encoding and must be an
  end-of-line cursor position. Non-EOL or ineligible positions return
  `status: "pass"`.
- `options` follows LSP formatting-options semantics (`tabSize` defaults to
  `2` when zero/missing and is bounded; `insertSpaces: false` uses one `\t`
  per level). Line endings are preserved from the document.

### 8.3 Response

```json
{
  "protocolVersion": 1,
  "status": "apply",
  "edits": [
    {
      "range": {
        "start": { "line": 3, "character": 12 },
        "end": { "line": 3, "character": 12 }
      },
      "newText": "\n  \nend"
    }
  ],
  "cursor": { "line": 4, "character": 2 }
}
```

- `status: "apply"`: non-empty sorted non-overlapping `TextEdit[]` within the
  document and Lua code regions, plus a post-edit cursor position. Edits insert
  appropriate PICO-8 indentation/closers: standard openers insert `end`
  (`until` for `repeat`), clauses insert indented bodies without closers,
  inline-body openers insert only the indented body, and PICO-8 shorthand
  `if`/`while` lines keep the same indentation with no closer.
- `status: "pass"`: no special handling; clients perform normal Enter. Used for
  ineligible documents/sections, non-code text, long strings/comments,
  non-EOL positions, and ordinary lines needing no custom edit.
- Malformed params and out-of-range positions return `InvalidParams`;
  unavailable documents and unnegotiated calls return `RequestFailed`; stale
  versions return `ContentModified`. Interactive edits are not rejected for
  PICO-8 budget limits; normal diagnostics/budget feedback reports the result.
- The server computes plans from the lossless CST/origin bytes, never edits
  cart headers, non-code sections, `#include` directives, `-->8` marker text,
  or long-token interiors, and supports included/standalone `.lua` documents.

### 8.4 Client behavior and fallback

- Plugins ship a synchronous local classifier as the baseline and fallback.
  They use `picolsp/enter` only when negotiated and fall back locally on
  missing capability, request error, timeout (default 100 ms), stale version,
  or malformed/out-of-range responses.
- A valid `status: "pass"` response is authoritative: perform normal Enter and
  do not run the local classifier.
- Validate `protocolVersion`, status, edit ordering/ranges, and post-edit
  cursor before applying; discard stale responses if the document version or
  cursor changed while in flight. Apply edits atomically in one undo step and
  set the cursor to the returned position.
- Fallback events are silent (debug logging only); per-Enter user error
  notifications are not shown.
- Standard LSP-only clients ignore this protocol and keep existing behavior.

## 9. Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-23: Finalized v1 protocol schema, negotiation/config gating,
  notification/pull lifecycle, additive `occurrences` field, and examples for
  Phase 7.
- 2026-12-25: Added optional Phase 11 editing helper protocol v1
  (`picolsp/enter`), independent of the budget protocol, with client
  validation/fallback requirements.
