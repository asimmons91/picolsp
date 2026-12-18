# Configuration Specification

**Status:** Draft (Phase 0 outline; normative completion in Phase 2 and later
phases)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[PHASE_6.md](PHASE_6.md), [PHASE_7.md](PHASE_7.md)

## Scope

Settings model for `.picolsp.json` and the LSP settings section `picolsp`,
including precedence, schema, validation, and glob matching. This is an
outline of decisions recorded in the roadmap; detailed normative rules are
completed in Phase 2.

## Decisions recorded

- **Sources and precedence:** built-in defaults < workspace-root
  `.picolsp.json` < editor/user LSP settings returned by
  `workspace/configuration` for section `picolsp` scoped to the workspace
  folder. Maps (`diagnostics.severities`) merge key-wise; arrays replace the
  lower layer when present. Only workspace-root `.picolsp.json` files are
  read; no nested project config files.
- **Multi-root:** each workspace folder is an independent root with its own
  effective config; files belong to the deepest matching root (innermost wins
  for nested roots); files outside any folder use defaults + global settings.
- **Schema artifact:** shared JSON schema checked in at
  `docs/schemas/picolsp.schema.json` for editors/docs (planned; not yet
  created); runtime validation is hand-written per-key in `internal/config`
  with contract tests against the schema.
- **Glob semantics:** POSIX-style paths relative to the workspace folder;
  `*`/`?` do not cross `/`; `**` crosses segments; `[...]` character classes;
  no brace expansion or `!` negation in Phase 2. Excludes match file and
  directory paths (excluding a directory prunes its subtree; `dir/**`
  excludes everything under `dir`). Invalid patterns warn and are ignored.
- **Error handling:** JSON syntax/file errors ignore the file and use lower
  layers/defaults; unknown keys or invalid values fall back per key; warnings
  are logged and surfaced via one `window/showMessage` Warning per reload,
  rate-limited/deduplicated, never fatal.

## Active keys and defaults

| Key | Type | Default | Status |
|---|---|---|---|
| `files.standaloneLuaGlobs` | string[] | `[]` | Active Phase 2 |
| `workspace.exclude` | string[] | `[]` | Active Phase 2 (hidden dirs skipped by separate fixed rule) |
| `budget.warningThreshold` | integer 1–100 | `90` | Active Phase 2 |
| `budget.warnings` | boolean | `true` | Active Phase 2 |
| `budget.codeLens` | boolean | `true` | Active Phase 2 |
| `diagnostics.severities` | map code → `error\|warning\|information\|hint\|off` | `{}` | Active Phase 2 (four budget codes: `token-threshold`, `token-limit`, `char-threshold`, `char-limit`; later phases add codes; unknown keys warn) |
| `metaFiles` | string[] | `[]` | Reserved; active Phase 4 |
| `inlayHints.types` | boolean | `true` | Active Phase 6 (inactive in Phase 2: unknown key warns until then) |
| `inlayHints.parameterNames` | boolean | `true` | Active Phase 6 (inactive in Phase 2: unknown key warns until then) |
| `experimental.budgetNotifications` | boolean | `true` | Reserved; active Phase 7 (toggles the optional custom budget protocol; `false` sends no custom messages/capabilities, standard LSP only) |

## Normative rules

Outline only: the decisions above summarize the recorded configuration model;
normative rules (key validation, merge semantics, error messages, schema) are
finalized in Phase 2 ([PHASE_2.md](PHASE_2.md)) and later phases as keys are
activated.

## Examples

To be added in Phase 2 when the `.picolsp.json` schema is finalized (a sample
workspace config and LSP settings block).

## Edge cases and quirks

Configuration edge cases (invalid JSON, unknown keys, per-key fallback,
multi-root precedence, glob match semantics) are specified in Phase 2; no
PICO-8 runtime probes apply (`CHAR-*`/`TOK-*` rows are unrelated).

## Oracle evidence and fixtures

No oracle fixture applies; validation is covered by schema/validator tests and
canonical good/bad config fixtures added in Phase 2.

## Open unknowns / probe tasks

- Exact schema file location/format and editor `$schema` association.
- Detailed validation messages/rate-limit behavior and unknown-key handling.
- Any additional keys added by later phases must update this spec and the
  schema together.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
