# LuaCATS Annotation Completion Specification

**Status:** Stable (implemented)
**Target PICO-8 version:** 0.2.7
**Related docs:** [types.md](types.md), [PHASE_4.md](PHASE_4.md),
[PHASE_3.md](PHASE_3.md), [linting.md](linting.md),
[PROTOCOL.md](../PROTOCOL.md), [IDEA.md](../IDEA.md)

## 1. Scope

Extend standard LSP completion to LuaCATS doc comments. Completion covers:

- supported annotation tag names after `---@`;
- subject names for annotations that reference a declaration (`@param`,
  `@field`, `@cast`);
- type-expression values in annotation type positions (primitives, declared
  classes/aliases/enums, active type parameters, and the `fun` function-type
  snippet);
- directive kinds and diagnostic codes for `@diagnostic`.

The feature uses standard `textDocument/completion` only. No new LSP requests,
custom protocol methods, configuration keys, or diagnostics are introduced.
The only LSP capability change is adding `@` to
`completionProvider.triggerCharacters` (see §2).

Out of scope:

- completion in non-doc comments, long comments, strings, or annotation
  descriptions;
- completion for literal types (`true`/`false`, numeric literals, quoted string
  literals);
- completion for unsupported/deferred LuaCATS tags;
- annotation quick fixes, signature help, or formatting.

## 2. Triggering and document gating

- `completionProvider.triggerCharacters` becomes `[".", ":", "@"]` so editors
  can request completion immediately after typing `---@`. Completion must also
  work on explicit completion requests without relying on the trigger
  character. Requests triggered by `@` outside an annotation context (for
  example PICO-8's `@` memory-read operator in code) return no items; explicit
  completion requests retain normal code completion behavior.
- Annotation completion is gated to `---` line comments in analyzed Lua code
  regions:
  - `---` indented inside a Lua code region is recognized;
  - `--` comments, `----` non-doc comments, and `--[[...]]`/`--[=[...]=]` long
    comments are not annotation contexts;
  - cart non-code sections, suppressed include-marker spans, and
    non-contributing regions keep existing suppression behavior.
- A doc line may contain optional horizontal whitespace between `---` and `@`,
  matching `NewDocLine`/`ParseDocLines` behavior. Only the current single-line
  comment token is considered; annotations cannot span long comments.
- Context detection must be best-effort over incomplete text and must not
  require `ParseDocInfo`/`ParseDocLines` success. A malformed or partial line
  still gets completion where a context is recognizable.
- Existing glyph (`p8-*`) completion remains available in doc prose and other
  non-annotation text. Inside a recognized annotation position, annotation
  completion takes precedence over glyph completion.

## 3. Annotation context model

A lightweight scanner over the current doc-comment line identifies:

1. **Tag slot:** line start (after `---` and whitespace) through `@` plus an
   optional partial tag name.
2. **Subject slot:** the declaration-name position of tags that reference a
   source declaration.
3. **Type slot:** any type-expression position allowed by the tag grammar,
   including nested type expressions.
4. **Directive slot:** directive kind or diagnostic-code list for
   `@diagnostic`.
5. **Description/prose:** no annotation completion.

The scanner tracks enough of the type grammar to distinguish free-form names
from type positions: delimiters for generic arguments `<...>`, table shapes
`{...}`, function types `fun(...)`, indexer brackets `[...]`, and parentheses;
`:` boundaries for parameter/field names; `|` union separators; and postfix
`?`/`[]` markers.

| Tag | Syntax / slots with completion |
|---|---|
| `@class` | `Name[<T[: Constraint], ...>][: Parent]`: class and generic parameter names are free-form; `Constraint` and `Parent` are type slots. |
| `@field` | `[visibility] name? Type` or `[visibility] [Key][:] Value`: `name` is a field-name slot; `Key`, `Type`, and `Value` are type slots. |
| `@type` | `Type`: type slot. |
| `@alias` | `Name Type`: alias name is free-form; `Type` is a type slot. |
| `@enum` | `Name [Type]`: enum name is free-form; optional `Type` is a type slot. |
| `@param` | `name? Type` or `[name] Type`: `name` is a parameter-name slot; `Type` is a type slot. |
| `@vararg` | `Type`: type slot. |
| `@return` | `[...] Type`: type slot (after optional variadic `...`). |
| `@overload` | `fun(...)`: type slots inside a function type; parameter names before `:` and field names before `:` are free-form. |
| `@generic` | `T[: Constraint][, U[: Constraint] ...]`: generic names are free-form; constraints after `:` are type slots. |
| `@cast` | `name Type`: `name` is an in-scope value-name slot; `Type` is a type slot. |
| `@deprecated` | optional message: description/prose, no completion. |
| `@meta` | no arguments; no completion after the tag. |
| `@diagnostic` | directive kind and diagnostic-code slots (§7). |

Unsupported/deferred tags (such as `@module`, `@package`, `@source`,
`@operator`, visibility tags, `@see`, `@nodiscard`, or inline `--[[@as T]]`)
are not offered in the tag slot and produce no payload completion.

## 4. Tag-name completion

In the tag slot after `---@` or `--- @`:

- Offer only supported tags listed in §3. Filter by case-sensitive prefix typed
  after `@`; an empty prefix after `@` offers all supported tags.
- Item shape:
  - label: `@param`;
  - filter text: `param` (without `@`);
  - replacement span: from the `@` through the cursor, replacing the partial
    tag name while preserving preceding `---` and whitespace;
  - insert text: `@tag` plus one trailing space for tags that accept
    arguments; `@meta` inserts `@meta` without a trailing space. If horizontal
    whitespace already follows the replaced partial tag, do not add another
    trailing space;
  - kind: keyword (`CompletionItemKindKeyword`);
  - detail: concise syntax summary (for example `@param name type`);
  - documentation: short summary of the tag semantics, linking to
    `types.md`.
- Sort deterministically, with context-relevant tags ranked first without
  hiding other supported tags (for example function/declaration blocks rank
  `@param`/`@return`/`@overload`/`@generic`/`@type`, class/enum blocks rank
  `@field`, standalone lines rank `@cast`/`@diagnostic`, and general type
  declarations remain available).
- Do not offer tag completion once the line is in a payload/type/description
  slot.

## 5. Subject-name completion

Subject-name completion applies only in the declaration-name slot of the
corresponding tag. Candidate names replace the partial subject token before the
cursor; optional markers (`?`, surrounding `[...]`, visibility prefixes) are
preserved.

### 5.1 `@param`

- Complete syntactic parameter names of the attached function target:
  `function f(...)`, `local function f(...)`, `f = function(...)`,
  method/table-member function declarations, and function expressions in
  table-constructor fields.
- Preserve source declaration order. Include `...` when the target has a
  vararg parameter. Do not include the implicit `self` parameter of a colon
  method (only explicitly written parameters are valid `@param` names).
- Omit parameters already named by another `@param` tag in the same contiguous
  doc block. If the cursor is editing an existing `@param name`, include that
  tag's current name as a candidate.
- If no function target can be resolved, return no parameter-name items.
- Item kind: variable (`CompletionItemKindVariable`), detail `parameter` plus
  the resolved type where available.

### 5.2 `@field`

- When the doc block is attached to a table constructor or an assignment/local
  declaration whose RHS is a table constructor, complete the table's static
  field keys:
  - identifier keys (`name = ...`);
  - decoded static string keys (`["name"] = ...`).
  - Exclude numeric/array fields and dynamic key expressions.
- Preserve source key order. Omit keys already declared by another `@field`
  tag in the same contiguous doc block; when editing an existing `@field name`,
  include that tag's current name.
- Applies after an optional tolerated visibility prefix (`public`, `private`,
  `protected`, `package`).
- If the attached target has no statically known table keys, or is not a
  table-constructor target, return no field-name items (new field names remain
  free-form).
- Item kind: field (`CompletionItemKindField`), detail `table field`; include
  inferred key type/documentation when available.

### 5.3 `@cast`

- Complete value names visible at the directive position: locals, parameters,
  loop variables, globals, and meta globals, respecting lexical shadowing and
  the symbol index's visibility rules. Include implicit `self` inside colon
  methods if it is in scope.
- Do not offer keywords, builtins that are not value bindings, or type-only
  names (classes/aliases/enums/type parameters).
- Sort nearest lexical scope first, then globals/meta globals, preserving
  declaration order within a group.
- Item kind: variable/constant according to binding kind; detail shows the
  binding kind and resolved type.

## 6. Type-expression completion

In every type slot identified in §3, offer:

### 6.1 Primitive and keyword types

- Exact primitives: `nil`, `boolean`, `number`, `string`, `table`, `function`,
  `thread`, `any`, `unknown`.
- Never offer internal `error`.
- Kind: keyword; detail/documentation gives a short type description using the
  same terminology as `types.md` (including PICO-8's single `number` type,
  permissive `any`, and opaque `unknown`).
- `fun` function-type snippet:
  - label `fun`;
  - kind snippet (`CompletionItemKindSnippet`), `InsertTextFormat` snippet;
  - insert text `fun(${1:a: any}): ${2:any}`;
  - detail `function type`;
  - offered wherever a type expression is allowed; in `@overload` function
    types, rank `fun` before named types.
- Literal types (`true`, `false`, numeric literals, quoted string literals) are
  not offered.

### 6.2 Declared named types

Offer named types from the current analysis snapshot's type namespace:

- inline cart classes, aliases, and enums declared anywhere in the unit
  (forward type declarations included);
- configured meta-file classes, aliases, and enums;
- catalog-provided types/aliases, including qualified names such as
  `pico8.color`, `pico8.button`, `pico8.stat`, and `pico8.extcmd`;
- active generic type parameters: `@generic` parameters in the same doc block
  and generic parameters of the current/enclosing class declaration.

Rules:

- Type namespace only; value symbols, table fields, functions, and globals are
  not offered unless they are also declared as types.
- Qualified names use the dotted identifier form; match against the full
  qualified name prefix (for example `pico` and `pico8.c` complete toward
  `pico8.color`) and replace the entire typed qualified token.
- Deduplicate by name using type-checking precedence: inline > meta > catalog;
  the winning declaration supplies detail/documentation/location.
- Details distinguish `class`, `alias`, `enum`, and `type parameter`; include
  declaration summary documentation and origin location when available.
  Catalog types retain catalog/manual documentation and have no user-modifiable
  definition location.
- Do not suggest type names inside string/number literal types, after a
  completed type followed by whitespace/description text, or in free-form
  declaration positions such as field/parameter/generic names.

### 6.3 Matching, replacement, and ranking

- Match candidates by case-sensitive prefix of the partial identifier/qualified
  name ending at the cursor; empty prefix offers all visible candidates.
- Replacement span covers the partial type token ending at the cursor and
  excludes trailing `?`, `[]`, `|`, `<`, `>`, `}`/`]`/`)`, and surrounding
  whitespace.
- Preserve nested delimiters and punctuation already present in the line.
- Deterministic ranking: active type parameters from the current doc
  block/enclosing class → inline cart types → meta types → catalog types →
  primitives → `fun` snippet (except `@overload`, where `fun` ranks first).
- The completion result is complete (no pagination); `IsIncomplete` is false.

## 7. `@diagnostic` value completion

For `@diagnostic` lines:

- After the tag and whitespace, complete directive kinds:
  `disable`, `enable`, `disable-next-line`, `disable-line`.
- After `:` or a comma in the code list, complete diagnostic codes recognized
  by the diagnostic-suppression system:
  - all stable type/annotation diagnostic codes and lint diagnostic codes
    documented in `types.md`/`linting.md`;
  - `all` only when the code list is still empty (it cannot be combined with
    other codes).
- Exclude non-suppressible syntax/budget/cart diagnostic codes.
- Deduplicate and sort codes alphabetically; detail shows the current
  severity/enabled state when known from configuration.
- Replacement spans cover the partial directive kind or code token; colon/comma
  separators and existing whitespace are preserved.

## 8. Completion item and replacement semantics

- All items follow existing completion `ReplaceURI`/`ReplaceSpan` origin
  mapping and use the cursor-relative partial-token replacement rule; text
  edits never touch outside the doc comment token.
- LSP kinds:

| Completion context | Internal kind | LSP kind |
|---|---|---|
| Tags, primitives, directive kinds/codes | `keyword` | Keyword |
| `fun` snippet | `snippet` | Snippet |
| Classes and aliases | `class` | Class |
| Enums | `enum` | Enum |
| Type parameters | `type-parameter` | TypeParameter |
| Parameters/variables in subject slot | `variable` (or `constant`) | Variable / Constant |
| `@field` names | `field` | Field |

- Items include stable `SortText` preserving the ranking rules above,
  `FilterText` without the annotation `@` prefix for tags, and `InsertText`
  matching the replacement semantics.
- Annotation completion is always enabled with standard completion; it has no
  config key and does not change token/character counting.

## 9. Attachment, targets, and snapshot behavior

- Reuse the existing contiguous doc-block attachment rules from `types.md`
  unchanged. Completion considers the whole contiguous `---` block around the
  cursor (lines before and after) when collecting existing annotations,
  duplicate exclusions, generic parameters, and the attached target.
- The current incomplete cursor line is included in the block attempt
  best-effort and must not prevent scanning the block or locating a target.
- Targets are resolved using the parser tree/doc attachment map where possible:
  function declarations/expressions for `@param`; table-constructor
  assignments/fields for `@field`.
- Tag/type/directive completion works even when no attached target exists
  (for example standalone doc comments or meta banner blocks). Only
  target-dependent subject-name completion returns an empty list.
- Results use the existing immutable unit snapshot (`TypeEnv`, `SymbolIndex`,
  parser tree, origin source map); no new source parse or background cache is
  required. Repeated include expansions/multiple parent contexts follow normal
  completion merge/dedup/origin-mapping behavior.
- Positions use the existing LSP position codec (UTF-16/UTF-8 negotiation) and
  CRLF/BOM/source-map handling; no annotation-specific encoding logic.

## 10. Edge cases and suppression

- Suppress annotation completion in annotation descriptions/prose after the
  payload, in plain `--` comments, in `----` comments, and in long comments.
- Malformed/incomplete annotations produce best-effort completion without
  emitting diagnostics or altering document state.
- `@field public <cursor>` and `@field public x <cursor>` preserve the
  visibility prefix and position name/type slots correctly.
- `@field [<cursor>]` and `@field [string] <cursor>` treat the indexer key and
  value as type slots, not field-name slots.
- `@class Foo : <cursor>` and `@class Foo<T: <cursor>>` use type completion;
  `@class <cursor>` remains free-form; after `@generic T, <cursor>` a new
  generic declaration name is free-form.
- `@param ... <cursor>` and `@return ... <cursor>` treat `...` as syntax, not
  an identifier to replace.
- `@diagnostic disable: <cursor>` offers codes; after an existing comma only
  additional codes are offered; `all` disappears once codes exist.
- Existing `p8-*` glyph completion keeps working in doc prose and non-annotation
  lines, but annotation tag/type/directive slots suppress glyph aliases.
- No completion is offered inside non-code cart sections, included-file
  suppressed spans, or unsupported binary cart units.

## 11. Architecture and integration

- `internal/luacats`: expose supported-tag metadata (tag names, detail syntax,
  summary documentation, argument shape) as the single source of truth shared
  with parsing/validation where practical.
- `internal/analysis`: add an annotation-completion scanner and item builder
  invoked from `Unit.CompleteAt`/`SymbolIndex.completeAt` before generic
  comment suppression:
  - line scanner determines tag/payload slot and partial replacement token;
  - target resolver uses parser tree/doc attachment for function parameters
    and table keys;
  - subject resolver uses `SymbolIndex` scopes and binding metadata;
  - type resolver reads `Unit.TypeEnv` classes/aliases/enums/layers plus active
    doc/class generic parameters;
  - diagnostic code resolver reads the existing type/lint diagnostic catalogs
    and config severity state.
- `internal/lsp`: append `@` to completion trigger characters, add kind mapping
  for enum/type-parameter if introduced, and reuse the existing completion
  response conversion/text-edit path. Update `PROTOCOL.md` for the trigger
  character and document the capability expectation in editor-plugin docs.
- Add a cross-reference from `types.md` §7 and this spec to each other; no
  config schema changes (`docs/schemas/picolsp.schema.json` unchanged).

## 12. Test and acceptance criteria

Tests must cover:

- unit scanner contexts: tag, subject, type, directive, nested delimiters,
  prose suppression, whitespace, CRLF, incomplete lines;
- tag completion labels/filter/replacement/insertion and supported-tag-only
  filtering;
- `@param` attached-function params (plain/local/function-expression/method,
  vararg `...`, duplicate exclusion, no-target empty);
- `@field` attached table keys (identifier/string keys, visibility prefix,
  indexer type slots, duplicate exclusion, non-table empty);
- `@cast` scoped locals/params/globals/meta globals and shadowing;
- type completion primitives, exact exclusion of `error`/literal types,
  `fun` snippet, inline/meta/catalog classes/aliases/enums, dotted catalog
  names, generic/class type parameters, precedence dedupe, docs/kinds/ranking;
- `@diagnostic` directive kind/code/`all` behavior and exclusion of
  non-suppressible codes;
- origin/source-map behavior in `.p8` carts, included `.lua`, standalone
  `.lua`, meta contexts, repeated includes, UTF-16/UTF-8 LSP positions;
- existing completion behavior in comments/prose/glyph aliases and code
  member/name completion unchanged;
- completion capability triggerCharacters updated to `[".", ":", "@"]` and
  corresponding protocol tests/docs.

A representative golden completion fixture should live under
`testdata/symbols/annotation-completion/` and cover tag, subject, and type
completion queries. The implementation must pass the repository checks
(`go test ./...`, race tests, vet, lint, and script/LSP fixture checks) without
changing token/character counts or formatting behavior.
