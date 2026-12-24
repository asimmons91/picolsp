# Linting Specification

**Status:** Stable (Phase 10 implemented)
**Target PICO-8 version:** 0.2.7
**Related docs:** [PHASE_10.md](PHASE_10.md), [config.md](config.md),
[counting.md](counting.md), [types.md](types.md),
[formatting.md](formatting.md), [selene](https://github.com/Kampfkarren/selene)
(reference only)

## Overview

PicoLSP includes a PICO-8-aware linter over the assembled flat program. It
uses the existing lossless CST, scope/symbol facts, type checker, embedded
API catalog, exact counters, and Phase 2 source maps. Lint diagnostics are
advisory (`warning`/`hint` by default) and are integrated into standard LSP
diagnostics/code actions, `picolsp check`, and the Neovim/VS Code plugins.

The default preset is `recommended`; set `lint.preset` to `off` to disable
lint rules or `strict` for stricter scope/style/complexity checks. Existing
syntax, budget, and type diagnostics keep their defaults.

## Configuration

```json
{
  "lint": {
    "preset": "recommended",
    "options": {
      "empty-if": { "commentsCount": false },
      "empty-loop": { "commentsCount": false },
      "shadowed-local": { "ignorePattern": "^_" },
      "unused-local": { "ignorePattern": "^_" },
      "unused-parameter": { "ignorePattern": "^_", "allowUnusedSelf": true },
      "unscoped-global-write": { "ignorePattern": "^_" },
      "cyclomatic-complexity": { "maximumComplexity": 40 },
      "multiple-statements": { "oneLineIf": "breakReturnOnly" }
    }
  },
  "diagnostics": {
    "severities": {
      "unused-local": "warning",
      "compound-assignment": "off"
    }
  }
}
```

| Key | Values | Default |
|---|---|---|
| `lint.preset` | `off`, `recommended`, `strict` | `recommended` |
| `lint.options.empty-if.commentsCount` | boolean | `false` |
| `lint.options.empty-loop.commentsCount` | boolean | `false` |
| `lint.options.shadowed-local.ignorePattern` | RE2 regexp | `^_` |
| `lint.options.unused-local.ignorePattern` | RE2 regexp | `^_` |
| `lint.options.unused-parameter.ignorePattern` | RE2 regexp | `^_` |
| `lint.options.unused-parameter.allowUnusedSelf` | boolean | `true` |
| `lint.options.unscoped-global-write.ignorePattern` | RE2 regexp | `^_` |
| `lint.options.cyclomatic-complexity.maximumComplexity` | integer 1–1000 | `40` |
| `lint.options.multiple-statements.oneLineIf` | `breakReturnOnly`, `allow`, `deny` | `breakReturnOnly` |

Invalid values/unknown keys warn and fall back per key. Preset defaults are
overridden by explicit entries in `diagnostics.severities` (`off` disables;
non-`off` can enable a rule outside the preset). `strict` also enables the
existing `deprecated` type diagnostic at warning severity unless overridden.
Unknown diagnostic codes remain ignored. Directives
`---@diagnostic disable|enable|disable-next-line|disable-line` (including
`all`) suppress lint codes; syntax/budget/cart diagnostics remain unaffected.

## Quick fixes and auto-fix on save

Rules marked Fixable return direct LSP `WorkspaceEdit` quick fixes
(`kind: quickfix`, no lazy resolve) through `textDocument/codeAction`.
Edits are confined to Lua code regions, origin-mapped, verified by reparse
and budget checks, and never change non-code cart bytes or line endings.
Token-saving rules/titles include the exact token delta computed with the
counter (for example `saves 2 tokens`).

A document-scoped `source.fixAll.picolsp` action applies all safe
auto-fixable lint edits in one verified edit; filters `source.fixAll` and
`source.fixAll.picolsp` are accepted. Auto-fixable rules are the token-saving
rules plus `almost-swapped`, `type-check-inside-call`, and
`suspicious-reverse-loop`; `unused-*` underscore prefixes and suppression are
manual-only quick fixes. `suspicious-reverse-loop` remains auto-fixable even
though adding `, -1` can cost one token; fix-all applies token-saving/neutral
fixes first and includes it when the combined edit verifies and stays within
budget.

- **Neovim:** `fix_on_save` defaults to `true` alongside `format_on_save`.
  The abortable save hook requests `source.fixAll.picolsp`, applies edits,
  synchronizes the document, requests formatting, then writes. Failures abort
  the write and notify an error.
- **VS Code:** the extension contributes language-scoped
  `configurationDefaults` enabling built-in
  `"editor.codeActionsOnSave": { "source.fixAll.picolsp": "explicit" }` for
  `[pico8]`/`[pico8-lua]` by default; users can override or disable it in a
  language-scoped `[pico8]`/`[pico8-lua]` block (for example
  `"source.fixAll.picolsp": "never"`) alongside `editor.formatOnSave`.
  Documented in the extension README and tested by extension-host smoke
  tests. No extension-owned save listener is added.

## Rule catalog

### Recommended rules

| Code | Default | Fix | Description |
|---|---|---|---|
| `almost-swapped` | warning | yes, auto | Adjacent `a = b; b = a` simple assignments; fix swaps with `a, b = b, a`. |
| `duplicate-keys` | warning | no | Duplicate static keys in one table constructor (including positional/explicit numeric collisions). |
| `constant-table-comparison` | warning | no | `==`/`~=` with a direct table constructor operand. |
| `if-same-then-else` | warning | no | Identical token-normalized bodies across if branches. |
| `ifs-same-cond` | warning | no | Duplicate side-effect-free conditions in one if chain. |
| `type-check-inside-call` | warning | yes, auto | `type(expr == "name")` / `~=`; fix moves comparison outside `type()`. |
| `suspicious-reverse-loop` | warning | yes, auto | Numeric `for` counting toward literal `1` without a negative step; fix adds `, -1` (may add one token). |
| `unbalanced-assignments` | warning | no | RHS/LHS count mismatch, skipping single call/vararg RHS and trailing `nil`. |
| `unreachable-code` | warning | no | Statements after unconditional `return`/`break`/`goto` until a label. |
| `same-scope-redeclaration` | warning | no | Repeated `local` name in the same block. |
| `and-or-fallback` | warning | no | `a and value or fallback` where `value` may be `false`/`nil` (silent for any/unknown). |
| `empty-if` | warning | no | Empty standard `if`/`elseif`/`else` branch; PICO-8 shorthand empty bodies exempt. |
| `empty-loop` | warning | no | Empty standard `while`/`repeat`/numeric/generic `for` body; shorthand exempt. |
| `conflicting-callbacks` | warning | no | Both `_update` and `_update60` defined as global functions. |
| `non-global-callback` | warning | no | Callback defined local/table/method instead of a top-level global. |
| `must-use-call` | warning | no | Statement call discards the result of a catalog `mustUse` pure function (e.g. `btn(0)`). Catalog metadata covers pure result-only query/math/string/table APIs; stateful/side-effecting APIs (`rnd`, `srand`, `printh`, ...) are excluded. |
| `unused-local` | hint | yes, manual | Local/loop variable never read; fix renames binding and in-scope references to `_name`. |
| `unused-parameter` | hint | yes, manual | Parameter never read (`self` allowed by default); same rename fix. |
| `shadowed-local` | hint | no | Inner local/parameter hides an outer local/parameter. |
| `compound-assignment` | hint | yes, auto | `x = x op expr` → `x op= expr` for supported PICO-8 compound operators and simple variables. |
| `list-append-idiom` | hint | yes, auto | Statement `t[#t+1] = v` → `add(t, v)` when `add` is unshadowed. |
| `print-shorthand` | hint | yes, auto | Standalone `print(args)` line → `?args` when `print` is unshadowed and line-safe. |
| `unfolded-sign-literal` | hint | yes, auto | Whitespace/newline between unary `-`/`~` and a numeric literal breaks PICO-8 sign folding. |
| `call-sugar-parens` | hint | yes, auto | Single string/table call argument can omit parentheses; gated by `formatter.callParentheses`. |

PICO-8 shorthand constructs are respected throughout: shorthand `if`/`while`
conditions are never “unnecessary parentheses”, shorthand lines are never
multi-statement or empty-if/loop findings, and `?` lines are exempt from
multiple-statement checks.

### Strict-only rules

| Code | Default | Description |
|---|---|---|
| `unscoped-global-write` | warning | Assignment to a global without local declaration; callbacks and `ignorePattern` exempt (globals are idiomatic, hence strict-only). |
| `misspelled-global` | hint | Unknown global identifier edit-distance 1 from a known symbol/catalog name. |
| `shadowed-builtin` | hint | Local/parameter/global binding shadows a catalog API/constant (curated exemptions include `t`, `ls`, `self`; callbacks exempt). |
| `callback-typo` | hint | Top-level global function close to a callback name (e.g. `_updat`). |
| `self-comparison` | hint | Simple variable compared with itself (`x == x`/`~=`). |
| `constant-condition` | hint | Literal conditions in if/while/repeat; `while true` exempt as an intentional loop. |
| `cyclomatic-complexity` | hint | Per-function complexity exceeds `maximumComplexity` (default 40). |
| `parenthese-conditions` | hint | Redundant outer parentheses in standard `if (x) then`/`while (x) do`/`repeat until (x)`; never shorthand. |
| `multiple-statements` | hint | Multiple statements on one line in standard blocks; shorthand and `?` lines exempt; `oneLineIf` controls standard one-line ifs. |
| `mixed-table` | hint | Table mixes positional array entries and keyed fields (strict/opt-in because compact PICO-8 tables often do this). |
| `unnecessary-string-escape` | hint | Short string escapes the non-delimiter quote (`\"` in single quotes or `\'` in double quotes). |

## Token saving and formatter interaction

The formatter defaults to token-minimizing call parentheses
(`formatter.callParentheses = none`) and treats unary `-`/`~` plus an
immediately following numeric literal as an atomic unbreakable unit,
removing removable trivia so sign folding is preserved. Explicit formatter
modes that would add parentheses opt out of the corresponding
`call-sugar-parens` suggestion via the shared
`format.CallParenthesesAllowsOmission` policy, so format and lint fixes do
not oscillate. Semantic token-saving rewrites remain lint quick fixes;
`textDocument/formatting` never applies them.

## CLI and diagnostics

`picolsp check` includes enabled lint diagnostics in human and `--json`
output (same schema fields; lint warnings/hints do not fail unless configured
as `error`). Meta stub files are not linted. No separate `picolsp lint`
command or CLI auto-fix is provided.

## Selene reference policy

Rules and design are inspired by [selene](https://github.com/Kampfkarren/selene)
(MPL-2.0). PicoLSP's implementation, fixtures, and PICO-8 adaptations are
independent; no selene code or fixtures are copied. Rules already covered by
the type/catalog layer (`undefined-global`, argument/type checks,
`deprecated`) are not duplicated as lint rules.
