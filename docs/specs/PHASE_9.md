# Phase 9 — Opinionated Formatter (StyLua Parity for PICO-8 Lua)

**Status:** Stable (Phase 9 implemented; Phase 10 proposes token-saving
follow-ups in §7.3/§12 once implemented)
**Phase:** 9
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_1.md](PHASE_1.md), [PHASE_2.md](PHASE_2.md),
[PHASE_6.md](PHASE_6.md), [formatting.md](formatting.md),
[dialect.md](dialect.md), [counting.md](counting.md),
[cart-format.md](cart-format.md), [config.md](config.md),
[StyLua](https://github.com/JohnnyMorganz/StyLua) (reference only)

## 1. Purpose and resolved direction

Phase 9 replaces the Phase 6 whitespace/indentation-only formatter with an
opinionated, deterministic, width-aware pretty-printer and a full command-line
formatter surface, achieving feature parity with StyLua for **PICO-8 Lua syntax
only**.

Resolved decisions:

- **Scope:** full StyLua parity for formatting rules/options, ignore
  directives, range formatting, verification, LSP formatting, and the CLI
  (`picolsp format` with globs, ignore files, EditorConfig, stdin, check/diff
  output formats, ranges, and exit codes).
- **PICO-8 only:** support every construct in [dialect.md](dialect.md)
  (shorthands, compound assignments, `!=`, memory operators, `\` floor
  division, `//` comments, string/table call sugar, labels/`goto`, P8SCII
  strings/identifiers, long strings/comments, LuaCATS comments) and exclude
  Lua 5.3/5.4, Luau, LuaJIT, CfxLua, and generic Lua-only syntax.
- **Locked Phase 6 decisions reversed:** token rewriting, line wrapping, line
  structure changes, and style options are now in scope.
- **Retained safety guarantees:** edits confined to Lua code regions; `.p8`
  header, section delimiters, non-code sections, `#include` lines, and
  recognized `-->8` markers never edited; BOM/final-newline state and
  non-code bytes preserved exactly; budget refusal retained for both limits;
  PICO-8 shorthands remain line-bounded and are never converted; output is
  idempotent and verified; no general Lua support.
- **Defaults:** hybrid picolsp defaults — 2-space indentation via LSP
  `FormattingOptions`, `columnWidth = 80`, line endings `preserve`,
  `quoteStyle = autoPreferDouble`, `callParentheses = always`,
  `spaceAfterFunctionNames = never`, `blockNewlineGaps = never`,
  `collapseSimpleStatement = never`, `sortRequires = false`.
- **Config:** camelCase options under `formatter` in `.picolsp.json` and the
  LSP `picolsp` settings section; LSP `FormattingOptions` override indent; no
  indent keys in the `formatter` config section.
- **Malformed input:** format valid sibling statements; leave malformed
  statements byte-for-byte untouched.
- **Verification:** always reparse, compare canonical AST equivalence, and
  check idempotence; failures return errors with no edits.
- **Range formatting:** format only complete statements fully inside the
  range (whole-statement semantics).
- **Ignore directives:** `-- picolsp: ignore`, `-- picolsp: ignore start`,
  `-- picolsp: ignore end` only.
- **Editor plugins:** Neovim enables format-on-save by default via a new
  `format_on_save` setup option (default `true`); VS Code uses built-in
  `editor.formatOnSave` and built-in Format Document/Selection through the
  standard LSP formatting provider. No new plugin format commands/keymaps;
  only PicoLSP-attached buffers format; VS Code exposes all `formatter.*`
  settings and Neovim documents `settings.formatter`; Neovim aborts the write
  and shows an error when formatting fails, while VS Code follows built-in
  format-on-save error behavior.
- **Attribution:** document rules/options as StyLua-inspired with a parity
  table and an acknowledgment; no StyLua code or fixtures copied.

**Boundaries:** no non-code cart edits, no binary cart parsing/writing, no
formatting engine dependency, no semantic lint/refactors (except optional
require sorting), no new diagnostics/code actions, no on-type formatting.
Format-on-save is document-level formatting initiated by the editor, not
on-type formatting.

## 2. Reference policy and attribution

- **Reference only:** StyLua (`JohnnyMorganz/StyLua`, MPL-2.0) is a
  behavioral and design reference for rules, options, CLI surfaces, and edge
  cases. It is not a dependency and is not invoked as a binary or library; the
  formatter remains a pure-Go implementation over the Phase 1 CST and Phase 2
  source map.
- **No copying:** do not copy StyLua source, test snapshots, or fixtures into
  this MIT-licensed repository. Write independent PICO-8 fixtures and code.
  Formatting behavior and documented option names are not copyrightable
  expression; independent reimplementation is permitted.
- **If copying is ever proposed:** copied files must retain MPL-2.0 notices
  and source-availability obligations, and the maintainer must review
  MIT/MPL compatibility first. Default policy is no copied code or fixtures.
- **Attribution:** add an acknowledgments section to `README.md`, link it from
  this spec, and add a changelog note when shipped: "Formatting rules and
  options are inspired by StyLua; PicoLSP contains an independent
  PICO-8-specific implementation and no StyLua code." Include the option
  parity table from §3 or a pointer to it. Do not claim byte-for-byte StyLua
  compatibility or imply StyLua endorsement.

## 3. StyLua parity matrix

| StyLua feature / option | Phase 9 behavior | PICO-8 adaptation / deviations |
|---|---|---|
| Width-based layout (`column_width`, 120) | Doc-IR grouping and wrapping; default 80 | Width measured in display columns (§5.2); shorthand lines unbreakable; `0` = no width wrapping |
| `indent_type` / `indent_width` | LSP `FormattingOptions` (`insertSpaces`, `tabSize`; defaults spaces/2); CLI flags + EditorConfig | No `formatter` config indent keys; StyLua defaults tabs/4 not copied |
| `line_endings` (`Unix`/`Windows`) | `preserve` default + `unix`/`windows` options | Preserve per-line/bare-CR/BOM/final-newline; non-code cart bytes stay exact (§6.4) |
| `quote_style` (`AutoPreferDouble`, `AutoPreferSingle`, `ForceDouble`, `ForceSingle`) | Adopt for short quoted strings; escape conversion and escape minimization | P8SCII escapes preserved; long strings and invalid/unterminated tokens untouched |
| `call_parentheses` (`Always`, `NoSingleString`, `NoSingleTable`, `None`, `Input`) | Adopt all five modes, including omission guard cases | String/table/method call sugar preserved or normalized; `?`/shorthand safety |
| `space_after_function_names` (`Never`, `Definitions`, `Calls`, `Always`) | Adopt | Named function definitions/methods and parenthesized calls; anonymous `function(` unchanged |
| `block_newline_gaps` (`Never`, `Preserve`) | Adopt | Compact blank-line policy: runs collapse to at most one; Never removes block-edge blank lines, Preserve keeps one if present |
| `collapse_simple_statement` (`Never`, `Input`, `FunctionOnly`, `ConditionalOnly`, `Always`) | Adopt for standard blocks only | Never creates/removes PICO-8 shorthand forms; line must fit width; comments/nested functions block collapse |
| `sort_requires` (`enabled`, default false) | Adopt `local NAME = require(...)` top-level block sorting | Never sorts `#include`; only direct global `require` with one target/one expression; comments/blank lines/ignores/non-requires split blocks |
| Ignore comments | `-- picolsp: ignore`, `ignore start`, `ignore end` | Picolsp spelling only; never crosses block scope, tab, section, or include boundary |
| Range formatting | Whole statements fully inside the selected range | Byte offsets (CLI) or LSP positions; nested statements format independently; partial statements untouched |
| Verification | Always reparse + canonical AST equality + idempotence; `--verify` accepted | Ignored/malformed regions retain original errors; quote/paren/table/sort normalization canonicalized (§8.1) |
| CLI (`--check`, stdin, globs, ignore file, EditorConfig, ranges, JSON diff) | `picolsp format` full parity (§9) | `.picolspignore` instead of `.styluaignore`; `.p8` default glob alongside `**/*.lua`; no `--syntax` (fixed dialect) |
| LSP `respect_editor_formatting_options` | Existing server always honors `FormattingOptions` indentation | Config remains fallback defaults only |
| Numeric literal spelling | StyLua adds leading zero to `.5`; **picolsp preserves authored spelling** | Deliberate deviation: decimal/hex/binary/fixed-point literal text unchanged |
| Trailing newline | StyLua may add/normalize; **picolsp preserves final-newline state** | Deliberate deviation |
| Lua/Luau/JIT/CfxLua syntax variants | Excluded | PICO-8 0.2.7 dialect only |

## 4. Formatting pipeline and safety invariants

- **Pipeline:** load origin/code layout (Phase 6 `Layout`, directives, markers,
  source map) → split into independent code-region units (cart tabs/sections,
  standalone/included `.lua`) → lex/parse with the Phase 1 lossless CST →
  classify safe statements and attach comments/LuaCATS trivia → optionally
  sort requires → build Doc IR (`concat`, `group`, `indent`, `line`,
  `softline`, `hardline`, `ifBreak`/fill forms) → print with display-column
  budget → map output to origin code-region edits → verify → budget-check.
- **Hard boundaries:** format each code region/tab independently; never move
  text across `#include` lines, `-->8` markers, cart section boundaries, or
  included-file boundaries. Directives and markers are emitted untouched;
  indentation context resets at recognized markers.
- **Comments and trivia:** preserve comment text and order; attach leading,
  trailing, and dangling comments deterministically; do not reflow comment
  text; keep LuaCATS `---@...` blocks attached to their declarations.
- **Grammar-safe breaks:** never insert or remove line breaks where doing so
  changes PICO-8 parsing (shorthand logical lines, `?`
  remainder-of-line, `//` comments, long strings/comments, labels/`goto`
  scope/end-of-block rules, compound-assignment newlines, number
  tokenization, call-sugar suffix attachment). Emit breaks only at
  grammar-safe points; verification catches violations.
- **Token safety:** only the normalizations in §5.3 (redundant parentheses),
  §5.4 (table separators/trailing comma), §5.7 (semicolons), and the
  option-controlled rewrites in §6.2–§6.8 may change token text or presence;
  identifiers, keywords, numeric spelling, operators, long strings/comments,
  directives, and markers otherwise keep their authored bytes.
- **Idempotence:** for every accepted input and option set,
  `format(format(x)) == format(x)`; verified internally before returning or
  writing output.
- **No-new-errors:** valid input stays valid; malformed input keeps its
  original error spans and produces no new parse/lex errors in formatted
  regions.
- **Budget:** format plans are rejected before applying/writing if an
  in-limit unit would newly exceed either token or character limit (§8.3).
- **Atomic edits:** LSP returns only non-overlapping origin-document
  `TextEdit`s; CLI writes a file only after formatting, verification, and
  budget checks succeed.

## 5. Layout rules

### 5.1 Indentation and blocks

- One indentation level per nested block. `end`, `until`, `else`, and
  `elseif` align with their opener's indentation; `elseif`/`else` bodies use
  one deeper level.
- `repeat` body indented, `until` dedented; `do` blocks, numeric/generic
  `for`, `while`, functions/methods, and standard `if` chains follow the same
  block rule.
- Single-line standard blocks are not forced single-line unless
  `collapseSimpleStatement` applies; otherwise bodies are one statement per
  line with one indent level.
- Continuations inside unclosed `(`/`[`/`{` or wrapped expressions use one
  additional indent level per nesting/break group; closing delimiters align
  with the line/construct that opened them (tables/calls per §5.4/§5.5).
- Statements following a line ending in a block opener start on a new line
  at body indentation; block closing tokens start on their own line except
  collapsed forms.

### 5.2 Width and wrapping

- **Width metric:** display columns; each Unicode codepoint counts 1 column,
  recognized P8SCII canonical glyph sequences count 1 column, tabs expand to
  the next tab stop using effective `tabSize` (default 2), line endings count
  0. Comments and long strings use the same metric when measuring a line.
- **Column width:** default 80; `0` disables width-driven wrapping (tables
  may still be multiline due to input newline/comments/functions). Lines may
  exceed width only when unbreakable (single token/long string/comment,
  `?` or single-line shorthand line, or a group with no safe break point).
- **Group behavior:** the printer renders a group on one line if it fits
  within `columnWidth`; otherwise it breaks using the group's deterministic
  break points (one item per line where applicable). Nested groups re-fit
  after outer breaks.
- **Break points:** comma-separated lists (table fields, call arguments,
  parameter lists, multiple assignment values/targets) break after commas
  with each item on its own line; binary/logical operator chains break
  before the operator at continuation indent; long assignments/returns hang
  their expression on the next line at one deeper indent; conditions/loop
  headers wrap within their expression group with the `then`/`do` keyword
  staying after the final condition line. Parenthesized expression breaks
  keep `(` with the first line and `)` aligned with the opening line unless
  a single-argument call/tables rule applies.
- **Exact parity fixtures:** wrapping edge cases (hanging assignments,
  nested calls/tables, comments blocking breaks) are pinned by golden
  fixtures matching StyLua behavior where PICO-8 syntax does not differ.

### 5.3 Spacing and tokens

- Binary operators, assignment/compound-assignment operators, and keyword
  operators (`and`, `or`, `in`): one space each side.
- Unary symbol operators (`- ~ # @ % $`): no space before operand; `not`:
  one space after.
- `,` and `;`: no space before, one space after when another token follows on
  the same line; statement/table separator normalization per §5.7/§5.4.
- `.`, `:`, `::`: no spaces around; labels `::name::`; `...` token unchanged.
- No space after `(`/`[`/`{` or before `)`/`]`/`}` except single-line tables
  use `{ item }` (§5.4) and bracket string keys follow StyLua parity
  (`[ "key" ]` if pinned by fixtures).
- `function name(...)`, `function(...)`, `local function name(...)`,
  `function t:m(...)` spacing per `spaceAfterFunctionNames` (§6.5); `if
  (cond)`, `elseif (cond)`, `while (cond)` keyword comparison spacing follows
  PICO-8 dialect grammar (see §6.9).
- Parse-safe redundant parentheses around expressions are removed following
  StyLua parity fixtures; parentheses required for precedence/semantics,
  prefix expressions, comments/trivia, or call/method sugar attachment are
  preserved.
- Preserve authored token spelling: identifiers, keywords, operators,
  numeric literals (including leading-dot/hex/binary/fixed-point), long
  strings/comments, and `//` comment markers. Apart from the
  parentheses/separator/semicolon rules above and in §5.4/§5.7, only §6.2–§6.8
  options rewrite token text or presence.

### 5.4 Tables

- Empty table: `{}`.
- Single-line table: `{ ` + fields separated by `, ` + ` }`, trailing
  separator removed, semicolon field separators normalized to commas; only if
  the whole table fits within width and no field must be multiline.
- Multiline table: one field per line at one deeper indent, comma after every
  field including the last (trailing comma normalized/add), closing `}` on
  the opener's indentation line. Nested multiline tables indent per level.
- A table is multiline when input has a newline immediately after `{`, it
  contains comments, a field requires multiline formatting (including a
  multiline anonymous function), or its single-line rendering exceeds
  `columnWidth` (unless `columnWidth = 0`). Any multiline field forces its
  parent table multiline.
- Table fields follow normal expression spacing; comments attached to fields
  stay before/after their field and force multiline layout; trailing field
  comments follow one space before the comment marker.

### 5.5 Calls, functions, conditions

- Parenthesized call arguments: `f(a, b)`; when broken, `(` stays on the call
  line, each argument on its own indented line with no trailing comma (Lua
  call syntax has none), closing `)` aligned with the call's opening line;
  single-argument calls may use StyLua parity wrapping.
- Parameter lists: `function f(a, b, ...)`; broken parameters use one per
  line at one deeper indent; no trailing comma; closing `)` aligned with
  `function`.
- `if`/`elseif`/`while`/`for`/`repeat` headers: keyword + condition groups on
  the header line, followed by `then`/`do` (or `until cond` for `repeat`);
  broken conditions put continuation lines at one deeper indent with the
  closing keyword on the final condition line.
- `do` blocks, labels/goto, `return`, `break`: one statement/keyword per
  line; `return` expression list follows §5.2 wrapping; labels normalized to
  `::name::`.
- Comments inside/around calls/conditions force multiline/kept attachment in
  the same way as tables.

### 5.6 Comments, LuaCATS, and blank lines

- Comment whitespace text is never changed or rewrapped (`--`, `//`, long
  comments, trailing comments); `//` comments are formatted as comments, never
  converted to division.
- Trailing comments get one space before the comment marker; standalone
  comments get the indentation of their surrounding statement/block context.
- LuaCATS doc comments (`---@...`) keep verbatim text, indentation within
  the surrounding block, and attachment immediately before their
  declaration/statement; never insert blank lines inside a contiguous doc
  comment block; a blank line between a doc block and the following statement
  is preserved as one (not removed).
- Long strings/comments: token bytes (including internal newlines and
  indentation) preserved exactly; leading indentation before a comment token
  may be normalized; content after line 1 untouched.
- Blank lines: runs of two or more blank lines collapse to one blank line
  everywhere (outside ignored/malformed/directive regions); with
  `blockNewlineGaps = never`, blank lines immediately after a block opener
  (`then`/`do`/`function(...)` body start) and immediately before a block
  closer (`end`/`until`/`else`/`elseif`) are removed; with `preserve`, one
  blank line is kept at block edges if present in input. Whitespace-only
  lines become empty lines; trailing horizontal whitespace removed.

### 5.7 Semicolons and separators

- Optional statement-ending semicolons are removed, except when required to
  prevent Lua adjacency ambiguity (e.g., next statement begins with `(` after
  a statement ending in an identifier/call/parentheses; retain the semicolon
  as StyLua does). Return's optional trailing semicolon follows the same
  rule.
- Table field separators normalize to commas; multiline tables end with a
  trailing comma, single-line tables do not.
- No statement reordering except enabled `sortRequires` (§6.8); no
  token/statement insertion or removal beyond these semicolon/separator,
  redundant-parenthesis (§5.3), and option-controlled transformations.

## 6. PICO-8-specific rules and option behavior

### 6.1 Code-region and cart boundaries

- `.p8` formatting touches only `__lua__`/code-region lines; header, section
  delimiters, non-code sections, asset bytes, `#include` lines (whitespace/
  path verbatim), and loader-recognized `-->8` markers stay byte-for-byte
  untouched.
- Formatting must never create a recognized `#include` line, loader marker,
  or cart section delimiter; retain Phase 6 directive/marker/NUL/bare-CR
  normalization safeguards and re-check after edits.
- Included `.lua` files format as independent origin documents; cart formats
  all its code regions/tabs independently with indentation resetting at tabs.
- BOM preserved; final-newline state preserved exactly (no adding/removing a
  final newline); line-ending policy per §6.4.

### 6.2 Strings and quotes

- Short quoted strings normalize according to `quoteStyle`:
  - `autoPreferDouble`: choose double quotes unless that requires more
    escapes than single quotes (then single);
  - `autoPreferSingle`: mirror preference;
  - `forceDouble`/`forceSingle`: always target that quote style, escaping
    target quotes and unescaping unnecessary opposite-quote escapes.
- Escape handling: convert quote escapes when switching; remove unnecessary
  escapes of the non-delimiter quote; preserve all other valid Lua/P8SCII
  escapes (`\* \+ \- \| \# \^`, decimal, hex, `\z`, escaped newlines, etc.)
  verbatim and valid; never reinterpret escape bytes incorrectly.
- Long strings `[[...]]`/`[=[...]=]` are never requoted or changed; invalid
  or unterminated string tokens make their statement malformed (§6.11).

### 6.3 Call parentheses

- `callParentheses` modes apply to single-argument string/table call sugar:
  - `always` (default): parenthesize both forms, converting `f "x"` /
    `f{...}` / `t:m"x"` to `f("x")` / `f({...})` / `t:m("x")` (space rules
    applied);
  - `noSingleString`: omit parentheses for single string-literal argument
    calls and parenthesize single table-constructor argument calls (`f{...}`
    → `f({...})`);
  - `noSingleTable`: omit parentheses for single table-constructor argument
    calls and parenthesize single string-literal argument calls (`f "x"` →
    `f("x")`);
  - `none`: omit parentheses for both string and table single-argument calls;
  - `input`: preserve whether input used parentheses (otherwise format
    normally).
- Never remove parentheses when doing so changes parse/attachment or creates
  obscure chaining: followed by `.`/`:name`/call suffix on the call result,
  trailing comment inside parens, method/prefix ambiguity, or other StyLua
  guard cases. Omitted parentheses use one space between callee and string/
  table (`require "foo"`, `my_function { ... }`); parenthesized tables keep
  their usual table layout inside `(...)`.
- `?` print shorthand and single-line shorthand lines follow §6.9; call
  parentheses inside them normalize only when the shorthand line stays valid.

### 6.4 Line endings

- `lineEndings`:
  - `preserve` (default): keep exact original line endings per surviving
    line; when splitting a line, generated continuation lines inherit the
    source line's ending; when merging lines, keep the last source line's
    ending; generated lines without a source anchor use the preceding source
    line's ending, or the code region's dominant ending; bare CR bytes stay
    bare CR unless option explicitly normalizes; final-newline state kept
    exactly.
  - `unix`/`windows`: normalize line endings within code regions to `\n`/
    `\r\n` (including touched lines; final-newline state still preserved,
    never added/removed); `.p8` non-code bytes and delimiter lines remain
    byte-exact (mixed endings may remain outside code).
- BOM bytes preserved exactly on the first line; never added/removed.

### 6.5 Spaces after function names

- `spaceAfterFunctionNames`:
  - `never` (default): `function f(...)`, `function t:m(...)`, `f(...)`;
  - `definitions`: add one space before `(` for named function/method
    definitions (`function f (...)`, `function t:m (...)`), none for calls;
  - `calls`: add one space before `(` for function/method calls
    (`f (...)`, `t:m (...)`), none for definitions;
  - `always`: both.
- Anonymous `function(...)` has no name and is unchanged; call-sugar
  arguments are governed by §6.3.

### 6.6 Block newline gaps

- `blockNewlineGaps = never` (default) removes blank lines at the start/end
  of blocks (`then`/`do`/function body open, before `end`/`until`/`else`/
  `elseif`); `preserve` retains one blank line at those edges when present.
  Blank-line runs elsewhere collapse to one per §5.6. Comments count as
  content, so gaps around comments are preserved per §5.6.

### 6.7 Collapse simple statements

- Applies only to standard Lua blocks, never to PICO-8 shorthand `if`/`while`
  or `?` lines. Never converts between shorthand and standard forms.
- Collapse a function body when it has no comments, no nested function, and
  is empty or contains a single simple statement/return that fits on one
  line at current indent; collapse a conditional (`if ... then ... end`)
  when it has no comments/else/elseif complexity and its single body
  statement fits on one line. Loops/blocks other than functions and simple
  conditionals are not collapsed.
- Modes: `never` (default) never collapses; `input` preserves whether the
  construct was single-line in input; `functionOnly` collapses eligible
  functions; `conditionalOnly` collapses eligible conditionals; `always`
  collapses both. Empty functions follow `input` only when input was
  single-line; other modes collapse empty functions when they fit width.
- If a collapsed form would exceed `columnWidth`, keep it multiline.

### 6.8 Require sorting

- `sortRequires = true` sorts blocks of consecutive top-level statements
  matching `local NAME = require(EXPR)` (single target, single expression,
  direct global `require` call only) lexicographically by `NAME` (byte/rune
  ascending, deterministic, case-sensitive).
- Only top-level block statements sort; never sort `#include` directives,
  cart tabs across boundaries, nested-block requires, or statements with
  multiple assignments/targets. `local require = require(...)`, non-require
  statements, blank lines, comment-only lines, ignore directives, labels,
  malformed statements, or blank-line gaps split blocks. Standalone leading
  comments at the start of a require block stay at the block start; trailing
  comments move with their require statement; comment-only lines between
  requires split blocks.
- Sorting is stable for equal names; sorting happens before layout printing
  and is included in AST verification canonicalization (§8.1).

### 6.9 PICO-8 shorthand and dialect rules

- **`?` print shorthand:** always one logical line; format inner spacing
  only (`?x`, `?"text"`, `?f(a, b)`); never break after `?` or inside its
  expression to satisfy width, never join/split across lines, never move
  text across its line boundary; over-width `?` lines stay over width.
  Nested `?`, `?` after shorthand/expr, and trailing comments stay valid.
- **Single-line `if`/`while` shorthand:** always one logical line; preserve
  shorthand form, condition parenthesization, same-line `elseif`/`else`
  chain, `do` in place of `then`, empty bodies/`;`, and body token order;
  normalize spacing only (`if (cond) stmt`, `while (cond) stmt`); never
  introduce newlines inside condition/body/chain and never convert to/from
  standard blocks.
- **Operators/literals:** compound assignments (`+=`, etc.), `!=`, `\`,
  memory operators (`@ % $`), binary/unary `~`/`%`, bitwise/rotate
  operators, labels/`goto`, and numeric literal spelling follow dialect and
  Phase 6 spacing rules (unary no space, binary/keyword one space).
- **Comments:** `//` is a line comment (`// comment`), never floor division;
  floor division is `\`.
- **Long strings/comments:** token bytes preserved exactly; line layout does
  not alter interior bytes; multiline token lines are handled as part of
  their statement/comment node, not wrapped as ordinary lines.
- **Call sugar:** string/table/method sugar stays syntactically valid under
  `callParentheses`; suffix/indexing attachment per dialect rules.

### 6.10 Ignore directives

- Ignore comments are line comments whose trimmed content is exactly
  `picolsp: ignore`, `picolsp: ignore start`, or `picolsp: ignore end`
  (optional whitespace between `--` and text; `//` spelling not accepted for
  directives).
- `-- picolsp: ignore` applies to the next formattable node (statement or
  table field) whose leading trivia contains it; that node and its attached
  trivia are emitted byte-for-byte unchanged.
- `ignore start` disables formatting until the next `ignore end` in the same
  block/scope; unmatched `ignore end` ignored; unmatched `ignore start`
  disables until the end of the current block/scope/code region. Directives
  never cross scope boundaries, `-->8` tabs, cart sections, or include
  boundaries; ignored spans and directive comment lines are preserved
  byte-for-byte; surrounding formatting resumes after the ignored span.
- Ignored/malformed spans are opaque to layout: no line joining/splitting
  across them, verification/idempotence still apply.

### 6.11 Malformed and incomplete input

- A **safe statement** is a statement CST node whose entire subtree contains
  no lexer/parser error tokens/nodes and whose source span maps wholly into
  one code region and does not overlap an ignored/malformed span.
- At each block level, format every safe statement sibling; leave each
  non-safe statement's source span byte-for-byte untouched (including its
  leading/trailing whitespace/comments inside that span). Safe siblings can
  be formatted even when an enclosing block has another malformed child, as
  long as block delimiters/structure are parseable; if a block header/closer
  is malformed, treat the containing statement as non-safe.
- Comments/blank lines between safe siblings follow §5.6; no edits may
  overlap or reorder malformed spans. Layout treats malformed spans as
  opaque hard-line blocks with their authored text, preserving their line
  structure and not joining adjacent lines into them.
- If no safe statement exists or formatting would change no bytes, return no
  edits (`[]` for LSP; CLI writes nothing) without error. Verification
  confirms original error spans remain and no new errors appear.

## 7. Options, configuration, and LSP behavior

### 7.1 `formatter` config section

`.picolsp.json` and the LSP `picolsp` settings section gain a `formatter`
object merged per leaf key; unknown keys/invalid values warn and fall back per
key (existing config behavior). Schema (`docs/schemas/picolsp.schema.json`)
allows only these keys:

| Key | Values | Default |
|---|---|---|
| `formatter.columnWidth` | integer 0–1000 (`0` = no width wrapping) | `80` |
| `formatter.lineEndings` | `preserve`, `unix`, `windows` | `preserve` |
| `formatter.quoteStyle` | `autoPreferDouble`, `autoPreferSingle`, `forceDouble`, `forceSingle` | `autoPreferDouble` |
| `formatter.callParentheses` | `always`, `noSingleString`, `noSingleTable`, `none`, `input` | `always` |
| `formatter.spaceAfterFunctionNames` | `never`, `definitions`, `calls`, `always` | `never` |
| `formatter.blockNewlineGaps` | `never`, `preserve` | `never` |
| `formatter.collapseSimpleStatement` | `never`, `input`, `functionOnly`, `conditionalOnly`, `always` | `never` |
| `formatter.sortRequires` | boolean | `false` |

Precedence (lowest to highest): built-in defaults < `.picolsp.json` < LSP
`picolsp` settings; per-request LSP `FormattingOptions` override only indent
(`tabSize`, `insertSpaces`; defaults 2 spaces, `insertSpaces=true`). No
`formatter` indent keys.

### 7.2 LSP formatting behavior

- Keep `documentFormattingProvider: true` and
  `documentRangeFormattingProvider: true`.
- **Document formatting:** format all eligible code regions of the requested
  document (`.p8`: all tabs/code regions independently; `.lua`: whole file);
  return `[]` if unchanged. Invalid/malformed units follow §6.11.
- **Range formatting:** convert LSP range to origin byte spans; format every
  complete statement (at any nesting depth) whose full origin span lies
  inside the requested range, respecting ignore directives/malformed/unsafe
  boundaries; partially intersected statements/table fields/conditions are
  left untouched. Empty/whitespace-only selection with no complete statement
  returns `[]`. Return sorted non-overlapping edits within the range only.
- **Budget refusal (§8.3):** apply the formulated range edits
  hypothetically to the origin document, reassemble full unit counts across
  cart tabs/includes, and refuse with `RequestFailed` (-32803) and the exact
  message in §8.3, returning no edits.
- **Verification failure:** `RequestFailed` (-32803) with
  `formatting verification failed: <detail>` and no edits.
- **Config changes:** workspace refresh picks up `.picolsp.json`/setting
  changes for subsequent requests; `FormattingOptions` apply per request.
- No on-type formatting, delta, or new capabilities.

### 7.3 Editor plugin formatting integration

Both owned plugins remain thin LSP adapters: formatting uses the server's
document/range formatting providers and `formatter.*` settings, with no
duplicated style logic. Only buffers attached to the PicoLSP client format
(including opted-in `lua` buffers per `lua_attachment`); other buffers/files
are untouched. Built-in editor formatting commands remain the only explicit
formatting entry points; no new plugin format commands or default keymaps are
added.

- **Neovim:**
  - Add setup option `format_on_save` (boolean, default `true`; invalid values
    error from `config.resolve`). `false` disables the save hook.
  - On attach, install a buffer-local abortable save hook (`BufWriteCmd` or
    equivalent) for attached buffers when enabled. Before writing, request
    `textDocument/formatting` synchronously (document-level, no range) from
    the PicoLSP client using buffer `FormattingOptions` (`tabSize`,
    `insertSpaces` from Neovim buffer settings via
    `vim.lsp.util.make_formatting_params`), apply returned `TextEdit`s, then
    perform the write preserving normal `:w`/`:w!` behavior.
  - If formatting fails (LSP error/`RequestFailed`, timeout, or malformed
    response), apply no write: keep the buffer modified, do not write the
    file, and show an error notification naming the failure. If no PicoLSP
    client is attached or `format_on_save=false`, perform the normal write
    unchanged.
  - Formatter options are passed through existing `settings.formatter` (the
    arbitrary `settings` table already maps to the server `picolsp` section),
    documented in the plugin README/config examples with tests covering
    pass-through/merge behavior.
  - Built-in `vim.lsp.buf.format()` (and range calls) remain available for
    manual document/selection formatting.
- **VS Code:**
  - Keep relying on the language client's standard formatting provider
    registration for `pico8`, `pico8-lua`, and attached `lua` documents;
    `editor.formatOnSave` (global, workspace, or language-specific) triggers
    formatting when enabled by the user, and built-in Format
    Document/Selection invoke document/range formatting. Do not add an
    extension-owned save listener or `picolsp.formatOnSave` setting; document
    how to enable/scope `editor.formatOnSave` for PicoLSP languages.
  - Expose all `formatter.*` keys in the extension's configuration schema and
    `settings.ts` (camelCase defaults/validation matching §7.1), include them
    in `mapServerSettings`, and in `readServerSettingsOverrides` only when
    explicitly configured so `.picolsp.json` precedence is preserved.
    Settings changes flow through normal configuration refresh (no server
    restart needed).
  - Formatting failures use VS Code's built-in format-on-save error behavior
    (standard client/LSP error notification; no custom save blocking).
- **Tests/docs:** Neovim unit tests for `format_on_save` config
  default/validation and integration tests for save formats attached files,
  disabled behavior, and failed formatting aborts write; VS Code unit tests
  for formatter setting mapping/overrides/defaults plus extension-host smoke
  coverage for document formatting and `editor.formatOnSave`; update plugin
  READMEs and settings tables.
- **Phase 10 extension (proposed):** [PHASE_10.md](PHASE_10.md) §9 extends
  the Neovim save hook with default-on `fix_on_save` running
  `source.fixAll.picolsp` before formatting, and documents VS Code built-in
  `editor.codeActionsOnSave` (`source.fixAll.picolsp`) alongside
  `editor.formatOnSave`; formatter provider semantics above remain pure.

## 8. Verification, budgets, and tests

### 8.1 Verification

Always run internally for both LSP and CLI (and accept `--verify` as an
explicit parity flag; verification cannot be disabled):

1. **Reparse:** lex/parse formatted output with the Phase 1 parser; for valid
   input, require zero syntax/lex errors; for malformed input, require the
   same original error spans and no new errors in formatted regions.
2. **Canonical AST equivalence:** compare input and output ASTs after
   canonicalizing allowed transformations: string literal values (decode
   escapes/quote style, long strings unchanged), call parentheses/string/
   table call sugar, table field separators/trailing comma, optional
   semicolons and parse-safe redundant parentheses; when `sortRequires` is
   enabled, apply sorting to the input AST before comparison. Numeric literal
   spelling must compare equal (no numeric normalization).
3. **Comment preservation:** every comment token text (including LuaCATS,
   `//`, long comments) appears in output with the same attachment/order
   relative to canonical AST nodes (ignored/sorted nodes handled per rules).
4. **Idempotence:** run formatting again on the output; require byte-for-byte
   equality.
5. **Non-code/line-ending/BOM/final-newline invariants:** verify per §6.1 and
   §6.4, including no new directives/markers/section delimiters.
6. **Budget counts:** compute token and character counts for the final unit
   before accepting edits.

On any failure: no edits/writes; LSP `RequestFailed` (-32803), CLI error
exit 2 with message on stderr.

### 8.2 Display width

- Compute display columns as: indentation expands tabs to next tab stop using
  effective `tabSize`; each Unicode codepoint counts 1; recognized P8SCII
  canonical glyph sequences count 1; other bytes/codepoints count 1 per
  codepoint; line endings count 0. Comments/long strings are measured like
  other text on the line but never wrapped/reflowed internally.

### 8.3 Budget refusal

- Compute both token and character counts for the complete hypothetical unit
  (assembled cart tabs/includes for cart-context requests; standalone file or
  whole code region unit as applicable) using Phase 1 counting and Phase 2
  assembly.
- If a metric was within its limit before formatting and the formatted unit
  exceeds that limit, refuse the entire request with `RequestFailed` (-32803)
  and no edits. Apply independently per metric; if already over limit before
  formatting, allow formatting for that metric. Crossing the warning
  threshold alone never refuses.
- Exact messages:
  - character only: `formatting would exceed PICO-8 character limit: <new> / <limit>`
  - token only: `formatting would exceed PICO-8 token limit: <new> / <limit>`
  - both: `formatting would exceed PICO-8 limits: tokens <newTokens> / <tokenLimit>, characters <newChars> / <charLimit>`
- CLI: same checks; refusal is an error (exit 2, message on stderr, file not
  written); `--check` also treats a refusing file as an error rather than a
  diff.

### 8.4 Fixtures, tests, benchmarks, and docs

- **Fixtures:** extend `testdata/formatting/` with Phase 9 slugs covering all
  dialect constructs, wrapping at 80 columns and width boundaries, tables/
  calls/functions/conditions/comments/LuaCATS/blank lines, every option value,
  ignore directives, require sorting, malformed valid-siblings cases, range
  statements, line endings/BOM/final newline, cart tabs/sections/includes,
  budget token/char refusal, and CLI `--check` outputs (standard/unified/JSON/
  summary). Golden files store expected formatted bytes/token counts and
  errors.
- **Unit tests:** spacing/layout table for every PICO-8 construct and
  shorthand; Doc IR group/printer fit behavior; display-width metric; quote
  escape conversion; call-parenthesis guards; collapse/gaps/sort/ignore;
  malformed safe-statement selection; range statement boundaries; budget
  math/message selection; verification failure/normalization; idempotence
  property table; config parsing/merge/schema; EditorConfig mapping; CLI
  flags/discovery/globs/ignore/exit codes/diffs/stdin/verify.
- **Fuzz:** run format on arbitrary valid/invalid inputs with all option
  combinations: no panic, safe output, idempotent, verification-passing when
  returning output.
- **Benchmarks:** max-size cart/format document, range formatting, verification
  overhead; update Phase 8 baseline/gates as needed.
- **Real-editor smoke:** Neovim and VS Code headless formatting/range/error
  paths, including format-on-save (Neovim default enabled + failure abort;
  VS Code `editor.formatOnSave` + formatter settings pass-through); generic
  LSP integration tests for config/budget/capabilities.
- **Docs:** rewrite [formatting.md](formatting.md) to stable Phase 9 rules,
  update `CONFIGURATION.md`, config spec/schema, `CLI.md`, `README.md`,
  `TROUBLESHOOTING.md`, `AGENTS.md`, `CHANGELOG.md`, `BACKLOG.md` as needed,
  and add StyLua acknowledgment/parity table.

## 9. CLI behavior (`picolsp format`, full StyLua parity)

### 9.1 Command and inputs

- `picolsp format [OPTIONS] [PATH]...` formats explicit files/directories or
  `-` for stdin; with no paths, error (`no files provided`, exit 2).
- Supported files: `.p8` text carts and `.lua` files. `.p8.png`/`.p8.rom` are
  unsupported (explicit path → clear error, exit 2; traversal skips them).
- Stdin `picolsp format -` reads stdin and writes formatted bytes to stdout
  (unless `--check`); `--stdin-filepath <path>` supplies config/ignore/
  extension context; without it stdin is treated as standalone PICO-8 Lua.
- Explicit file paths are formatted regardless of ignore/glob rules unless
  `--respect-ignores` is set. Directory traversal defaults to globs
  `**/*.p8` and `**/*.lua`; `--glob` replaces defaults (repeatable, `!`
  negation supported, applied to paths relative to cwd/root); hidden
  files/directories skipped unless `--allow-hidden`; VCS ignore files
  skipped unless `--no-ignore-vcs`; `.picolspignore` (gitignore syntax)
  respected during traversal and when `--respect-ignores` applies to
  explicit paths.
- `--num-threads <n>` (default logical CPU count, min 1) formats files in
  parallel; output/diffs/errors are emitted deterministically in sorted path
  order. `--verbose`/`-v` logs diagnostics to stderr. `--color
  <always|auto|never>` controls colored diffs.

### 9.2 Options

Formatting options (CLI flags override config/EditorConfig; values
case-insensitive CLI-side):

- `--column-width <n>`; `--line-endings <preserve|unix|windows>`;
  `--indent-type <spaces|tabs>`; `--indent-width <n>`;
  `--quote-style <autoPreferDouble|autoPreferSingle|forceDouble|forceSingle>`;
  `--call-parentheses <always|noSingleString|noSingleTable|none|input>`;
  `--space-after-function-names <never|definitions|calls|always>`;
  `--block-newline-gaps <never|preserve>`;
  `--collapse-simple-statement <never|input|functionOnly|conditionalOnly|always>`;
  `--sort-requires`;
- range: `--range-start <byte>`, `--range-end <byte>` (inclusive byte offsets
  in the origin document; start-only formats to EOF, end-only from 0;
  complete statements fully inside the range only, partial statements
  untouched; ignored/malformed/budget rules apply);
- config: `--config-path`/`-f <file>` (explicit `.picolsp.json`; parse errors
  exit 2; overrides discovery), `--search-parent-directories` (search above
  cwd/VCS root to filesystem root and `$XDG_CONFIG_HOME/picolsp/`,
  `$HOME/.config/picolsp/` for `.picolsp.json` when enabled),
  `--no-editorconfig` (disable EditorConfig fallback);
- behavior: `--check`/`-c`, `--output-format
  <standard|unified|json|summary>`, `--verify` (accepted; verification is
  always on), `--respect-ignores`, `--allow-hidden`, `--no-ignore-vcs`,
  `--num-threads`, `--verbose`, `--color`.
- No `--syntax` flag: PICO-8 0.2.7 dialect is fixed; unknown flags/options
  exit 2 with usage error.

### 9.3 Configuration discovery and EditorConfig

- Config resolution per file: explicit `--config-path`; else `.picolsp.json`
  found per picolsp's existing CLI discovery convention (walk upward from the
  file's directory to the nearest VCS boundary/filesystem root and use the
  outermost `.picolsp.json` in that range per `CONFIGURATION.md`), with
  `--search-parent-directories` extending above the VCS/cwd root; else if
  `--no-editorconfig` not set, apply `.editorconfig` to built-in defaults;
  else built-in defaults. CLI formatting flags override resolved config.
- `.editorconfig` support (case-insensitive values): standard keys
  `end_of_line` (`lf`/`cr` → unix, `crlf` → windows), `indent_style`
  (`space`/`tab`), `indent_size` (integer or `tab` → `tab_width`),
  `tab_width` (integer), `max_line_length` (integer or `off` → unlimited
  width); picolsp extension keys `picolsp_quote_style`,
  `picolsp_call_parentheses`, `picolsp_space_after_function_names`,
  `picolsp_collapse_simple_statement`, `picolsp_block_newline_gaps`,
  `picolsp_sort_requires` with the §7.1 values. Mirror StyLua's behavior of
  applying EditorConfig only when no `.picolsp.json`/explicit config is
  found.

### 9.4 Check mode, output formats, and exit codes

- `--check` never writes files. Exit `0` if all files formatted; exit `1` if
  any file differs; exit `2` for errors (bad args/config, unsupported file,
  IO, verification failure, budget refusal, parse of stdin errors if any).
  Normal mode writes changed files (preserving file permissions) and exits
  `0`; stdin mode writes formatted output to stdout.
- `--output-format` with `--check`:
  - `standard` (default): human-readable colored line diffs with file header
    `Diff in <path>:` (context hunks; `--color` controls ANSI);
  - `unified`: unified diff (`--- old` / `+++ new`);
  - `json`: JSON Lines, one object per unformatted file:
    `{"file":"<path>","mismatches":[{"originalStartLine":0,"originalEndLine":0,"expectedStartLine":0,"expectedEndLine":0,"original":"...","expected":"..."}]}`
    (0-based inclusive line indices; newline-delimited lines);
  - `summary`: one path per unformatted file.
- Non-standard `--output-format` requires `--check` (error exit 2
  otherwise). Empty diff output for already-formatted files.
- CLI writes only when formatting succeeded and differs from input; errors
  leave files untouched.

## 10. Implementation work packages

1. **Core layout/Doc IR + origin mapping:** extend `internal/format` with Doc
   IR/printer, width metric, options struct, line-ending generation, origin
   edit mapping, comment/trivia attachment scaffolding, safe-statement
   detection; keep Phase 6 code available/covered during transition.
2. **PICO-8 style rules:** implement blocks/spacing/wrapping/tables/calls/
   conditions/comments/LuaCATS/blank lines/semicolons + all shorthand and
   dialect rules (§5–§6.9); add golden fixtures.
3. **Transforms and policies:** quote style, call parentheses, function-name
   spacing, block gaps, collapse, require sorting, ignore directives, range
   whole-statement selection, malformed sibling formatting (§6.2–§6.11).
4. **Verification + budget:** canonical AST comparison, comment/invariant
   checks, idempotence, token+char budget refusal/messages, LSP error paths;
   fuzz/benchmarks.
5. **Config/editor integration:** `internal/config` formatter section,
   schema/docs, EditorConfig parser, LSP handlers/range/budget updates,
   plugin settings pass-through tests.
6. **CLI `picolsp format`:** `cmd/picolsp/format.go` flags, discovery/walker/
   ignore/globs, parallel execution, check/diff output formats, stdin,
   ranges, exit codes, help/usage and CLI tests.
7. **Docs/verification closeout:** rewrite `formatting.md`, update
   `CONFIGURATION.md`, `CLI.md`, `README.md`, `TROUBLESHOOTING.md`,
   `AGENTS.md`, `CHANGELOG.md`, acknowledgment/parity table; real-editor smoke
   checks and CI/benchmark baseline refresh.
8. **Editor plugin formatting:** add Neovim `format_on_save`
   default-enabled abortable save hook and tests/docs; add VS Code
   `formatter.*` settings mapping/tests and built-in
   document/range/`editor.formatOnSave` integration coverage/docs; keep
   built-in commands only and no custom VS Code save listener.

## 11. Exit criteria

- All §3 parity rows implemented (or the explicit deviations documented),
  with every PICO-8 construct/shorthand and all options covered by golden
  fixtures and tests.
- Formatting is deterministic/idempotent; verification (reparse, canonical
  AST equality, comment/invariant checks) passes for all accepted inputs;
  malformed inputs format valid siblings only; cart/include/tab/line-ending/
  BOM/final-newline invariants hold.
- Both budget limits refuse with exact messages per §8.3; LSP document/range
  formatting and CLI full surface match §7/§9; exit codes and diff formats
  tested.
- Docs/config/schema/CLI docs updated; StyLua acknowledgment/parity table
  present; no StyLua code/fixtures copied; real-editor smoke and CI gates
  pass without regressions in other LSP features.
- Neovim and VS Code editor formatting/format-on-save behavior in §7.3 is
  implemented and tested (including Neovim save abort on formatting failure,
  VS Code `editor.formatOnSave`/formatter settings pass-through docs).

## 12. Follow-up candidates (deferred)

These token-count edge cases are recorded for potential later formatter
changes. Current normative rules and defaults above remain unchanged for
now. [PHASE_10.md](PHASE_10.md) §6 proposes resolving both candidates once
Phase 10 lands: `callParentheses` default becomes `none`, and unary
sign/numeric-literal adjacency becomes an atomic formatter invariant. Until
then, the Phase 9 defaults below describe the current implementation
baseline.

- **Unary sign-folding guard:** PICO-8 folds unary `-`/`~` into an immediately
  adjacent numeric literal (`TOK-001`/`TOK-002`). Inserting whitespace or a
  newline between them raises the token count by 1 (`a=-3` is 3 tokens;
  `a=- 3` and `a=-\n3` are 4), and AST verification cannot detect this because
  the AST is equivalent. Current rules forbid a same-line space and
  formatting `a=- 3` → `a=-3` reduces tokens, but layout rules do not
  explicitly make unary operator + operand/numeric literal unbreakable.
  Follow-up candidate: make that pair unbreakable (never insert whitespace/
  newline between them) and/or add a post-format folded-sign adjacency check
  or token-delta tracking.
- **Call-parenthesis token increases:** default `callParentheses = always`
  deliberately adds an opening `(` token (+1 per conversion) for string/table
  call sugar (`f "x"` → `f("x")`, `f{...}` → `f({...})`, `t:m"x"` →
  `t:m("x")`). Other non-`input` modes can add parentheses to the opposite
  call form; `quoteStyle`, separators, layout, and sorting do not change
  token counts (commas/semicolons/closers/comments/whitespace are free;
  strings stay one token). Verification canonicalizes call parentheses and
  budget refusal only triggers at the 8192-token limit, so under-limit token
  increases are allowed. Follow-up candidate: token-delta reporting/warning,
  CLI/LSP visibility, or reconsidering `input` for token-sensitive projects;
  default stays `always` for now.
- **Shift-operator adjacency quirk:** malformed `<<`/`>>` plus a directly
  adjacent two-character operator (`a>>-=1` = 5 tokens vs `a>> -=1` = 4) is
  only reduced by operator spacing, and malformed statements are left
  untouched by §6.11; no token-adding path is expected. Revisit only if
  verification/tests expose one.

## Change log

- 2026-12-24: Initial draft spec and open questions.
- 2026-12-24: Resolved all open questions and fleshed out normative rules,
  options/config, verification/budgets, full CLI parity, work packages, and
  exit criteria.
- 2026-12-24: Recorded deferred formatter token-count follow-up candidates
  (§12); no normative/default changes.
- 2026-12-24: Added editor plugin formatting/format-on-save scope (§1, §7.3,
  §8.4, work package 8, exit criteria): Neovim default-on abortable
  format-on-save, VS Code built-in `editor.formatOnSave` and formatter
  settings pass-through, built-in commands only.
