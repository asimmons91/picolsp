# Phase 6 — Editor Experience Features

**Status:** Stable (Phase 6 implemented; see §10)
**Phase:** 6
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_1.md](PHASE_1.md), [PHASE_2.md](PHASE_2.md),
[PHASE_3.md](PHASE_3.md), [PHASE_4.md](PHASE_4.md),
[PHASE_5.md](PHASE_5.md), [formatting.md](formatting.md),
[quirks.md](quirks.md)

## 1. Purpose and scope

Phase 6 completes broad-LSP editing features on top of Phases 2–4:

- **Formatting:** whitespace/indentation-only document and range formatting
  for Lua code, PICO-8-shorthand-aware, tab-boundary- and budget-aware.
- **Code actions:** conservative diagnostic quick fixes (suppress diagnostic,
  unique typo replacement, malformed-annotation line cleanup).
- **Semantic tokens:** PICO-8-aware token classification with standard LSP
  token types/modifiers, full and range requests (no delta).
- **Inlay hints:** inferred type hints and parameter-name hints, independently
  toggleable, pure display metadata.
- **Folding ranges:** language structures, long comments/strings, `-->8` tabs,
  `.p8` cart sections, and `#region`/`#endregion` comment markers.

**Boundaries:** Phase 5 workspace/refactoring unchanged; plugins/status UI
(Phase 7) and release tooling (Phase 8) out of scope. No refactors such as
extract-to-`#include` or meta-stub generation in Phase 6. Formatting/code
actions always produce code-region-only edits and never modify headers,
section delimiters, `-->8` marker text, or non-code cart sections.

**Probe gates:** identifier/keyword spelling and case rules (`ID-*`),
shorthand/operator syntax (`SYN-*`, `TOK-*`), and include-directive grammar
(`INC-*`) are consumed from Phase 1/2 rule tables; no new oracle-dependent
semantics are invented here beyond the rule tables.

## 2. Packages and LSP capabilities

| Package | Responsibility |
|---|---|
| `internal/format` | Pure whitespace/indentation formatter, range planning, token-invariant check, hypothetical budget check |
| `internal/analysis` | Semantic-token classification models, folding ranges, inlay-hint models, code-action fix models, doc-comment annotation token spans |
| `internal/config` | Adds `inlayHints.types`, `inlayHints.parameterNames` (both bool, default `true`); no formatting style config |
| `internal/lsp` | New handlers and capability advertising; formatting request options handling; `RequestFailed` errors |

Capabilities added in `initialize` result:

- `documentFormattingProvider: true`
- `documentRangeFormattingProvider: true`
- `codeActionProvider: { "codeActionKinds": ["quickfix"] }`
- `semanticTokensProvider: { "legend": { "tokenTypes": [...], "tokenModifiers": [...] }, "full": true, "range": true }`
- `inlayHintProvider: true` (no resolve provider)
- `foldingRangeProvider: true`

No on-type formatting, linked editing, or delta semantic tokens in Phase 6.

## 3. Formatting

### 3.1 Core guarantee and input handling

- **Whitespace/indentation edits only.** The formatter never inserts,
  deletes, reorders, or rewrites tokens, comments, string contents, or
  identifiers; token count is invariant. A post-format safety check on the
  token stream (same significant tokens/texts as input) must pass; on failure
  the server logs an error and returns a `RequestFailed` error with no edits.
- **Formatting operates on origin code regions**, not the assembled flat
  buffer:
  - `.p8` cart documents: only lines inside `__lua__` code regions; header,
    section delimiter lines, and non-code sections are untouched;
  - `-->8` marker lines are never edited and stay at column 0; the indentation
    context resets to top level at the start of the tab introducing line;
  - `#include` directive lines (root or nested, per Phase 2 directive spans)
    are never edited (whitespace/path preserved verbatim); formatting skips
    them and resumes context on following code lines;
  - long strings and long comments (`[[...]]`/`[=[...]=]`/`--[[...]]`):
    lines that are part of a multi-line token are left byte-for-byte
    untouched (leading whitespace inside long strings is semantic);
  - standalone `.lua` and included `.lua`: whole file is code region.
- Formatting is best-effort on syntactically invalid input: the parser's CST
  and error nodes are used only for block/indent structure; token stream is
  preserved. Malformed/unbalanced blocks indent best-effort until EOF.

### 3.2 Indentation and style rules

- **Indentation unit:** from LSP `FormattingOptions` (`tabSize` positive
  integer, default 2 if 0/missing; `insertSpaces` bool, default true). When
  `insertSpaces=false`, one `\t` per level; otherwise `tabSize` spaces.
- **Line structure is never changed:** existing line breaks (and therefore
  line count) are preserved; no wrapping, splitting, or joining of lines; no
  newline inserted or removed; trailing whitespace on code lines is removed;
  blank lines are preserved as empty lines (leading/trailing whitespace on
  blank lines removed); comment-only lines receive the indentation of their
  surrounding block/continuation context while their comment text is
  preserved verbatim; trailing comments on code lines get one space between
  preceding token and comment marker.
- **Block indentation:** indentation level per line = block nesting depth at
  the line's first significant token, with:
  - `end`, `until`, `else`, `elseif` dedent to their matching opener's depth
    (`elseif` contents after it stay at body depth on subsequent lines);
  - `repeat` body indented; `until` dedented;
  - shorthand single-line `if (cond) ...` / `while (cond) ...` statements
    remain single-line, do not increase block depth for following lines;
  - lines inside long strings/comments are untouched as above.
- **Continuation lines:** a line whose first token lies inside an unclosed
  grouping delimiter (`(`, `[`, `{`) opened on an earlier line is indented one
  level deeper than the statement/block depth (a single continuation level
  regardless of delimiter nesting depth); a line whose first token is a
  closing delimiter `)`, `]`, `}` that closes a construct opened on an earlier
  line is indented at the statement/block depth (no continuation indent).
  Closing delimiters never start a line unless already present in input.
- **Spacing rules** (normalized within each code line, tokens otherwise
  unchanged):
  - binary operators (`+ - * / \ % ^ .. == ~= != < <= > >= & | ^^ ~ << >> >>>
    <<> >><`), assignment/compound-assignment operators (`= += -= *= /=
    %= \= ^= ..= &= |= ^^= <<= >>= >>>= <<>= >><=`), and keyword operators
    (`and`, `or`, `in`): exactly one space on each side when the operator is
    binary/infix (parser/CST role decides unary vs binary; spacing role comes
    from the CST node role, not text alone);
  - unary symbol operators `- ~ # @ % $`: no space between operator and
    operand (`-x`, `~x`, `#t`, `@a`, `%a`, `$a`); `not` keyword: one space
    after (`not x`);
  - `,` and `;`: no space before, one space after when another token follows
    on the same line;
  - `.` and `:` and `::` (member/method access, label delimiters): no spaces
    around; labels `::name::` with no internal spaces; `...` token verbatim;
  - brackets/braces/parentheses: no space after `(`/`[`/`{` or before
    `)`/`]`/`}`; no space before `(`/`[`/`{` after a callee/name/expression
    (calls, indexing, table-call syntax, function declarations `f(a)`), except
    one space after keywords that take a space before a condition/expression
    (`if (cond)`, `elseif (cond)`, `while (cond)`, `until cond`, `return
    expr`); `function` declarations/expressions use `function name(...)` /
    `function(...)` / `local function name(...)`;
  - table constructors: fields separated as tokens dictate (`,` + one space;
    `=` in record fields spaced as binary; `{`/`}` per bracket rule);
  - PICO-8 shorthand: `?` print shorthand has no space after it (`?"text"`,
    `?x`, `?f(a)`); single-line `if (cond) stmt` / `while (cond) stmt` keep
    `if (`/`while (` and a single space after `)` before the body; bodies
    with multiple statements get single spaces between tokens/statements only
    where whitespace already separated tokens (no line break changes);
    compound assignments spaced as binary operators (`x += 1`); `!=` spaced
    as comparison; unary memory operators follow unary rule;
  - comments: text preserved verbatim; one space before a trailing comment.
- No style options beyond LSP `FormattingOptions`; no line wrapping; no quote
  or case normalization; blank-line count unchanged.

### 3.3 Range formatting, line endings, and budget safety

- **Range formatting:** the original line-expansion behavior was superseded
  by [PHASE_9.md](PHASE_9.md) §7.2: range formatting converts the LSP range to
  origin byte offsets and formats only complete statements fully inside it
  (partial statements and empty/whitespace-only selections return no edits),
  respects code-region/directive/marker/ignore boundaries, computes
  indentation from full document context, and returns sorted non-overlapping
  `TextEdit`s only for statements that changed within the range. No edits
  occur outside the requested range or in non-code bytes.
- **Line endings:** never changed. Each original line keeps its exact ending
  (`\r\n`, `\n`, bare `\r`) and files keep trailing-newline/BOM bytes exactly;
  edits replace only line content (excluding line ending).
- **Budget safety:** compute the hypothetical full-unit formatted text and its
  character count (token count is invariant by construction):
  - if the unit was within limits before formatting and the formatted
    character count would exceed the character limit, refuse the entire
    request with JSON-RPC error `RequestFailed` (-32803), message
    `formatting would exceed PICO-8 character limit: <newUsed> / <limit>`,
    and no edits;
  - crossing the advisory warning threshold is allowed; if the unit was
    already over limit before formatting, allow formatting (it may reduce
    characters);
  - standalone `.lua` units follow the same rule; cart-level char/token totals
    include all included/tab contributors (Phase 2).
- Document formatting formats all eligible code lines of the requested
  document (for `.p8`, all `__lua__` code lines across tabs/regions); if no
  changes result, return `[]`.

## 4. Code actions (quick fixes)

- `textDocument/codeAction` returns `CodeAction[]` only for `kind: "quickfix"`
  (respect `context.only` prefixes; unsupported kinds → `[]`),
  `diagnostics` = the relevant diagnostic(s), `edit` =
  `WorkspaceEdit{changes}` (single-document, code-region-only, non-overlapping,
  preserving non-code bytes and line endings), no lazy resolve. Edits are
  computed against the current snapshot; if the diagnostic no longer exists,
  omit that action.

### 4.1 Quick-fix catalog

1. **Suppress diagnostic** — for any suppressible type/annotation diagnostic
   code (`malformed-annotation`, `type-declaration-conflict`,
   `cast-type-mismatch`, `param-type-mismatch`, `missing-parameter`,
   `redundant-parameter`, `return-type-mismatch`, `assign-type-mismatch`,
   `operator-type-mismatch`, `not-callable`, `not-indexable`,
   `unknown-field`, `undefined-global`, `deprecated`), title
   `Suppress <code> with ---@diagnostic`:
   - target line = diagnostic start line; indentation copied from target
     line's leading whitespace;
   - if the immediately preceding line (trimmed) is an existing standalone
     `---@diagnostic disable-next-line: ...` directive, edit it to add the
     missing code in sorted comma-separated order (preserving its indentation/
     line ending); otherwise insert a new line
     `<indent>---@diagnostic disable-next-line: <code><EOL>` immediately
     before the target line, using the target line's line-ending style (or
     document dominant ending; `\n` if none);
   - if the preceding line is part of a contiguous `---` doc block, inserting
     at the target line keeps the block contiguous and the directive applies
     to the next line (Phase 4 rules); never inserts before the doc block;
   - not offered for syntax/budget/cart/include diagnostics.
2. **Typo replacement** — for `undefined-global` and `unknown-field`, title
   `Replace '<old>' with '<candidate>'`:
   - candidate set: for `undefined-global`: catalog built-ins/callbacks +
     all cart/meta globals/functions/type names visible in the unit
     (normalized case rules); for `unknown-field`: member names of the
     resolved receiver's class/table type (including inherited/metatable
     `__index` fields); case-normalized comparison;
   - similarity: case-insensitive Damerau-Levenshtein distance; offer only
     when old name length ≥ 3, best distance ≤ 2 for length ≥ 4 (≤ 1 for
     length 3), and the best candidate is unique with strictly smaller
     distance than the next candidate (ties → no action); normalized-equal
     names excluded;
   - edit replaces only the identifier token span with the candidate's
     declared spelling; `isPreferred: true`.
3. **Malformed annotation cleanup** — for `malformed-annotation` when the
   diagnostic line (trimmed) consists solely of a single `---@...` annotation
   (no prose/other tags/mixed content): title `Remove malformed annotation`;
   edit deletes that line including its line ending (if it is the last line
   without ending, removes the line content plus the preceding line's ending
   when present per LSP edit rules); `isPreferred: false`. Not offered on
   mixed comment lines or non-code locations.

- No automatic fixes for type mismatches/arity/returns/operator errors beyond
  suppress/typo; no multi-site or speculative changes; no refactors
  (extract-to-`#include`, meta-stub generation, organize annotations, etc.)
  in Phase 6.

## 5. Semantic tokens

### 5.1 Legend

- Token types (order fixed):
  `keyword`, `comment`, `string`, `number`, `operator`, `function`, `method`,
  `variable`, `parameter`, `property`, `type`, `class`, `enum`, `enumMember`,
  `typeParameter`, `label`, `macro`.
- Token modifiers (order fixed):
  `declaration`, `defaultLibrary`, `deprecated`, `documentation`.
- `textDocument/semanticTokens/full` and `.../range` (range filtered from full
  classification); no `full/delta` in Phase 6.

### 5.2 Classification rules

- **Code regions only** (`.p8` `__lua__` regions, standalone/included `.lua`,
  standalone `.lua`). Header/non-code cart sections are never tokenized.
- Tokens are classified from the Phase 1 token stream mapped through the
  Phase 2 source map to the requested origin document:
  - tokens starting in synthetic segments are dropped; tokens are emitted to
    an origin document only when their full span maps inside one verbatim
    segment of that document (clipped/dropped deterministically otherwise);
  - multi-line tokens (long strings/comments) are split into per-line tokens
    for the requested document (line endings not included in token length);
  - **include directive lines** (root and nested directive spans from Phase 2)
    are classified at origin level: directive keyword (`#include`)
    `macro`, filename/path `string`; remaining bytes untouched; these spans
    override any lexical classification of the same bytes in the flat buffer
    (nested directive lines are not double-classified).
  - keywords (`and break do else elseif end false for function goto if in
    local nil not or repeat return then true until while`) → `keyword`;
    PICO-8 `?` print shorthand → `keyword`; `goto` labels `::name::` → name
    token `label` (operator delimiters `operator`? delimiters `::` →
    `operator`), `goto`/label reference names → `label`; other operators/
    shorthands (`+=`, bitwise/rotation ops, unary `@`/`%`/`$`, `!=`, etc.) →
    `operator`; numbers → `number`; strings (short/long) → `string`;
  - identifiers: API catalog names → their kind type (`function`/`method`/
    `variable`/`type`/`class`/`enum`) + `defaultLibrary`; locals/globals/
    params → `variable`/`parameter` (with `declaration` at declaration name
    tokens); function/method declarations/calls → `function`/`method`
    accordingly; function call names → `function` (colon calls/methods →
    `method`); static table fields/member accesses/definitions → `property`;
    `@class` declaration/use names → `class`; `@alias`/plain type names →
    `type`; `@enum` → `enum`; enum member references → `enumMember`;
    `@generic` params → `typeParameter`; `self` parameter → `parameter`;
    `nil`/`true`/`false` → `keyword`; unresolved/dynamic names → `variable`
    (no modifier); `@deprecated` symbols → add `deprecated` modifier;
    declaration name tokens → add `declaration` modifier;
  - comments: regular line/long comments → `comment`; doc line comments
    (`---`, not `----`/long) → `comment` + `documentation`; inside doc
    comments, recognized `@tag` names → `keyword` + `documentation`;
    type-expression identifiers resolving to class/enum/alias/type →
    `class`/`enum`/`type` + `documentation`; unknown tags/prose stay
    `comment`(+`documentation`); `-->8` marker lines → `comment` (no
    documentation modifier); comments never get `deprecated`.
- Tokens are sorted, non-overlapping, non-empty; positions/lengths use the
  negotiated position encoding via Phase 2 converters. EOF/truncated tokens
  classify by their token kind.

## 6. Inlay hints

- `textDocument/inlayHint` returns hints within the requested range sorted by
  position; no resolve; computed from the current snapshot; no edits/budget
  effects. Config: `inlayHints.types` (default true) and
  `inlayHints.parameterNames` (default true); both off → `[]`.
- **Type hints** (`InlayHintKind.Type`):
  - shown after the identifier token of each unannotated variable declared by
    a local/global declaration statement and unannotated `for` loop variables
    (`for i = ...`, `for k, v in ...`), when the resolved type is concrete
    (not `any`/unknown/error); hidden when an explicit `@type`/attached
    annotation provides that variable's type; no hints for reassignments,
    table fields, returns, or annotated params; variables in error-node
    regions skipped;
  - label `: <canonical type>` (Phase 4 display), `kind: Type`,
    `paddingLeft: false`, `paddingRight` omitted; position immediately after
    the identifier token; multiple names each get their own hint.
- **Parameter hints** (`InlayHintKind.Parameter`):
  - shown at positional arguments of resolved calls to a **single known
    signature**: catalog functions/methods, and user functions/methods with
    known parameter names (syntactic names and/or LuaCATS); colon calls skip
    implicit `self`; index = positional argument index → parameter index
    (optional/vararg positions mapped straightforwardly; remaining arguments
    beyond fixed params show no hint unless a named vararg parameter exists —
    LuaCATS vararg has no name, so hide); a last argument that is a call
    expanding multiple returns still maps to its parameter index; non-last
    calls are truncated to one by Lua semantics;
  - hidden when: target unknown/dynamic/any; overloaded signatures are not
    uniquely resolvable by argument types or arity; parameter name
    unavailable or `...`; argument text equals parameter name (normalized);
    call uses table-call/string-call syntax (`f"x"`, `f{...}`); inside
    comments/strings/annotations/non-code; in error regions;
  - label `<name>:`, `kind: Parameter`, position at the start of the argument
    expression (first token, after whitespace), `paddingLeft: false`,
    `paddingRight: true`.
- Hints respect `params.range` (inclusive start/end position comparison in
  LSP coordinates); empty/unknown files return `[]`.

## 7. Folding ranges

- `textDocument/foldingRange` returns line-based `FoldingRange`s for the
  requested document (no character fields required):
  - **Blocks** (`function` bodies, `if`/`elseif`/`else` constructs, `while`,
    numeric/generic `for`, `do`, `repeat ... until`, multi-line table
    constructors): if opener line `L` and closing token line `C` with
    `C > L`, range `{startLine: L, endLine: C - 1, kind: "region"}` (closing
    line remains visible); omit if `endLine <= startLine`; `repeat` closes at
    its `until` line; whole `if` construct treated as one block range (no
    per-branch splitting in Phase 6).
  - **Long comments and long strings** spanning lines `S..E` (`E > S`):
    `{startLine: S, endLine: E, kind: "comment"}`.
  - **`-->8` tabs** in `.p8` code regions: for each tab with at least two
    lines, `{startLine: firstLineOfTab, endLine: lastLineOfTab, kind:
    "region"}` (firstLine = marker line for tabs > 0, first code line for tab
    0; lastLine = line before next marker or last code line before next
    section/EOF); single-line tabs omitted.
  - **Cart sections** in `.p8`: for each section whose body has content lines,
    `{startLine: delimiterLine, endLine: lastLineBeforeNextSectionOrEOF, kind:
    "region"}` (i.e. `nextSectionLine - 1` when followed by another section,
    or the document's last line at EOF; header never folded; empty sections
    omitted when `endLine <= delimiterLine`).
  - **Comment region markers:** standalone comment-only lines (first
    non-whitespace on line starts `--` or `//`) whose comment text begins
    (case-insensitive) with `#region` or `#endregion` (after optional
    whitespace; optional title text after whitespace/colon) inside code
    regions/tabs. Marker lines are not edited/counted specially. Within each
    code region + tab independently, a stack matches `#region`/`#endregion`
    pairs: matched pair folds `{startLine: regionLine, endLine:
    endregionLine - 1, kind: "region"}` (omit if empty); unmatched
    `#endregion` ignored; unmatched `#region` folds from its line to the last
    line of its tab/code region (omit if no lines after); markers inside
    strings/long comments/non-code are ignored; markers do not pair across
    tabs or section boundaries.
- Folding is per document: included/standalone `.lua` get blocks/long tokens/
  `#region` folds; tabs/cart sections appear only in `.p8` documents. Ranges
  are sorted by `(startLine, endLine)`; nested ranges allowed.

## 8. Fixtures, tests, verification

- **Fixtures:** `testdata/formatting/<slug>/` (`main.p8`/`main.lua` +
  `meta.json` + golden expected formatted file or `format.golden.json`,
  plus budget-refusal cases with expected error message); `testdata/
  semantic-tokens/<slug>/` decoded golden token arrays
  (`{line, startChar, length, type, modifiers}`); `testdata/inlay-hints/...`;
  `testdata/folding/...` golden ranges; `testdata/code-actions/...` golden
  edits/action titles/`isPreferred`/refusal; `testdata/byte-invariants/...`
  asserting cart non-code/header bytes and line endings unchanged after
  formatting/quick fixes.
- **Unit tests:** formatter indentation/spacing table across all constructs
  and shorthands, comments/blank lines/long strings/`-->8`/`#include`/
  cart-section invalidation, range expansion/clamping, CRLF/mixed line
  endings/final newline/BOM preservation, token-invariant safety, budget
  refusal boundary math; semantic-token legend/classification incl. doc
  comments/directives/multiline splitting/source-map filtering; inlay hint
  placement/hiding/range mapping/optional-vararg/overload/table-call rules;
  folding edge cases (nested blocks, long tokens, tabs, sections, unmatched
  regions); quick-fix candidate/threshold/suppression insertion/extending
  directive/malformed cleanup/edit-ordering tests.
- **LSP integration tests:** capabilities and request/response sequences;
  config toggles (`inlayHints.*`, `budget.codeLens` unaffected; diagnostics
  severity overrides/formatting refusal); formatting edits applied via
  snapshot simulate budget updates; semantic token full/range responses for
  carts/includes; smoke verification in at least one real editor plus generic
  test client; regression checks for Phase 2–4 diagnostics/completion/hover.
- **Benchmarks:** formatting, semantic tokens/inlay hints/folding generation
  and code action computation on max-size carts; baseline recorded.
- **Exit verification:** matches ROADMAP Phase 6 exit criteria: feature tests/
  config toggles; formatting token-count/semantics invariants and non-code
  bytes exact; code actions apply cleanly/non-overlapping; semantic tokens/
  folding/inlay hints verified in real editor + generic clients; diagnostics/
  completion/type checking show no regressions.

## 9. Out of scope for Phase 6

- Refactors (extract to `#include`, generate meta stub, organize annotations,
  convert standalone files), delta semantic tokens, semantic-token/plugin
  status bar hooks, on-type formatting, inlay hints beyond §6, folding beyond
  §7, configurable formatter style options beyond LSP `FormattingOptions`.
- Plugins/custom budget protocol (Phase 7), release/CI sync (Phase 8); edits
  to non-code cart sections or headers at any time.

## 10. Implementation notes

- **Packages:** `internal/format` (`layout.go` origin/code line mapping,
  directive/marker/multi-line-token layout, `format.go` whitespace/indent
  planner, range filtering, token-invariant check, `BudgetError`);
  `internal/analysis` (`semantic.go` legend/classification/doc overrides,
  `folding.go` blocks/long tokens/tabs/sections/regions, `inlay.go` type and
  parameter hints); `internal/workspace` (`budget_projection.go`
  `HypotheticalCharCounts` reassembly for budget refusal); `internal/config`
  (`inlayHints.types`/`inlayHints.parameterNames` parsing/merge plus schema);
  `internal/lsp` (`editor_features.go` formatting/range/semantic/inlay/folding
  handlers, `code_actions.go` quick-fix engine).
- **Resolved decisions:**
  - Suppress actions combine all suppressible diagnostic codes on the target
    line into one sorted, deduplicated `---@diagnostic disable-next-line`
    directive; the action title still names the selected diagnostic code.
  - Formatting leaves all lines touched by a multi-line long token untouched;
    recognized `-->8` markers follow Phase 2 `CART-005` loader semantics;
    continuation lines use one continuation level and closing block lines
    inside groupings add continuation after dedent.
  - Semantic enum member *references* use `enumMember`; enum table literal
    entries remain `property` with `declaration` at the definition site.
    Generic parameter definitions include `declaration`+`documentation`.
  - Review edge safeguards: formatting preserves a separation between a
    line-leading unary `#` and `include` when collapsing them would create a
    recognized `#include` directive, and skips indentation changes that would
    turn a code line into a cart section delimiter or loader-recognized `-->8`
    marker under NUL truncation/bare-CR normalization, rechecking normalized
    directives/tabs after edits (including range-filtered edits); unterminated
    token text (including trailing spaces) is preserved. Quick fixes treat multi-line
    token lines, directives, markers, and non-code lines as immutable;
    hypothetical budget projections reassemble from snapshot bytes only (no
    disk fallback) with platform case-folded snapshot lookup; colon inlay
    parameter hints always skip the receiver parameter, overload applicability
    uses expanded table/string-call and vararg result tails (ambiguous inner
    call expansion is treated as an unknown tail), and alias/optional arity
    matches the checker; leading BOMs are ignored during analysis and
    assembly directive scanning while preserving offsets; semantic/folding
    source-map mapping allows only a
    dropped-CR origin gap, not NUL/section gaps, and directive tokens only map
    assembled tabs/directives.
  - Fixture golden schemas: formatting fixtures use `expected.formatted`
    (or `expected.refused`/`expected.error`) and `expected.includedFormatting`;
    semantic-token goldens are bare arrays of
    `{line,startChar,length,type,modifiers}` (UTF-16); inlay-hint goldens use
    `{file,line,character,label,kind}`; folding goldens use
    `{startLine,endLine,kind}`; code-action goldens use `{title,kind,
    isPreferred,diagnosticCode,edits}`; byte-invariant fixtures use
    `expected.formatted`/`expected.suppressed`/`expected.suppressCode`.
- **Fixtures:** `testdata/formatting/{lua-constructs,cart-tabs-crlf,
  lua-bom-mixed,budget-refusal}/`; `testdata/semantic-tokens/{lua-doc-locals,
  cart-directives,crlf-multiline}/`; `testdata/inlay-hints/{lua-types-params,
  cart-include}/`; `testdata/folding/{lua-blocks-regions,
  cart-sections-tabs}/`; `testdata/code-actions/{suppress-and-cleanup,typos,
  syntax-refusal,cart-code-region}/`; `testdata/byte-invariants/cart-crlf/`.
  All fixture slugs/tags are validated and raw bytes are preserved via
  `.gitattributes`.
- **Unit/integration tests:** formatter spacing/indent table, long tokens,
  directives, tabs/sections, duplicate `__lua__` regions, range clamping,
  CRLF/mixed endings/BOM/final newline, token invariance and budget refusal
  (standalone and included-file parent budgets); semantic legend/doc
  comments/directives/multiline CRLF/source-map filtering; inlay hints
  types/hiding/loops/overloads/vararg/colon-calls/table-call/range/config
  toggles; folding nested blocks/tables/regions/unmatched/cart sections/tabs/
  BOM markers; suppress/extend/typo thresholds/cleanup/doc-block/code-action
  context filtering and byte invariants; Phase 2–5 regression tests continue
  to pass.
- **Real editor verification:** Neovim 0.13.0 headless built-in LSP
  (`vim.lsp.start` over `picolsp --stdio`) verified `initialize` capabilities
  and legend (17 types, 4 modifiers), published diagnostics, document and
  range formatting, semantic tokens full/range, inlay hints, folding ranges,
  quick-fix code actions with real boxed JSON diagnostic codes, and cart
  semantic tokens/folding/inlay hints/formatting. Output summary:
  `caps ok`, `diagnostics ok: 3 published`, `formatting ok: 1 edits`,
  `range formatting ok`, `semantic tokens ok: full=42 range=4`,
  `inlay hints ok: 5 hints`, `folding lua ok: 1 ranges`,
  `code actions ok: 4 actions`, `cart features ok: tokens=14 folds=6 hints=1
  edits=1`. Generic Go integration tests cover the same surfaces plus
  config/refusal paths.
- **Benchmarks (local linux/amd64, Go 1.27.5, AMD Ryzen 7 7840U,
  `-benchtime=5x`, synthetic max-size cart ~65k chars / up to ~8k tokens):**
  - `BenchmarkFormattingMaxCart-16`: ~11.6 ms/op, 17.4 MB/op, 55,964 allocs
  - `BenchmarkSemanticTokensMaxCart-16`: ~11.4 ms/op, 10.1 MB/op, 30,318 allocs
  - `BenchmarkInlayHintsMaxCart-16`: ~0.48 ms/op, 434 KB/op, 1,547 allocs
  - `BenchmarkFoldingRanges-16`: ~1.94 ms/op, 2.29 MB/op, 8,190 allocs
  - `BenchmarkCodeActions-16`: ~0.39 ms/op, 609 KB/op, 120 allocs
  Baseline recorded for Phase 8 gating revisits.
- **Documentation:** [formatting.md](formatting.md) is now stable/normative;
  [config.md](config.md), `docs/schemas/picolsp.schema.json`, `README.md`,
  `AGENTS.md`, `testdata/README.md`, and [ROADMAP.md](../ROADMAP.md) reflect
  the Phase 6 implementation.
