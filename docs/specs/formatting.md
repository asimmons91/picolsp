# Formatting and Editor Experience Specification

**Status:** Stable (Phase 6/9/10 implemented; see [PHASE_6.md](PHASE_6.md),
[PHASE_9.md](PHASE_9.md), and [linting.md](linting.md)). The Phase 9/10
opinionated formatter and lint quick fixes supersede the Phase 6
whitespace-only formatting and quick-fix scope where they overlap.
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_6.md](PHASE_6.md),
[PHASE_4.md](PHASE_4.md), [PHASE_2.md](PHASE_2.md),
[config.md](config.md), [quirks.md](quirks.md), [PHASE_11.md](PHASE_11.md)

## Scope

Formatting, code actions/quick fixes, semantic tokens, inlay hints, and
folding ranges. The normative rules below complete the Phase 0 outline and
are exercised by the fixtures and tests listed under
[oracle evidence and fixtures](#oracle-evidence-and-fixtures).

## Decisions recorded

- **Formatting:** whitespace/indentation-only formatter; never rewrites tokens
  or comments (token count invariant); honors LSP `FormattingOptions`
  (`tabSize`, `insertSpaces`; default 2 spaces; no line wrapping); one
  opinionated spacing style; PICO-8 shorthand preserved as authored
  (`?`, single-line `if`/`while`, compound assignments, `!=`, `//`, memory
  operators, numeric literal spelling); comments/LuaCATS/blank lines/line
  structure preserved; trailing whitespace trimmed; `-->8` markers stay at
  column 0 and reset indentation; `#include` lines, header, section
  delimiters, non-code sections untouched; long string/comment lines skipped.
- **Range formatting / line endings / budget:** phase 9 semantics supersede
  the original line expansion: range formatting converts the LSP range to
  origin byte offsets and formats only complete statements fully inside it
  (partial statements, empty selections, and whitespace-only selections return
  no edits), clamps to code regions, and returns only changed non-overlapping
  edits within the range (see [PHASE_9.md](PHASE_9.md) §7.2); line endings/final
  newline/BOM preserved exactly; if an in-limit unit would exceed the character
  limit after formatting, refuse with `RequestFailed` (-32803) and clear
  message (no edits); crossing warning threshold allowed; already-over units
  allowed.
- **Code actions:** conservative diagnostic quick fixes only (`kind:
  quickfix`, direct edits, code-region-only): suppress diagnostic via
  `---@diagnostic disable-next-line: <code(s)>` (extend existing directive if
  directly above; each action writes all suppressible codes on the target
  line, sorted/deduplicated, while the title names the selected code), unique
  typo replacement for `undefined-global`/`unknown-field`
  (Damerau-Levenshtein ≤2 for length ≥4, ≤1 for length 3, unique best
  candidate), malformed-annotation line removal for annotation-only lines.
  Refactors (extract `#include`, meta stub generation, etc.) deferred.
- **Semantic tokens:** `full` + `range` (no delta initially); standard token
  types (`keyword comment string number operator function method variable
  parameter property type class enum enumMember typeParameter label macro`)
  and modifiers (`declaration defaultLibrary deprecated documentation`);
  code regions only; `#include` directive keyword/path classified `macro`/
  `string` at origin spans; doc comments `comment`+`documentation` with tags/
  type names colored under `documentation`; API catalog entries
  `defaultLibrary`; PICO-8 shorthand operators classified `keyword`/
  `operator`; multiline tokens split per line; source-map filtered.
- **Inlay hints:** type hints (after unannotated local/global/loop variable
  declarations with concrete non-`any` type; hidden when explicitly annotated)
  and parameter-name hints (single known signature, skip `self` on colon
  calls, hide when unknown/ambiguous/unavailable/already named/table-call
  syntax); config `inlayHints.types` and `inlayHints.parameterNames` (both
  default true); pure display, no edits/budget.
- **Folding ranges:** blocks (opening line to closing line − 1, kind region),
  multi-line long comments/strings (kind comment), `-->8` tabs, `.p8` cart
  sections (delimiter line to the next section/EOF as `region`, header
  unfolded; detailed line-range conventions in `PHASE_6.md` §7), standalone
  comment-only `#region`/`#endregion` markers matched per tab/code region
  (unmatched endregion ignored, unmatched region to end of tab/region).
  Per-document, line-based, stable.

## Normative rules

The detailed normative rules are in [PHASE_6.md](PHASE_6.md) §§3–7. Summary
of the final behavior:

### Formatting

- Edits replace line content only; line endings, trailing-newline state, BOM,
  and line count are preserved. Non-code cart bytes (header, version, section
  delimiters, asset sections) are never edited. `#include` lines, recognized
  `-->8` tab markers, and lines belonging to multi-line long strings/comments
  are left byte-for-byte untouched.
- Indentation uses one level per nested block, with `end`/`until`/`else`/
  `elseif` dedenting to their opener; single-line `if`/`while` shorthands do
  not open a block. Lines inside an unclosed `(`/`[`/`{` use one extra
  continuation level; a line beginning with a closing delimiter uses block
  depth. Block/operator roles come from the parser CST.
- Spacing normalizes binary/assignment/keyword operators (`x = a + b`),
  unary operators (`-x`, `~x`, `#t`, `@a`, `%a`, `$a`, `not x`), commas and
  semicolons, member/access punctuation (`.`, `:`, `::`), brackets/calls,
  tables, `?` print shorthand, and trailing comments. Comment text stays
  verbatim; blank lines become empty lines.
- A post-format token-signature check (kind + text of every non-whitespace
  token) must pass; otherwise the request fails with `RequestFailed`.
- Formatting options: `tabSize` defaults to 2 when zero/missing;
  `insertSpaces=false` emits one tab per level. Range formatting uses
  whole-statement byte-range semantics from [PHASE_9.md](PHASE_9.md) §7.2:
  only complete statements wholly inside the requested range are formatted;
  partial statements and empty/whitespace-only selections return no edits.
  Budget refusal uses the unit's actual assembled character total (all cart
  tabs/includes) and the exact message
  `formatting would exceed PICO-8 character limit: <newUsed> / <limit>`.

### Code actions

- Responses contain only quickfix `CodeAction`s with direct
  `WorkspaceEdit{changes}`, no resolve; `context.only` is checked against the
  `quickfix` kind. Diagnostics that no longer exist in the current snapshot
  produce no action.
- Suppress actions cover the 14 suppressible type/annotation codes, insert
  `<indent>---@diagnostic disable-next-line: <sorted codes><EOL>` before the
  diagnostic line using the line's ending (or dominant document ending), or
  extend an immediately preceding standalone disable-next-line directive.
  Never offered for syntax/budget/cart/include diagnostics.
- Typo replacement uses catalog globals/callbacks plus visible cart/meta
  global/function/type names for `undefined-global`, and enumerated receiver
  members (inherited/metatable fields included) for `unknown-field`.
  Comparison and distance are case-insensitive; old names shorter than 3 or
  ties are rejected. Unknown-field string keys replace only the inner key.
- Malformed-annotation cleanup removes only annotation-only lines, including
  the line ending (or the preceding line ending when the annotation is the
  final unterminated line), and never prose/mixed lines or non-code lines.

### Semantic tokens, inlay hints, and folding

- Legend order is fixed as listed above. Tokens are origin-mapped through the
  Phase 2 source map; multiline tokens split per line excluding line endings;
  include directive lines override flat lexical tokens. Doc-comment tags and
  type references carry `documentation`; generic parameters get
  `declaration` at their definition; deprecated symbols get `deprecated`;
  enum member references are `enumMember` while enum table entries remain
  table properties.
- Type hints use canonical `types.Type` display `: T` after the identifier;
  parameter hints use `name:` before positional argument starts, with
  `paddingLeft:false` and `paddingRight:true`. Overloads are shown only when
  argument types/arity identify exactly one signature; optional/vararg
  positions map positionally; colon calls skip implicit `self`. Config
  toggles `inlayHints.types` and `inlayHints.parameterNames` default `true`.
- Folding ranges are line-based and sorted by `(startLine, endLine)`. Block
  ranges end at the closing line minus one (not including closing line); long
  tokens use inclusive `S..E` with kind `comment`; tabs/sections use
  `region`; comments regions pair per tab and section boundary, with unmatched
  regions folding to the end of their tab/code region.

## Examples

Formatting (main `pico-8` shorthand and blocks):

```lua
-- before
if(x==1)then
local t={a=1}
?t.a
end
```

```lua
-- after (tabSize=2, insertSpaces=true)
if (x == 1) then
  local t = {a = 1}
  ?t.a
end
```

Quick-fix suppress/edit samples are in `testdata/code-actions/`:
`Suppress assign-type-mismatch with ---@diagnostic` inserts
`---@diagnostic disable-next-line: assign-type-mismatch` above the line;
`Replace 'prin' with 'print'` replaces only the identifier span;
`Remove malformed annotation` deletes the entire annotation line (including
its EOL).

Decoded semantic token sample (`local x = 1` → tokens with types `keyword`,
`variable`+`declaration`, `operator`, `number`) and inlay-hint/folding
goldens live under `testdata/semantic-tokens/`, `testdata/inlay-hints/`, and
`testdata/folding/`.

## Edge cases and quirks

- Line comments include their trailing spaces verbatim; code-line trailing
  whitespace outside comments is removed. A line touched by a multi-line long
  string/comment is untouched as a whole, including code before/after the
  token on that line.
- Only loader-recognized `-->8` marker lines (Phase 2 `CART-005`) reset
  indentation and stay untouched; other exact `-->8` lines are ordinary
  comment lines. Duplicate `__lua__` payloads format as code regions without
  touching delimiters; tab folds stop at section boundaries.
- A BOM on the first line is preserved (including on a blank first line or
  BOM-only file) and ignored when matching trailing doc attachments/directives;
  CRLF/LF/bare-CR endings are preserved per line.
- Formatting never creates a recognized `#include` directive from a unary `#`
  expression, nor turns a code line into a cart section delimiter or
  loader-recognized `-->8` marker (accounting for NUL truncation and bare-CR
  byte consumption, including consecutive bare CRs), and recognizes existing
  directives under the same loader normalization; it leaves that line's
  spacing/indentation safe rather than changing cart structure. Unterminated
  string/long-comment token text, including trailing spaces, is preserved as
  token bytes.
- Carts whose formatting would cross the character limit only in a parent
  including unit are refused using the parent's assembled count; unsupported
  `.p8.png`/`.p8.rom` documents are never formatted.
- `#region`/`#endregion` markers must be standalone line comments (after
  optional whitespace, case-insensitive, optional title after whitespace or
  colon); markers inside strings/long comments/non-code are ignored and never
  pair across tabs or cart sections.
- Config toggles are independent: disabling inlay hints leaves `budget.codeLens`
  and diagnostics unaffected. Shared/included `.lua` hints/tokens map to that
  origin document; cart hints/tokens stay out of header/non-code sections.
- No PICO-8 probe dependencies beyond the Phase 1/2 rule tables
  (`ID-*`, `SYN-*`, `TOK-*`, `INC-*`, `CART-*`).

## Oracle evidence and fixtures

- `testdata/formatting/` — `lua-constructs` (short/long/shorthand formatting),
  `cart-tabs-crlf` (cart/CRLF/tabs/directive/included formatting),
  `lua-bom-mixed` (BOM/mixed endings), and `budget-refusal` (exact
  RequestFailed message).
- `testdata/semantic-tokens/` — `lua-doc-locals`, `cart-directives`,
  `crlf-multiline` decoded UTF-16 token arrays.
- `testdata/inlay-hints/` — `lua-types-params` and `cart-include` golden hints.
- `testdata/folding/` — `lua-blocks-regions` and `cart-sections-tabs` golden
  ranges.
- `testdata/code-actions/` — `suppress-and-cleanup`, `typos`,
  `syntax-refusal`, `cart-code-region` action titles/edits/preferred flags.
- `testdata/byte-invariants/` — `cart-crlf` byte checks after formatting and
  suppression.
- Tests: `internal/format/whitespace_format_test.go`,
  `internal/format/whitespace_format_fixtures_test.go`,
  `internal/analysis/editor_features_test.go`,
  `internal/analysis/editor_features_extended_test.go`,
  `internal/analysis/editor_feature_fixtures_test.go`,
  `internal/workspace/budget_projection_test.go`,
  `internal/lsp/editor_features*_test.go`,
  `internal/lsp/editor_feature_fixtures_test.go`, and
  `internal/config/config_test.go`.
- Benchmarks: `BenchmarkFormattingMaxCart`, `BenchmarkSemanticTokensMaxCart`,
  `BenchmarkInlayHintsMaxCart`, `BenchmarkFoldingRanges`,
  `BenchmarkCodeActions`; baselines are recorded in
  [PHASE_6.md](PHASE_6.md) §10. Real-editor smoke: Neovim 0.13.0 headless
  built-in LSP verified capabilities, diagnostics, formatting/range
  formatting, semantic full/range, inlay hints, folding, quick fixes, and cart
  features over stdio.

## Open unknowns / probe tasks

None block Phase 6 exit criteria. Deferred items remain delta semantic
tokens, code actions beyond the three conservative fixes, visual theme
snapshots in a graphical editor, and Phase 7 plugin/status UI integration.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-22: Phase 6 normative completion, fixtures, benchmarks,
  documentation, and Neovim headless verification recorded.
