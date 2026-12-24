# Phase 10 — PICO-8-Aware Linter, Quick Fixes, and Editor Integration

**Status:** Stable (Phase 10 implemented)
**Phase:** 10
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_4.md](PHASE_4.md), [PHASE_6.md](PHASE_6.md),
[PHASE_9.md](PHASE_9.md), [types.md](types.md),
[counting.md](counting.md), [config.md](config.md),
[formatting.md](formatting.md), [quirks.md](quirks.md),
[selene](https://github.com/Kampfkarren/selene) (reference only)

## 1. Purpose and resolved direction

Phase 10 adds a PICO-8-aware linter to PicoLSP and exposes its safe rewrites
as quick fixes and save-time auto-fixes in the standard LSP surfaces used by
the Neovim and VS Code plugins. It also resolves the Phase 9 formatter's
token-increasing behaviors in favor of token saving wherever semantics and
formatting safety allow.

Resolved decisions:

- **Default preset:** `lint.preset` defaults to `recommended` (overrides the
  earlier opt-in lint default in [IDEA.md](../IDEA.md)); `off` disables all
  lint rules, and `strict` adds stricter checks. Existing syntax, budget, and
  type diagnostics remain unchanged, and lint diagnostics default to advisory
  warning/hint severities so they do not fail `check` unless configured as
  errors.
- **Auto-fix on save:** add a standard LSP `source.fixAll.picolsp` (and
  `source.fixAll` filter compatibility) code action that applies all safe
  auto-fixable lint edits for a document. Compose it with formatting in the
  editors' save workflows: Neovim's plugin save hook runs lint auto-fix then
  formatting (new default-on `fix_on_save` alongside `format_on_save`); VS
  Code uses built-in `editor.codeActionsOnSave` with
  `"source.fixAll.picolsp"` alongside `editor.formatOnSave`; the VS Code
  extension contributes a language-scoped default enabling
  `source.fixAll.picolsp` (`"explicit"`) for `[pico8]`/`[pico8-lua]` (users
  can override or disable it in matching language-scoped settings), while
  `editor.formatOnSave` remains opt-in.
  Formatting itself remains pure and never performs semantic lint rewrites.
- **Auto-fixable subset:** token-saving rules plus safe correctness quick
  fixes are auto-fixable; manual-only quick fixes (for example unused-variable
  underscore prefixes) remain explicit quick fixes and are not applied by
  save-time fix-all.
- **Selene as reference, not dependency:** borrow selene's rule ideas,
  categories, configurable options, and false-positive discipline. PICO-8
  syntax support, rule implementations, fixtures, and metadata are
  independent Go/Go+LuaCATS work; no selene source or fixtures are copied.
- **PICO-8 first:** implement the generic Lua rules that fit PICO-8, adapt
  conflicting style rules, reject rules whose Lua assumptions do not hold
  (for example IEEE `NaN`/infinity and `table.clone`), and add PICO-8-specific
  callback, catalog, type-aware, and token-saving rules.
- **No duplicate diagnostics:** rules already covered by the catalog/type
  checker (`undefined-global`, argument/type checks, `deprecated`) are not
  reimplemented; the strict preset may enable existing `deprecated`.
- **Token saving is a shared, single-owner policy:** formatter defaults become
  token-minimizing for syntax-only rewrites it owns (`callParentheses = none`,
  unary sign + numeric literal folding is unbreakable and normalized);
  linter rules own semantic token-saving rewrites and provide quick fixes with
  exact token deltas. Explicit formatter options that would add parentheses
  opt out of the corresponding conflicting lint rule, so formatting and lint
  fixes never oscillate.
- **Quick fixes:** safe lint quick fixes are direct LSP `WorkspaceEdit`
  responses (`kind: quickfix`), verified on the origin document/unit before
  returning. The `source.fixAll.picolsp` action uses the same verified fix
  planners and invariants. Suppression uses the existing `---@diagnostic`
  directive mechanism, extended to lint codes. No lazy resolve and no CLI
  auto-fix in Phase 10.
- **Editors stay thin:** both plugins consume standard LSP diagnostics and
  code actions through their editors' built-in quick-fix UI. Plugin work is
  settings pass-through, documentation, and tests; no editor-side lint rules
  or duplicated logic.
- **CLI integration:** `picolsp check` (human and `--json`) reports enabled
  lint diagnostics; no separate `picolsp lint` command.
- **PICO-8/cart safety:** lint edits are confined to Lua code regions, map
  through Phase 2 source maps to tabs/included files, preserve line endings,
  BOM, final-newline state, `#include` lines, `-->8` markers, and non-code
  cart bytes, and degrade safely on malformed/incomplete code.
- **Reference/attribution policy:** selene is a behavioral reference only;
  independent implementation; add an acknowledgment and rule parity table
  when shipped; do not claim selene compatibility or copy MPL-2.0 code or
  fixtures.

**Boundaries:** no compressed-size estimation, no per-function token-hotspot
report, no binary cart support, no non-code cart edits, no new diagnostics
for syntax/type issues already covered elsewhere, no cross-document/selection-
wide source fixes, and no generic Lua/Luau/Roblox lint support.

## 2. Packages, pipeline, and LSP surfaces

| Package | Phase 10 responsibility |
|---|---|
| `internal/lint` | Pure rule engine, rule registry, rule metadata/options, CST/type helpers, token-saving guards, quick-fix planning |
| `internal/analysis` | Runs enabled lint rules per unit in assembled cart context; adds lint diagnostics and lint fix models; preserves source-map/origin mapping |
| `internal/config` | Adds `lint.preset`, per-rule options, and all lint codes in `diagnostics.severities`; schema/docs validation |
| `internal/catalog` | Adds curated `mustUse` metadata (and uses existing `Deprecated`) for catalog-backed rules |
| `internal/lsp` | Publishes lint diagnostics, expands suppressible codes, returns verified lint quick fixes and `source.fixAll.picolsp` edits from `textDocument/codeAction`; advertises the new source code-action kind |
| `cmd/picolsp` | `check` includes enabled lint diagnostics and JSON fields/exit semantics |
| `internal/format` | Token-saving Phase 9 updates: default `callParentheses = none`, unary sign/literal atomic invariant, conflict-policy helper |
| `editors/neovim` | Adds default-on `fix_on_save` unified save pipeline (lint source-fix then format), documents/tests `settings.lint` pass-through and built-in quick-fix workflow; no lint logic or new keymaps |
| `editors/vscode` | Exposes `picolsp.lint.*` settings in schema/settings.ts/mapping/tests; contributes language-scoped `editor.codeActionsOnSave` defaults with `source.fixAll.picolsp` for `[pico8]`/`[pico8-lua]` and documents override/disable usage; verifies quick-fix/source-fix save paths |

Lint runs as part of per-unit analysis after syntax/type analysis is
available. It operates on the lossless CST, resolved symbols/scopes, type
information, catalog, counting contributions, and origin source map. Units
remain assembled carts/standalone `.lua` documents; shared `.lua` files are
linted in each parent cart context and diagnostics are aggregated on their
origin document. Meta stub files are not linted. Rules skip constructs that
overlap lexer/parser error nodes and never panic on incomplete input.

Diagnostics are deterministic (span/code order), tagged appropriately
(`Unnecessary` for unused/unreachable, `Deprecated` for deprecated), and
reported with stable kebab-case codes. Existing diagnostic publishing, code
lens, budget, semantic token, navigation, and custom budget protocol behavior
is unchanged.

## 3. Rule model, diagnostics, presets, and configuration

### 3.1 Rule model

Each rule declares:

- stable kebab-case diagnostic code, summary/message template, category
  (`correctness`, `unused`, `complexity`, `pico8`, `tokens`, `style`)
- default severity and membership in `recommended` / `strict` presets
- optional validated options (defaults, schema, warning/fallback behavior)
- whether it has a deterministic quick fix and whether the fix is preferred
- required analysis inputs (CST, scopes, types, catalog, counting) and
  malformed-region behavior

Default lint severities are advisory: `warning` for likely correctness bugs
and PICO-8 safety problems; `hint` for unused/shadow/style/token-saving
suggestions. No lint rule defaults to `error`; users can elevate any code via
`diagnostics.severities`. `off` disables. Quick fixes are only returned for
diagnostics that are emitted under effective config.

### 3.2 Presets and code sets

| Preset | Contents |
|---|---|
| `off` | No lint rules; existing syntax/budget/type diagnostics unchanged. |
| `recommended` (default) | Low-false-positive correctness/dead-code/PICO-8 rules plus token-saving hint rules (§4.2–§4.4). |
| `strict` | All `recommended` rules plus stricter scope/global/shadow/style/complexity rules and existing `deprecated` warning default (§4.3–§4.4). |

Preset defaults are applied first; any explicit entry in
`diagnostics.severities` for a code overrides the preset default (including
enabling a rule not in the preset when non-`off`, or disabling with `off`).
Explicit severity map entries from all layers merge key-wise using existing
config precedence: built-in defaults < `.picolsp.json` < editor/user LSP
settings. `strict` supplies a default warning for the existing `deprecated`
type diagnostic; it remains off in `off`/`recommended` and can always be
overridden.

### 3.3 Configuration and schema

Add a `lint` object to `.picolsp.json` and the LSP `picolsp` settings section
(camelCase keys, validated, unknown keys/invalid values warn and fall back
per key, matching `formatter`):

```json
{
  "lint": {
    "preset": "recommended",
    "options": {
      "empty-if": { "commentsCount": false },
      "shadowed-local": { "ignorePattern": "^_" },
      "unused-parameter": { "ignorePattern": "^_", "allowUnusedSelf": true },
      "cyclomatic-complexity": { "maximumComplexity": 40 }
    }
  },
  "diagnostics": {
    "severities": {
      "unused-local": "warning",
      "call-sugar-parens": "off"
    }
  }
}
```

| Key | Values | Default |
|---|---|---|
| `lint.preset` | `off`, `recommended`, `strict` | `recommended` |
| `lint.options.empty-if.commentsCount` | boolean (true = comments make a block non-empty) | `false` |
| `lint.options.empty-loop.commentsCount` | boolean (same) | `false` |
| `lint.options.shadowed-local.ignorePattern` | RE2-style Go regexp string | `"^_"` |
| `lint.options.unused-local.ignorePattern` | regexp string | `"^_"` |
| `lint.options.unused-parameter.ignorePattern` | regexp string | `"^_"` |
| `lint.options.unused-parameter.allowUnusedSelf` | boolean | `true` |
| `lint.options.unscoped-global-write.ignorePattern` | regexp string | `"^_"` |
| `lint.options.cyclomatic-complexity.maximumComplexity` | integer 1–1000 | `40` |
| `lint.options.multiple-statements.oneLineIf` | `breakReturnOnly`, `allow`, `deny` | `breakReturnOnly` |

Invalid regexps, out-of-range values, or unknown option keys warn and fall
back per key; config warnings use existing deduped `showMessage` behavior.
`docs/schemas/picolsp.schema.json` enumerates the `lint` object, option keys,
and all new lint codes inside `diagnostics.severities` with
`additionalProperties: false`. The `--json` diagnostic schema remains
`schemaVersion: 1` (same fields; lint codes are additional stable codes).
VS Code's configuration schema/settings mapping and Neovim's `settings`
pass-through expose `lint.preset` and `lint.options`; VS Code includes lint
keys only when explicitly configured so file precedence is preserved.

### 3.4 Suppression directives

`---@diagnostic disable`, `enable`, `disable-next-line`, `disable-line`
extend to lint diagnostic codes; `all` also suppresses lint diagnostics.
Directive placement/scope semantics match [types.md](types.md) §3.3. Unknown
codes remain ignored for forward compatibility. Syntax, budget, cart/include,
and non-lint diagnostics remain unaffected by `---@diagnostic`. The existing
suppress quick fix and `suppressibleDiagnosticCodes` include lint codes and
emit a combined directive for codes sharing a target line without changing
existing behavior.

## 4. Rule catalog

### 4.1 Selene parity matrix

Selene reference: `Kampfkarren/selene` lints (non-Roblox; Roblox-specific
rules are out of scope). Picolsp uses independent kebab-case codes.

| Selene rule | Picolsp disposition |
|---|---|
| `almost_swapped` | Port as `almost-swapped` (§4.2). |
| `bad_string_escape` | Invalid escapes remain lexer syntax errors; port only the style check as strict `unnecessary-string-escape`. |
| `compare_nan` | Reject/probe-gated: PICO-8 fixed-point numbers have no IEEE NaN; no selene self-comparison fix. |
| `constant_table_comparison` | Port as `constant-table-comparison`. |
| `deprecated` | Existing `deprecated` type diagnostic; strict preset enables it; catalog/`@deprecated`. |
| `divide_by_zero` | Reject/probe-gated: fixed-point semantics and suggested Lua `math.huge` replacements do not apply. |
| `duplicate_keys` | Port as `duplicate-keys` with PICO-8 literal normalization. |
| `empty_if` | Port as `empty-if`; PICO-8 shorthand empty bodies exempt. |
| `empty_loop` | Port as `empty-loop`; PICO-8 shorthand empty bodies exempt. |
| `global_usage` | Reject: banning `_G`/globals conflicts with PICO-8 idioms; no `_G` rule. |
| `high_cyclomatic_complexity` | Port as `cyclomatic-complexity`, strict/opt-in, configurable. |
| `if_same_then_else` | Port as `if-same-then-else`. |
| `ifs_same_cond` | Port as `ifs-same-cond` with side-effecting-call guard. |
| `incorrect_standard_library_use` | Covered by catalog/type checker; extend catalog metadata/constraints instead of a duplicate lint. |
| `manual_table_clone` | Not applicable (`table.clone` absent in PICO-8 0.2.7); PICO-8 idioms live in token rules. |
| `mismatched_arg_count` | Covered by `missing-parameter`/`redundant-parameter` and type checks. |
| `mixed_table` | Port as strict `mixed-table` only; mixed tables are often intentional in compact PICO-8 code. |
| `multiple_statements` | Port as strict `multiple-statements`; always exempt PICO-8 shorthand and `?` lines. |
| `must_use` | Port concept as `must-use-call` backed by new catalog `mustUse` metadata. |
| `parenthese_conditions` | Port as strict `parenthese-conditions`; never flag PICO-8 shorthand conditions. |
| `restricted_module_paths` | Not applicable (no module paths; `#include` only). |
| `shadowing` | Port as `shadowed-local`; add PICO-8 `shadowed-builtin` strict rule. |
| `suspicious_reverse_loop` | Port as `suspicious-reverse-loop`. |
| `type_check_inside_call` | Port as `type-check-inside-call`. |
| `unbalanced_assignments` | Port as `unbalanced-assignments` with multi-return/trailing-`nil` exceptions. |
| `undefined_variable` | Covered by existing `undefined-global` (catalog/meta-aware). |
| `unscoped_variables` | Adapt as strict `unscoped-global-write`; PICO-8 globals/callbacks are idiomatic. |
| `unused_variable` | Port as `unused-local` and `unused-parameter` with PICO-8 callback/export exemptions. |
| `invalid_lint_filter` | Suppression directives ignore unknown codes by contract; validate malformed directive syntax only if already a diagnostic (no new rule). |
| Roblox-specific lints | Out of scope (no Roblox APIs). |

### 4.2 Recommended correctness and PICO-8 rules

Default severity is `warning` unless noted.

| Code | Behavior and exceptions |
|---|---|
| `almost-swapped` | Adjacent simple assignments `a = b; b = a` (same block, no comments/trivia between statements) look like a failed swap. Quick fix `a, b = b, a`; exact token delta reported. |
| `duplicate-keys` | Duplicate static keys in one table constructor; normalize PICO-8 numeric/string/boolean literal keys and account for positional keys colliding with explicit numeric keys. |
| `constant-table-comparison` | `==`/`~=` with a direct table constructor operand; table identity comparison is always false/true. Ignore non-literal tables. |
| `if-same-then-else` | Identical token-normalized branch bodies in an if/elseif/else chain; supports PICO-8 shorthand `elseif`/`else` and `do`-as-`then`. |
| `ifs-same-cond` | Duplicate token-normalized conditions in one if chain; skip conditions containing calls/method calls/other side-effect-prone expressions to avoid false positives. |
| `type-check-inside-call` | `type(expr == "name")`/`~=` (comparison passed into `type`) where the comparison result is always `"boolean"`. Only for the unshadowed catalog `type` builtin; quick fix moves the comparison outside `type(...)`. |
| `suspicious-reverse-loop` | Numeric `for` with omitted step, limit statically `1`, and a start expression not statically `<= 1` (e.g. `for i = #t, 1 do`). Quick fix adds `, -1`; its token delta (possibly positive) is reported and budget-checked. |
| `unbalanced-assignments` | Assignment/local assignment with too many RHS values (`a = 1, 2`) or too few where the last RHS is not a call, vararg, or `nil` (`a, b, c = 1`). Skip `a, b = call()` and trailing-`nil` forms. No quick fix. |
| `unreachable-code` | Statements after an unconditional `return`, `break`, or `goto` in the same block until a label/control-flow target; conservative around labels and goto targets. |
| `same-scope-redeclaration` | A second `local` declaration with the same name in the same block. Note: does not flag shadowing in nested blocks. |
| `and-or-fallback` | `cond and value or fallback` where the resolved type of `value` may be `false` or `nil`; suppress for `any`/`unknown`/`error`. No automatic fix. |
| `empty-if` | Empty standard `if`/`elseif`/`else` branch. PICO-8 shorthand bodies (`if (cond);`) are exempt. `commentsCount` follows §3.3. |
| `empty-loop` | Empty standard `while`, `repeat`, numeric `for`, or generic `for` loop body; shorthand `while (cond);` exempt. Same `commentsCount` option. |
| `conflicting-callbacks` | Both `_update` and `_update60` are defined as globals in the assembled cart; `_update60` takes precedence and `_update` never runs. Secondary span points at the other callback when available. |
| `non-global-callback` | `_init`, `_update`, `_update60`, or `_draw` is bound as a local, table field/method, or otherwise not a top-level global function/variable, so the engine cannot call it. |
| `must-use-call` | Expression-statement call to an unshadowed catalog function marked `mustUse: true` in manifest metadata; return value discarded. Skip catalog entries with side effects (e.g. RNG/state mutation) unless explicitly marked safe. |
| `unused-local` | Local/loop variable with no read reference (write-only or never used); skip names matching `ignorePattern`; closures count as reads. Hint; quick fix renames the binding and all its in-scope references to `_name` when conflict-free. |
| `unused-parameter` | Function/method parameter never read; skip `...`, `ignorePattern`, and `self` when `allowUnusedSelf` is true. Hint; same binding+references rename fix when safe. |
| `shadowed-local` | Inner local/parameter hides an outer local/parameter; skip names matching `ignorePattern` and `...`. Hint. |

PICO-8 shorthand constructs are parsed and respected everywhere: a
condition-parenthesized shorthand `if`/`while` is not “unnecessary
parentheses”, its line-bounded body is not a multi-statement line, and its
empty body is not an empty standard block.

### 4.3 Strict-only rules

Default severity `hint` unless noted.

| Code | Behavior and exceptions |
|---|---|
| `unscoped-global-write` | Flags writes to globals without a local/annotation/known declaration (including accidental assignments); globals are idiomatic in PICO-8, hence strict-only. Callbacks exempt; names matching `ignorePattern` (default `^_`) exempt. Warning. |
| `misspelled-global` | Read/write of an unknown global within edit distance 1 of an in-scope symbol, catalog entry, callback, or other used global in the unit; length threshold avoids tiny names. Hint. |
| `shadowed-builtin` | Local/parameter/global binding shadows a catalog API or constant; curated exemption table for names commonly used as variables in PICO-8; fixture-tested. |
| `callback-typo` | Top-level global function name close to `_init`/`_update`/`_update60`/`_draw` but not equal; hint with suggested callback name. |
| `self-comparison` | Simple variable compared with itself (`x == x`/`x ~= x`); only side-effect-free simple identifiers. |
| `constant-condition` | Literal conditions in standard/shorthand `if`/`elseif`/`while`/`repeat` (`if true`, `if false`, `while false`, `repeat until true/false`); `while true` is exempt as an intentional game loop. |
| `cyclomatic-complexity` | Per-function decision complexity over standard and shorthand branches/loops/boolean operators; report when `maximumComplexity` exceeded. |
| `parenthese-conditions` | Redundant outer parentheses around standard-form conditions (`if (x) then`, `while (x) do`, `repeat until (x)`); never PICO-8 shorthand conditions; no fix in Phase 10 to avoid formatter-style overlap. |
| `multiple-statements` | More than one statement on one physical line in standard blocks; PICO-8 shorthand/`?` lines always exempt; `oneLineIf` controls standard one-line `if`. |
| `mixed-table` | Table constructor mixes positional array entries and keyed fields; strict/opt-in because compact PICO-8 tables often do this intentionally. |
| `unnecessary-string-escape` | Short string escapes the non-delimiter quote (`\"` in single-quoted or `\'` in double-quoted); invalid escapes are syntax errors already; preserve P8SCII/long-string escapes. |
| Existing `deprecated` | Strict preset changes the default from off to warning for `@deprecated`/catalog-deprecated uses; explicit severity config still wins. |

### 4.4 Token-saving rules (recommended, `hint` default)

All token-saving diagnostics and quick-fix titles include the exact token
delta computed with `internal/counting` (never a hard-coded estimate). All
required fixes strictly reduce token count and are budget-checked/verified;
if a guard or verification fails, the diagnostic may remain but no quick fix
is offered. They are quick-fixable in editors, included in auto-fix on save,
and reported in `check`.

| Code | Behavior and quick fix |
|---|---|
| `compound-assignment` | Simple local/global variable target: `x = x op expr` → `x op= expr` for PICO-8 compound operators supported by the dialect; no change for non-commutative `expr op x`, complex lvalues, comments, or unsupported ops. Exact delta reported. |
| `list-append-idiom` | Statement `t[#t+1] = v` → `add(t, v)` when `t` is a simple variable and `add` resolves to the unshadowed PICO-8 builtin; statement form only, no comments/loss of evaluation order; exact delta reported. |
| `print-shorthand` | Standalone statement-line `print(...)` resolving to the unshadowed catalog builtin, with no trailing comment/other statement: `print(args)` → `?args`; no fix across shorthand/line boundaries or when `?` would capture following code; exact delta reported. |
| `unfolded-sign-literal` | Unary `-` or `~` separated from an immediately following numeric literal by whitespace/newline (no comment/directive), which loses PICO-8 sign folding. Quick fix removes removable trivia to restore adjacency; exact delta reported. |
| `call-sugar-parens` | Single string-literal or table-constructor argument call with parentheses removable under Phase 9 §6.3 guards (including method calls): `f("x")` → `f "x"`, `f({...})` → `f {...}` using formatter's omitted-sugar spacing. Suppressed when effective `formatter.callParentheses` would re-parenthesize that call form (§6); exact delta reported. |

Non-token-saving quick fixes: `almost-swapped` (also reports its token delta),
`type-check-inside-call` (token-neutral), `suspicious-reverse-loop` (may add
one token; reported and budget-checked), and `unused-*` underscore prefix
(token-neutral). Auto-fix-on-save includes the token-saving rules and the
safe correctness fixes (`almost-swapped`, `type-check-inside-call`,
`suspicious-reverse-loop`); `unused-*` quick fixes are manual-only because
renaming/suppressing is a style decision. All other rules in §4.2–§4.3 are
diagnostic-only.

### 4.5 Already covered or explicitly not lint rules

`undefined-global`, `missing-parameter`, `redundant-parameter`,
`param-type-mismatch`, `return-type-mismatch`, `assign-type-mismatch`,
`operator-type-mismatch`, `not-callable`, `not-indexable`, `unknown-field`,
`cast-type-mismatch`, `type-declaration-conflict`, and
`malformed-annotation` remain type diagnostics with existing defaults.
`deprecated` remains the existing code. The linter must not emit duplicate
diagnostics for these conditions. `number-literal` fixed-point range/precision
and token-hotspot/compressed-size suggestions are deferred (§13).

## 5. Catalog metadata

Add optional `mustUse` boolean (default `false`) to catalog manifest entries
and validation, with curated PICO-8 0.2.7 entries that are pure result-only
functions whose ignored return is clearly a bug. Do not mark functions with
side effects, state advancement, or useful discard patterns. Catalog tests
validate schema/required docs/entries and `must-use-call` fixtures; `hover`
and existing catalog behavior are otherwise unchanged. `Deprecated` is
already supported and drives the existing `deprecated` diagnostic.

## 6. Token-saving and Phase 9 formatter conflict resolution

### 6.1 Conflicts identified

1. **Call parentheses:** Phase 9 default `formatter.callParentheses = always`
   converts `f "x"`/`f {...}` to `f("x")`/`f({...})`, adding one opening-
   parenthesis token each. A lint rule suggesting the reverse would
   oscillate with format-on-save.
2. **Unary sign folding:** Phase 9 spacing normalizes same-line `- 3` to
   `-3`, but layout/wrapping could insert whitespace/newline between unary
   `-`/`~` and a numeric literal, adding one token (recorded as a Phase 9
   §12 follow-up). Verification's canonical AST comparison does not detect
   this token-count change.
3. **Priority direction:** the project prefers token saving where possible,
   while keeping formatter output deterministic, idempotent, and respecting
   explicit user configuration.

### 6.2 Options considered

- **Option A — formatter wins:** keep Phase 9 defaults (`callParentheses =
  always`), drop conflicting token-saving lint rules. Simple, but
  format-on-save increases tokens, contradicting the token-saving priority.
- **Option B — linter wins:** keep formatter defaults and always offer lint
  quick fixes; formatter must ignore them or be disabled. Rejected: explicit
  formatter config and format-on-save can immediately undo quick fixes.
- **Option C — shared single-ownership policy (recommended):** formatter
  defaults become token-minimizing for syntax-only transformations it owns;
  formatter performs call-sugar omission by default and guarantees unary
  sign/literal folding; linter owns semantic rewrites formatter does not
  perform; conflicting lint rules are gated by effective formatter policy.
- **Option D — budget-aware formatter switching:** formatter dynamically
  switches to token-saving modes only near the limit. Rejected: output would
  depend on cart size/state, breaking predictability and making config/tests
  brittle; budget refusal already protects limits.

### 6.3 Recommended resolution (Option C, normative)

- **Call parentheses:** change Phase 9 default
  `formatter.callParentheses` from `always` to `none` (schema, config
  defaults, docs, Neovim/VS Code defaults, and Phase 9 tests updated). All
  five modes remain; `none` omits parentheses for both single string/table
  call sugar with all Phase 9 §6.3 guard cases. `input` remains available for
  token-neutral style preservation; explicit `always`/partial modes remain
  opt-outs. Explicit token-increasing modes are allowed subject to existing
  formatter budget refusal.
- **Unary sign/literal adjacency:** in the formatter, unary `-`/`~` plus an
  immediately following numeric literal is an atomic unbreakable unit: never
  insert spaces/newlines/trivia between them; remove removable
  whitespace/newlines between unary sign and numeric literal when
  grammar-safe and no comment/directive blocks it; layout/tables/calls/
  conditions/line wrapping must keep the pair together. This can only
  decrease or preserve token count; update Phase 9 verification/budget notes
  and fixtures accordingly and close the §12 follow-up.
- **Linter ownership:** semantic token-saving rewrites stay in lint:
  `compound-assignment`, `list-append-idiom`, `print-shorthand`, plus future
  probe-gated idioms. Formatter must never rewrite these constructs.
- **Conflict gating:** `call-sugar-parens` diagnostics/fixes are emitted only
  when effective `formatter.callParentheses` omits or preserves that call
  form: `none` (both forms), `noSingleString` (string only),
  `noSingleTable` (table only), `input` (both, because authored omission is
  preserved). Suppress the rule for forms that `always` or the opposite
  partial mode would re-parenthesize. Implement this decision through one
  shared policy helper used by formatter-option resolution and lint tests.
  `unfolded-sign-literal` and the formatter normalize in the same direction,
  so both may run without oscillation.
- **Round-trip property:** applying a lint quick fix and then formatting, or
  formatting and then linting, must not reintroduce the fixed diagnostic or
  change the token count back upward. Tests cover the formatter option matrix
  against string/table call forms and sign/literal wrapping.
- **Default formatting remains verified/idempotent:** all Phase 9
  verification, safety, cart-boundary, and budget refusal guarantees remain;
  token reductions from the new defaults are accepted by verification.

## 7. LSP diagnostics and quick fixes

- Lint diagnostics are included in normal `textDocument/publishDiagnostics`
  with existing position encoding, origin mapping, severity overrides, and
  suppression handling. No new LSP provider or custom protocol is required;
  `codeActionProvider.codeActionKinds` includes `quickfix` and
  `source.fixAll.picolsp`.
- `textDocument/codeAction` returns lint quick fixes for matching current
  lint diagnostics (context diagnostics or range-selected diagnostics, same
  matching rules as Phase 6), alongside existing suppress/typo/malformed
  actions. Actions are direct `WorkspaceEdit` responses, `kind: quickfix`,
  with `diagnostics: [selected]`; deterministic preferred flag for safe,
  uniquely determined fixes; suppression actions are not preferred.
- Quick-fix invariants:
  - edits target only code regions in the origin document (cart tab,
    standalone or included `.lua`), never headers, section delimiters,
    `#include` lines, `-->8` markers, non-code sections, or multi-line token
    interiors;
  - preserve line endings, BOM, final-newline state, and non-code bytes;
  - hypothetical edit is reassembled/reparsed and must introduce no new
    syntax/lex errors and not change existing error spans; rule-specific
    semantic guards and Phase 9 call-sugar guards apply;
  - token/character counts are recomputed for the complete affected unit;
    token-saving fixes must strictly reduce tokens; any fix that would newly
    exceed either PICO-8 limit from an in-limit unit is not offered;
  - direct edits must be non-empty and non-overlapping; if verification
    fails, omit the action and leave the diagnostic in place;
  - reanalysis after applying resolves the diagnostic without introducing
    duplicate/cascade diagnostics from the same rule.
- Suppress quick fix works for every lint code via the existing
  `---@diagnostic` mechanism; no lint-specific ignore comments are added.
- Lint diagnostics with no safe edit still appear in the editor's diagnostic
  list and quick-fix menu only for suppression; do not invent risky fixes.

### 7.1 Document-wide auto-fix (`source.fixAll.picolsp`)

- The server advertises `codeActionProvider.codeActionKinds` including
  `quickfix` and `source.fixAll.picolsp`. A `textDocument/codeAction` request
  whose `context.only` explicitly includes `source.fixAll` or
  `source.fixAll.picolsp` returns one document-scoped source action when at
  least one auto-fixable lint diagnostic exists for the requested origin
  document:
  - title `Fix all auto-fixable lint issues` plus deterministic counts and
    aggregate token delta (for example `(2 fixes, saves 3 tokens)`);
  - `kind: source.fixAll.picolsp`, direct `WorkspaceEdit` response (no lazy
    resolve), no `diagnostics` array, not preferred;
  - edits are confined to the requested origin document (including all tabs
    of that cart when the requested document is `.p8`; included `.lua`
    documents are fixed when that origin document is requested/saved, not
    from a parent cart request). Never edit other files or non-code bytes.
- Source fix-all includes only rules marked safe `autoFixable` in rule
  metadata: the §4.4 token-saving rules plus `almost-swapped`,
  `type-check-inside-call`, and `suspicious-reverse-loop`. `unused-*`
  underscore prefixes and suppression actions are manual-only quick fixes and
  are excluded. Only diagnostics emitted under effective config/severity and
  conflict gating participate.
- Fix-all planning uses the same per-fix guards/verification as §7 quick
  fixes and is deterministic: collect current auto-fixable diagnostics for
  the document, sort by span then code, plan checks, skip overlapping later
  checks deterministically (they remain for a later save), apply the combined
  hypothetical edit, and verify parse/error preservation, rule guards,
  formatter conflict policy, cart/non-code/line-ending invariants, and
  token/character counts on the affected unit.
- Token-saving/neutral fixes are preferred when resolving conflicts. Combined
  edits must not newly exceed either PICO-8 limit from an in-limit unit;
  token-increasing correctness fixes are included only when the combined
  result remains within limits. If combined verification fails, drop later
  edits deterministically (preferring to retain token-saving/neutral fixes)
  until the subset verifies; if none verifies, return no source action.
- Reapplying the action after applying reaches a fixed point with no
  duplicate/cascade diagnostics from the same rules; quick-fix and
  source-fix-all responses are both valid under the same snapshot/config.

## 8. CLI behavior

`picolsp check` includes enabled lint diagnostics in human and `--json`
output using the existing diagnostic JSON fields (`code`, `severity`,
`message`, `uri`, `start`, `end`, optional `relatedInformation`). Token
saving messages include the exact delta. Config resolution/validation matches
existing `check` rules (workspace-root `.picolsp.json` discovery; editor
settings do not apply). Meta stubs are skipped by lint. Exit status stays:
`0` when no error-severity diagnostics/I/O/usage error, `1` otherwise;
lint warnings/hints do not fail unless configured as `error`; suppressed/off
diagnostics are omitted. `picolsp tokens`, `format`, and server flags are
unchanged except formatter token-saving default behavior from Phase 9 updates.
No `picolsp lint` command or `check --fix` in Phase 10.

## 9. Editor plugin integration and auto-fix on save

Both owned plugins remain thin LSP adapters using built-in editor quick-fix
and save surfaces; no lint logic is duplicated in Lua or TypeScript, and no
new default keymaps are added. The formatter stays pure: auto-fix on save is
composed from the standard `source.fixAll.picolsp` code action plus document
formatting, not by mixing semantic lint rewrites into
`textDocument/formatting`.

### 9.1 Unified save pipeline

- When both auto-fix and formatting are enabled for a save, the intended
  pipeline is: (1) request/apply `source.fixAll.picolsp` edits for the
  document, (2) request/apply `textDocument/formatting` for the updated
  document, (3) write. Neovim's save hook must ensure the formatting request
  observes the applied lint-fix edits (buffer edits applied and client
  `didChange` synchronization complete before formatting is requested).
  Newly inserted lint-fix code is therefore formatted before writing;
  save-order-independent round-trip/commutation tests cover editors whose
  built-in save participants use a different order.
- If either step fails (LSP error/`RequestFailed`, timeout, malformed
  response, or edit application failure), the write is aborted with no file
  write and an error notification where the plugin controls the save hook;
  buffer changes already applied remain in the buffer (never on disk).
  No-op saves (no source action / no diff / no formatting changes) still
  write normally.
- Lint auto-fix runs only when the effective lint config emits auto-fixable
  diagnostics and the user has save-time fixing enabled; `lint.preset = off`
  or no fixable diagnostics yields no source action and no buffer change.
  Suppression and manual-only fixes (`unused-*`) are never applied on save.

- **Neovim:**
  - Add setup option `fix_on_save` (boolean, default `true`), alongside the
    existing `format_on_save` (default `true`). Invalid values error from
    `config.resolve`; disabling one leaves the other active; if both are
    `false` no save hook is installed.
  - Extend the existing abortable save hook to run the §9.1 pipeline on
    attached buffers: when `fix_on_save` is true, synchronously request
    `textDocument/codeAction` with
    `context.only = { "source.fixAll.picolsp" }` for the document and apply
    the returned `WorkspaceEdit` to the buffer before requesting formatting;
    when `format_on_save` is true, format as Phase 9 §7.3 specifies; then
    perform the write preserving normal `:w`/`:w!` behavior. Failures in
    either request/application abort the write and show an error notification.
  - Lint diagnostics flow through Neovim's built-in diagnostic display; quick
    fixes are requested with standard `vim.lsp.buf.code_action()` (and
    LazyVim's default quick-fix mapping). `settings.lint` passes through the
    existing arbitrary `settings` table; document `lint.preset` (default
    `recommended`), `fix_on_save`/`format_on_save`, `lint.options`, and
    quick-fix usage in the plugin README.
  - Headless integration coverage with a real server: default save applies a
    token-saving auto-fix and formats the result; `fix_on_save=false`,
    `format_on_save=false`, both false, no-op saves, and failure abort paths;
    `settings.lint` pass-through; manual quick-fix apply and suppression;
    verify buffer/token changes and unchanged non-code cart bytes.
- **VS Code:**
  - Expose all `lint.preset` (default `recommended`), `lint.options`, and new
    `diagnostics.severities` codes in `package.json` configuration schema,
    `settings.ts` types/defaults/validation/mapping and
    `readServerSettingsOverrides` (only explicitly configured lint keys
    contribute so `.picolsp.json` precedence holds). Settings changes refresh
    through normal config flow.
  - Lint diagnostics/code actions use the standard language client and
    built-in Quick Fix UI (`editor.action.quickFix`/lightbulb/`Ctrl+.`). For
    auto-fix on save, the extension contributes language-scoped
    `configurationDefaults` enabling
    `editor.codeActionsOnSave: { "source.fixAll.picolsp": "explicit" }` for
    `[pico8]` and `[pico8-lua]` by default; users can override or disable it
    in a language-scoped `[pico8]`/`[pico8-lua]` block (for example
    `"source.fixAll.picolsp": "never"`), and the generic `source.fixAll`
    filter also works. `editor.formatOnSave` remains opt-in via documented VS
    Code settings. No extension-owned save listener or custom lint command is
    added; built-in save participant ordering is covered by
    round-trip/commutation guarantees and extension-host smoke coverage.
  - Add unit tests for defaults/validation/mapping/override behavior and
    extension-host smoke coverage that verifies the contributed
    language-scoped `editor.codeActionsOnSave` default
    (`source.fixAll.picolsp`), its user override/disable path, receives lint
    diagnostics, saves a cart with auto-fixable issues, verifies both
    token-saving fix and formatting were applied, verifies manual quick-fix
    and suppress action paths, and checks non-code bytes are unchanged.
  - Update extension README settings table, quick-fix, and save-time
    auto-fix/formatting workflow docs.
- Both plugins' tests/docs must demonstrate at least one token-saving quick
  fix end-to-end, save-time auto-fix plus formatting, and a suppress quick
  fix, and verify no non-code cart bytes are changed.

## 10. Verification, tests, benchmarks, and docs

- **Fixtures:** new `testdata/lint/` corpus for every rule (positive/negative/
  false-positive cases, PICO-8 shorthand/compound/memory/`//`/long-string/
  string/table call sugar, malformed/incomplete code, suppression directives,
  shared includes/tabs/carts, repeated includes, source-map origin spans,
  quick-fix edits with token/char deltas and invariants, config options).
  Golden diagnostics include code/severity/message/span/fix availability.
- **Rule tests:** ported selene behavior table adapted to PICO-8; explicit
  non-port/regression tests for `_G`, `NaN`/division-by-zero, `table.clone`,
  `parenthese_conditions` shorthand, multiple statements/`?`, mixed tables,
  callback/global idioms; `and-or-fallback` type cases; unused/shadowing
  scope/closure/shared-export cases; `must-use-call` catalog metadata;
  token-saving guards and conflict-gating matrix vs all `formatter.
  callParentheses` values.
- **Quick-fix and auto-fix tests:** LSP codeAction matching/preferred flags,
  suppression combination, origin/include edits, reparse/error-preservation,
  budget boundary (token-saving and token-increasing correctness fix), no
  edits on malformed/unsafe cases, post-apply reanalysis; source fix-all
  filter matching (`source.fixAll`/`source.fixAll.picolsp`), auto-fixable
  subset, overlap/budget/verification fallback order, document scoping,
  no-op/fixed-point behavior, manual-only exclusions; round-trip formatter ↔
  lint property tests in both orders; fuzzed lint/quick-fix/auto-fix input
  never panics and never returns an unverified edit.
- **Save-pipeline tests:** Neovim `fix_on_save` default-on with
  `format_on_save`, independent toggles, no-op save, error abort/no file
  write, and real-server save applying both token-saving fix and formatting;
  VS Code extension-host save with the contributed language-scoped
  `editor.codeActionsOnSave` default (`source.fixAll.picolsp`), its
  override/disable path, plus `editor.formatOnSave`, manual quick-fix/suppress
  paths, and non-code byte preservation; round-trip/commutation tests for
  save participant ordering.
- **Formatter updates:** update Phase 9 default/fixtures/tests for
  `callParentheses = none`; add unary sign/literal unbreakable and
  whitespace/newline normalization tests (including wrapping/tables/calls/
  comments/long expressions); update Phase 9 spec/config/schema/docs/editor
  defaults; add round-trip tests with lint fixes; confirm idempotence and
  verification/budget behavior.
- **CLI/LSP/config tests:** `check` human/JSON lint diagnostics and exit
  codes; config precedence/validation/unknown keys/options/severity
  overrides/preset expansion; suppression directives; schema contract;
  VS Code/Neovim settings pass-through; diagnostics on included origins.
- **Benchmarks:** max-size cart/workspace with default `recommended` and
  `strict` enabled; quick-fix/source-fix-all planning on large units; no
  regression when lint is `off` (rules skipped). Update Phase 8 baselines/
  gates as needed.
- **Docs/attribution:** add `docs/specs/linting.md` (stable rule catalog,
  codes, options, examples) on implementation; update `CONFIGURATION.md`,
  config spec/schema, `CLI.md`, `README.md`, `TROUBLESHOOTING.md`,
  `CHANGELOG.md`, `AGENTS.md`, `BACKLOG.md`, Phase 9 cross-references; add
  selene-inspired acknowledgment and parity table, no selene code/fixtures
  copied.

## 11. Implementation work packages

1. **Lint core and framework:** `internal/lint` engine/registry, rule
   metadata/options, CST/scope/type helpers, incomplete-code guards,
   diagnostic/source-map integration, fixture harness.
2. **Rule catalog:** ported/adapted selene rules, PICO-8 callback/type-aware
   rules, strict rules, token-saving rules; `mustUse` catalog metadata;
   rule/false-positive fixtures and docs.
3. **Token/formatter conflict resolution:** default `callParentheses = none`,
   unary sign/literal atomic formatter invariant, shared conflict-policy
   helper, Phase 9 fixture/test/docs updates, round-trip tests.
4. **Quick fixes, auto-fix, and LSP:** fix planner/verifier, token delta
   computation, code-action matching/preferred/suppress integration,
   included-origin edits, malformed/budget guards, document-scoped
   `source.fixAll.picolsp` combined-fix planning/fallback and capability
   advertising.
5. **Config/CLI:** `internal/config` lint section/options/severity codes,
   schema updates, `picolsp check` human/JSON/exit integration, validation
   warnings.
6. **Editor integration:** Neovim `fix_on_save` default-on unified save
   pipeline + settings pass-through/quick-fix/save integration tests/docs;
   VS Code config schema/settings/mapping/override tests, language-scoped
   `configurationDefaults` for `source.fixAll.picolsp` plus override docs,
   extension-host quick-fix/source-fix/format-on-save smoke; quick-fix and
   save-time workflow docs.
7. **Verification closeout:** fuzz/benchmark updates, CLI/LSP/config/editor
   tests, `linting.md`/all docs/attribution/backlog updates.

## 12. Exit criteria

- `lint.preset` defaults to `recommended`; `off`/`recommended`/`strict`, all
  rule codes, options, severity overrides, suppression directives, and
  schema/config validation are implemented and documented.
- Every required rule in §4 has golden positive/negative/false-positive
  fixtures, PICO-8 shorthand/cart/include behavior, and incomplete-code
  safety; selene parity/dispositions and attribution are recorded; no selene
  code/fixtures copied.
- Safe lint quick fixes and document-scoped `source.fixAll.picolsp` work
  through standard LSP `textDocument/codeAction` in both editors, preserve
  non-code/cart/line-ending invariants, are verified, report exact token
  deltas, and never introduce new errors or oscillation; suppression works
  for all lint codes.
- Auto-fix on save is implemented end-to-end: Neovim `fix_on_save` (default
  true) runs source fix-all then formatting in the abortable save hook; VS
  Code contributes a language-scoped `editor.codeActionsOnSave` default
  (`source.fixAll.picolsp`) and documents/tests it with `editor.formatOnSave`;
  save-time fix + format round-trips are verified with no non-code byte
  changes.
- Token-saving conflict resolution is implemented per §6: formatter default
  `callParentheses = none`, unary sign/literal atomic/unbreakable behavior,
  conflict-gated `call-sugar-parens`, updated Phase 9 config/tests/docs, and
  passing round-trip/property tests.
- `picolsp check` reports enabled lint diagnostics in human and JSON modes
  with correct exit codes; editor settings pass-through and quick-fix paths
  are covered by unit/integration/headless tests; benchmarks/fuzz gates pass;
  docs/config/CLI/README/CHANGELOG/AGENTS/BACKLOG are updated.

## 13. Deferred and follow-up candidates

- **Probe-gated PICO-8 rules:** fixed-point numeric literal range/precision
  diagnostics, `floor-division-idiom` (`flr(a/b)` → `a \ b`),
  `memory-operator-idiom` (`peek`/`peek2`/`peek4` → `@`/`%`/`$`), and
  `all-loop` idiom suggestions require PICO-8 0.2.7 oracle/probe verification
  and fixture rows before enabling. Do not ship guessed semantics.
- **Token optimization analytics:** per-function/tab token hotspots and
  read-only reports (backlog item 3), compressed-size feedback (backlog item
  1), and compressed-budget suggestions remain future work.
- **CLI/selection fixes:** `picolsp check --fix`, cross-document source
  fixes, and selection/range-wide quick fixes.
- **Selene compatibility imports:** `selene.toml`/custom standard-library
  migration tooling; not planned; map concepts to `.picolsp.json`/catalog.
- **Additional PICO-8 checks:** any new rule whose semantics require probes
  or new type-flow analysis (e.g. more `and`/`or`/nil-flow patterns).

## Change log

- 2026-12-24: Initial Phase 10 spec: linter with selene-derived rule catalog
  and PICO-8 additions, quick fixes, CLI/editor integration, and token-saving
  conflict resolution with Phase 9 (default call parentheses `none`, unary
  sign/literal atomic invariant, conflict gating).
- 2026-12-24: Implemented Phase 10: all rules/quick fixes, config/schema,
  CLI/LSP integration, formatter conflict resolution, editor save pipeline,
  tests, and docs (`docs/specs/linting.md`).
- 2026-12-24: Set default preset to `recommended`; added standard
  `source.fixAll.picolsp` document auto-fix and save-pipeline integration
  (Neovim default-on `fix_on_save` with `format_on_save`; VS Code built-in
  `editor.codeActionsOnSave` + `editor.formatOnSave`).
- 2026-12-24: Recorded post-review decisions: keep the broad pure
  result-only `mustUse` catalog allowlist (excluding stateful/side-effecting
  APIs); keep `suspicious-reverse-loop` in save-time auto-fix after
  token-saving/neutral fixes; have the VS Code extension contribute
  language-scoped `editor.codeActionsOnSave` defaults enabling
  `source.fixAll.picolsp` (`"explicit"`) for `[pico8]`/`[pico8-lua]`
  (overridable/disableable in a matching language-scoped settings block).
