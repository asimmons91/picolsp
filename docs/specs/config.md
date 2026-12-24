# Configuration Specification

**Status:** Stable (Phases 2–10 implemented; Phase 4 activates `metaFiles`/type severities; Phase 5 activates folder-scoped standalone globs/excludes and watcher reload; Phase 6 activates `inlayHints`; Phase 9 activates `formatter`; Phase 10 activates `lint` and default-recommended lint severities)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[PHASE_6.md](PHASE_6.md), [PHASE_7.md](PHASE_7.md)

## Scope

Settings model for workspace-root `.picolsp.json` and the LSP settings section
`picolsp`, including precedence, schema, validation, watching, and glob
matching. Phase 2 rules below are implemented by `internal/config` and the
workspace/LSP layers; later phases add keys alongside these.

## Sources and decisions recorded

- **Sources and precedence:** built-in defaults < workspace-root
  `.picolsp.json` < editor/user LSP settings returned by
  `workspace/configuration` for section `picolsp` scoped to the workspace
  folder. Merge is per key; maps (`diagnostics.severities`) merge key-wise;
  arrays replace the lower layer when present. Only workspace-root
  `.picolsp.json` files are read; no nested project config files.
- **Multi-root:** each workspace folder is an independent root with its own
  effective config; files belong to the deepest matching root (innermost wins
  for nested roots); files outside any folder use defaults + global settings.
  A folder's discovery excludes apply only to files owned by that folder, so
  a nested folder's config is not shadowed by its parent.
- **Schema artifact:** shared JSON schema checked in at
  `docs/schemas/picolsp.schema.json` for editors/docs (draft 2020-12,
  `additionalProperties: false`, severity enum, threshold bounds, defaults).
  Runtime validation is hand-written per-key in `internal/config` with
  contract tests against the schema; no JSON-Schema library dependency.
- **Glob semantics:** POSIX-style paths relative to the workspace folder;
  `*`/`?` do not cross `/`; `**` crosses segments (and `**/` matches zero or
  more leading segments); `[...]` character classes; backslash escapes a
  literal character on every platform (glob patterns are not slash-converted);
  no brace expansion or `!` negation in Phase 2. Excludes
  match file and directory paths (excluding a directory prunes its subtree;
  `dir/**` excludes everything under `dir`). Invalid patterns warn and are
  ignored.
- **Error handling:** JSON syntax/file errors ignore the file and use lower
  layers/defaults; unknown keys or invalid values fall back per key. Warnings
  are logged and surfaced via one `window/showMessage` Warning per reload,
  deduplicated by content. When warnings clear the dedupe state resets so a
  later identical warning is shown again; never fatal. Pull settings on
  `initialized`, `workspace/didChangeConfiguration`, and `.picolsp.json`
  changes.

## Active keys and defaults

| Key | Type | Default | Status |
|---|---|---|---|
| `files.standaloneLuaGlobs` | string[] | `[]` | Active Phase 2/5 (validated globs; folder-scoped standalone `.lua` discovery excludes cart-included/meta/excluded/hidden files) |
| `workspace.exclude` | string[] | `[]` | Active Phase 2/5 (hidden dirs skipped by separate fixed rule; validated globs per folder) |
| `budget.warningThreshold` | integer 1–100 | `90` | Active Phase 2 |
| `budget.warnings` | boolean | `true` | Active Phase 2 (`false` forces threshold diagnostics off even with severity overrides) |
| `budget.codeLens` | boolean | `true` | Active Phase 2 (hides cart, standalone, and included-file budget lenses; hover stays available) |
| `diagnostics.severities` | map code → `error\|warning\|information\|hint\|off` | `{}` | Active Phase 2/4/10 (four budget codes, all 14 type codes, and all 35 lint codes; `deprecated` defaults off but `strict` preset enables warning; unknown keys/values warn and are ignored) |
| `metaFiles` | string[] | `[]` | Active Phase 4 (validated POSIX-style globs relative to workspace folder; explicit meta stub files loaded outside cart budgets) |
| `inlayHints.types` | boolean | `true` | Active Phase 6 (type inlay hints toggle; unknown key warns in earlier phases) |
| `inlayHints.parameterNames` | boolean | `true` | Active Phase 6 (parameter-name inlay hints toggle; unknown key warns in earlier phases) |
| `formatter.columnWidth` | integer `0..1000` | `80` | Phase 9 formatting line width (`0` disables width-driven wrapping) |
| `formatter.lineEndings` | string enum | `preserve` | Phase 9 formatting line endings (`preserve`, `unix`, `windows`) |
| `formatter.quoteStyle` | string enum | `autoPreferDouble` | Phase 9 short-string quote style (`autoPreferDouble`, `autoPreferSingle`, `forceDouble`, `forceSingle`) |
| `formatter.callParentheses` | string enum | `none` | Phase 9/10 call-sugar parentheses (`always`, `noSingleString`, `noSingleTable`, `none`, `input`); default token-minimizing |
| `formatter.spaceAfterFunctionNames` | string enum | `never` | Phase 9 function-name spacing (`never`, `definitions`, `calls`, `always`) |
| `formatter.blockNewlineGaps` | string enum | `never` | Phase 9 block-edge blank lines (`never`, `preserve`) |
| `formatter.collapseSimpleStatement` | string enum | `never` | Phase 9 simple block collapsing (`never`, `input`, `functionOnly`, `conditionalOnly`, `always`) |
| `formatter.sortRequires` | boolean | `false` | Phase 9 top-level require-block sorting |
| `lint.preset` | `off`/`recommended`/`strict` | `recommended` | Phase 10 lint preset; `strict` enables `deprecated` warning default unless overridden |
| `lint.options.empty-if.commentsCount`, `lint.options.empty-loop.commentsCount` | boolean | `false` | Comments count as content when true |
| `lint.options.shadowed-local.ignorePattern`, `unused-local.ignorePattern`, `unused-parameter.ignorePattern`, `unscoped-global-write.ignorePattern` | RE2 regexp string | `^_` | Identifier ignore patterns |
| `lint.options.unused-parameter.allowUnusedSelf` | boolean | `true` | Allow unused `self` parameter |
| `lint.options.cyclomatic-complexity.maximumComplexity` | integer 1–1000 | `40` | Complexity threshold |
| `lint.options.multiple-statements.oneLineIf` | `breakReturnOnly`/`allow`/`deny` | `breakReturnOnly` | Standard one-line if policy |
| `experimental.budgetNotifications` | boolean | `true` | Active Phase 7 (toggles the optional custom budget protocol; `false` omits custom capabilities and sends no custom notifications/messages, standard LSP only; runtime changes stop notifications and disable `picolsp.getBudget`) |

## Normative validation rules

- Top-level value must be a JSON object; trailing data after the object is an
  error. Non-object top-level values are ignored with a warning/error.
- An optional root `$schema` string is accepted and ignored (documented example
  and editor convention). Unknown keys at any active object level warn and are
  ignored; invalid value types/bounds warn and fall back to the lower layer/default for that key
  (sibling valid keys in the same object still apply).
- `budget.warningThreshold` must be a JSON numeric value equal to an integer
  in `1..100` (integral forms such as `95.0` and `9.5e1` are accepted as 95
  per JSON Schema `integer` semantics; non-integral or out-of-range values
  warn and fall back); `warnings`/`codeLens` must be booleans; severity
  values must be one of the five enum strings and codes must be known budget
  or Phase 4 type/annotation codes; invalid `metaFiles` globs warn and are
  ignored.
- Warning order is deterministic (sorted keys) so reload deduplication does
  not flap; one `window/showMessage` Warning is sent per changed warning set.
- LSP settings values received from `workspace/configuration` are parsed with
  the same validator; malformed settings layers warn and leave lower layers
  active. Clients without `workspace.configuration` use defaults +
  `.picolsp.json` only.
- Budget diagnostics default severities apply when no override is present;
  `off` suppresses a diagnostic; `budget.warnings = false` additionally
  suppresses the threshold codes (limit diagnostics remain).
- `inlayHints.types` and `inlayHints.parameterNames` must be booleans; the
  defaults are `true` for each. Invalid values warn and fall back per key;
  disabling inlay hints has no effect on diagnostics, formatting, or
  `budget.codeLens`.
- `formatter.*` keys validate per leaf key: `columnWidth` is an integer
  `0..1000`; the enum values match `PHASE_9.md` §7.1; `sortRequires` is a
  boolean. Invalid values warn and fall back per key; indentation is supplied
  by LSP `FormattingOptions` or CLI/EditorConfig, not this section.

## Examples

Workspace-root `.picolsp.json`:

```json
{
  "$schema": "./docs/schemas/picolsp.schema.json",
  "files": {
    "standaloneLuaGlobs": ["src/**/*.lua", "tools/*.lua"]
  },
  "workspace": {
    "exclude": ["vendor/**", "build"]
  },
  "budget": {
    "warningThreshold": 85,
    "warnings": true,
    "codeLens": true
  },
  "diagnostics": {
    "severities": {
      "token-threshold": "information",
      "char-limit": "error"
    }
  },
  "inlayHints": {
    "types": true,
    "parameterNames": false
  }
}
```

LSP settings section `picolsp` (editor settings layer overrides file keys):

```json
{
  "budget": {
    "warningThreshold": 90,
    "codeLens": false
  },
  "diagnostics": {
    "severities": {
      "token-threshold": "off"
    }
  }
}
```

## Edge cases and quirks

- Invalid `.picolsp.json` JSON/file errors ignore the whole file (defaults +
  LSP settings still apply) and warn with the config path; malformed individual
  keys fall back per key.
- A nested workspace folder's root config owns files under it; the parent
  folder's excludes do not hide child-owned files.
- The standalone CLI walks upward from a checked file's directory to the
  nearest ancestor containing `.git` (or the filesystem root) and resolves the
  outermost `.picolsp.json` in that range as the project root; nested configs
  below that outermost config are ignored, and an outer config above the git
  boundary is not escaped into.
- Config changes trigger full snapshot rebuild, reanalysis, diagnostics and
  code-lens refresh; Phase 2 watches `**/.picolsp.json`, and Phase 4 adds the
  active `metaFiles` globs (re-registering watchers when config or folders
  change).
- No PICO-8 runtime probes apply (`CHAR-*`/`TOK-*` rows are unrelated).

## Oracle evidence and fixtures

No PICO-8 oracle fixture applies; contract tests in
`internal/config/config_test.go` verify schema/validator agreement on
canonical good/bad configs, warnings, fallback, precedence, glob matching, and
invalid JSON; workspace/LSP tests cover reload, dedupe, warning reset, and
nested-root ownership.

## Open unknowns / probe tasks

- Editor `$schema` association/documentation wiring for plugins is documented
  in the editor READMEs (`editors/neovim/README.md`,
  `editors/vscode/README.md`).

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-19: Phase 2 normative validation/merge/watching rules, schema
  artifact, examples, and contract tests recorded.
- 2026-12-21: Phase 4 activates `metaFiles` glob validation/loading and
  all type/annotation codes in `diagnostics.severities`; schema updated.
- 2026-12-22: Phase 6 activates `inlayHints.types` and
  `inlayHints.parameterNames` (boolean defaults true); schema updated.
- 2026-12-23: Phase 7 activates `experimental.budgetNotifications`
  (custom budget protocol negotiation/runtime gating); schema description
  updated.
