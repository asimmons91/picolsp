# Phase 3 — API Catalog and Core Language Intelligence

**Status:** Stable (Phase 3 implemented; API-* probe gates verified)
**Phase:** 3
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_0.md](PHASE_0.md), [PHASE_1.md](PHASE_1.md),
[PHASE_2.md](PHASE_2.md), [quirks.md](quirks.md),
[dialect.md](dialect.md)

## 1. Purpose and scope

Phase 3 adds everyday language intelligence on top of the Phase 2 server:

- the hand-curated, embedded PICO-8 0.2.7 API catalog authored as LuaCATS
  definition files plus a validated JSON manifest;
- symbol analysis over the assembled cart program (lexical scopes, globals,
  functions, static table members, API globals/shadowing) and document symbols;
- completion (API + user symbols), hover (API docs/signatures + user symbols +
  lightweight doc-comment display), signature help for API functions,
  go-to-definition for user symbols, and document symbols;
- tests, snapshots, and baseline benchmarks.

**Boundaries:** Phase 1 lexer/parser/counting and Phase 2 cart/assembly/LSP
foundation are unchanged except where extended below. Phase 3 does **not**
implement full LuaCATS/type checking (Phase 4), workspace-wide
index/references/rename/workspace symbols (Phase 5), semantic tokens/
formatting/inlay hints/folding/code actions (Phase 6), or plugins (Phase 7).
Documentation/annotation parsing in Phase 3 is display-only; the full
annotation parser and type system arrive in Phase 4.

**Probe gates:** identifier case matching was resolved in Phase 1 (`ID-001`
through `ID-004` in `quirks.md`). API behavior semantics (`API-*` rows added
to `quirks.md`: optional-arg defaults, return arity/types, accepted argument
shapes, callback names, string-method availability) were probe-verified before
catalog/behavior claims became `stable`; `API-001` established that PICO-8
0.2.7 has no string metatable, no `string` global, and no colon string methods.

## 2. Packages and data model

New/extended packages under `internal/`:

| Package | Responsibility |
|---|---|
| `internal/catalog` | Embedded catalog data (`//go:embed`), LuaCATS catalog loader, manifest schema/types, validation, lookup API, coverage tests |
| `internal/luacats` | Shared LuaCATS annotation/type-expression parser foundation (Phase 3 implements the annotation/type subset needed by catalog + hover scanner; Phase 4 expands full semantics) |
| `internal/analysis` | Extends Phase 2 `analysis.Unit` with symbol tables/scopes, static member sets, completion/hover/signature/definition/document-symbol query functions |
| `internal/lsp` | New handlers/capabilities: completion, hover (symbols), signature help, definition, document symbols |

No LSP types in `catalog`, `luacats`, or `analysis`; `internal/lsp` adapts
byte/line positions via Phase 2 conversion.

### 2.1 Catalog representation

- Embedded files under `internal/catalog/data/`:
  - category LuaCATS definition files (Lua `---@meta`-style files with
    documented global function/class/field/method definitions), grouped by
    manual category: `system.lua`, `graphics.lua`, `tables.lua`, `input.lua`,
    `audio.lua`, `map.lua`, `memory.lua`, `math.lua`, `strings.lua`,
    `callbacks.lua`, `types.lua` (pseudo-enum aliases/classes) — exact file
    split may adjust but each entry belongs to one category.
  - `manifest.json` (schema v1): catalog metadata + per-symbol metadata keyed
    by symbol name (qualified names use `.`/`:` as in definitions; e.g.
    `spr`, `stat`, `pico8.stat` alias; optional string-method metadata is
    supported by the loader but none are declared in 0.2.7 per `API-001`).
- Loader parses embedded LuaCATS using `internal/luacats` at startup (or
  once via `sync.Once`), validates against manifest, builds immutable
  `catalog.Catalog`:
  - `Catalog.Symbols` keyed by exact canonical name (case-sensitive lookup
    per `ID-001`/`ID-002`; original lowercase names canonical).
  - Entry kinds: `Function`, `Method` (string methods; loader support only,
    none in PICO-8 0.2.7 per `API-001`), `Callback` (`_init`, `_update`,
    `_update60`, `_draw`), `Alias/Type` (pseudo-enums, classes), `Constant`
    (if any user-facing constants are documented).
  - Entry data: name, kind, category, signatures (ordered `@overload` + primary
    as one list of `Signature{Params []Param{Name, Optional, Vararg, TypeText},
    Returns []Return{TypeText, Variadic}, DocComment, SourceText}`), summary
    (original 1–3 sentence doc comment), manual URL, flags (`callback`,
    variable-return metadata, deprecated), associated type-expression AST for
    Phase 4 reuse, and optional string-method association (unused in 0.2.7).
- Manifest schema fields: `schemaVersion: 1`, `pico8Version: "0.2.7"`,
  `entries`: object keyed by canonical symbol name with `{category, manualURL,
  callback?, variadicReturns?, stringMethod?, deprecated?, notes?, examples?}`.
  Every
  catalog definition must have a manifest entry and vice versa; validation
  tests fail on mismatch, missing summary/manual URL, duplicate names, invalid
  category, unresolved type/alias references, or malformed signatures.
- Pseudo-enums/numeric codes: `@alias` literal unions in `types.lua` (e.g.,
  `pico8.stat`, `pico8.color`, `pico8.button`, `pico8.extcmd`), namespaced
  with `pico8.`; parameter types reference these aliases; docs list code
  meanings. Alias names are type-only and never appear as runtime completion
  items.
- String methods: `API-001` verified that PICO-8 0.2.7 has no string
  metatable, no `string` global, and no colon methods on strings. The catalog
  declares no string methods and `:`/member completion, signature help, and
  definition on known string receivers return no results. The loader retains
  optional string-class field/method support for future PICO-8 versions. No
  fake `string` global completion is ever offered.
- Callbacks: declared as global function entries flagged `callback`; available
  in completion/definition as definitions users may write; redefining them
  never produces diagnostics.

### 2.2 Catalog validation and review workflow

- Automated tests:
  - loader parses every embedded file; manifest ↔ definitions bijection;
    required metadata; type references resolve; no duplicate overloads with
    identical parameter shapes; callback names set fixed.
  - golden coverage checklist is maintained **from the manual** (`testdata/
    catalog-coverage.txt` or manifest lists) enumerating every documented API
    function/method/callback and documented sub-lists (stat codes, extcmd
    commands, buttons, colors); test fails if catalog misses or adds an entry
    not in the checklist without updating it.
  - example snippets per entry (optional field in manifest or comment):
    parsed in Phase 3 (must parse without syntax errors); type-checked in
    Phase 4.
- Manual/empirical review workflow (documented in `docs/specs/catalog-workflow.md`
  or a section of `types.md`):
  - source of truth: official 0.2.7 manual + real PICO-8 probes (`API-*`);
  - doc summaries: original concise 1–3 sentences, no copied manual prose;
    manualURL is absolute (including section anchor) recorded per entry;
  - probe tasks: for ambiguous optional-arg defaults, return arity/types,
    accepted argument shapes, callback invocation names, and any future
    string-method behavior, run small real PICO-8 probe carts, record findings
    in `quirks.md`/manifest notes, update catalog and fixtures together;
  - per-entry PR checklist (summary, link, category, signature verified,
    examples parse) and per-PICO-8-release update checklist (Phase 8).

## 3. Symbol analysis and scopes

### 3.1 Scope and binding model

- Analysis unit = Phase 2 assembled program (tabs + includes are one flat
  chunk; no per-tab/include scopes). Each flat token maps to an origin
  location via the source map.
- Bindings (`symbols.Binding`):
  - `Kind`: `Local`, `Parameter`, `LoopVariable`, `Global`, `Function` (value
    function definitions), `TableMember`, `Method`, `TypeName` (`@class`/
    `@alias`/`@enum` declaration from comment scanner; display-only in Phase
    3), `AnnotationParam` (generic params; display/Phase 4), `Callback`/
    `Builtin` (catalog-provided).
  - `Name`, `NameSpan` (origin token span via source map, or annotation
    comment span for type names), `FullSpan` (declaration statement/expression
    extent), `Scope`, `DefinitionSites []Location` (multiple for merged
    globals/fields), `MemberSet *MemberSet` for table/class-like bindings,
    `DeclaredIn` (cart tab or external file), `Doc *DocComment` (Phase 3
    display scanner), `Builtin *catalog.Entry` when resolved to built-in.
- Scope tree mirrors the Phase 1 CST: chunk scope; block scopes for `do`,
  `if`/`elseif`/`else` branches, loops, function bodies; parameter scope
  includes function body; `repeat ... until` condition sees body locals;
  labels/goto are not value bindings and are not indexed for completion.
- Resolution:
  - locals/params/loop vars: nearest enclosing lexical binding declared
    **before** the reference in source order (`local function f` sees itself;
    locals are visible only after their declaration/initializer);
  - globals/functions/built-ins: pre-collected across the whole assembled unit
    in a first pass so references anywhere resolve regardless of textual
    order (forward helper functions/callbacks work); globals are not shadowed
    by order but by local bindings at the reference site;
  - user global/function definition with the same name as a catalog built-in
    shadows the built-in for that cart (the catalog entry remains fallback
    when no user definition exists); redefining built-ins/callbacks or
    defining the same global multiple times merges definition sites/fields and
    never diagnoses;
  - aliases (`local p = print`) resolve the identifier binding (`p` → local
    declaration); no transitive symbol/member inference in Phase 3.
- **Static member collection** (per table-like binding):
  - table literal fields in `local/global x = {...}`/assignments:
    identifier keys `{a=1}`, constant string keys `{["a"]=1}`; nested
    assignment chains with static base (`a.b.c = ...`);
    `function t.a()` / `function t:m()` and `t.a = function` definitions
    (method recorded as member `a` with `Method` kind and implicit `self`
    param in signature display);
  - duplicate field definitions merge positions/definitions; dynamic keys
    (`t[k]`), computed expressions, and metatable `__index` are not guessed;
    unknown/empty tables stay open (no member list invented, no errors);
  - explicit `---@class`/`---@field` annotations discovered by the Phase 3
    comment scanner attach their fields to the same-named type binding for
    display/go-to-definition on annotation names only; they do not infer
    runtime receiver types in Phase 3 (Phase 4 does).
- Query API (pure functions over a unit snapshot): resolve symbol at offset,
  bindings in scope at offset, members of table binding, definitions/references
  locations, document symbol tree, annotations/doc comments attached to
  declarations.

### 3.2 Document symbols

- Request `textDocument/documentSymbol` returns hierarchical `DocumentSymbol[]`
  describing symbols physically present in the requested document:
  - `.p8` cart: one top-level namespace-style symbol per tab (tab 0..N) with
    range covering that tab's lines and `selectionRange` at the tab marker/
    first line; its children are the tab's top-level declarations (functions,
    globals/assignments with names, table/class declarations, type
    annotations associated with a declaration). Empty tabs yield no group (or
    an empty group omitted). Symbols from included files do **not** appear in
    the cart outline.
  - standalone `.lua` or included `.lua` requested as its own document: symbols
    physically in that file in source order (declarations whose name token
    maps to that file); no tab grouping.
- Symbol kinds: functions → Function, colon/table methods → Method, named
  assignments/variables → Variable (all-caps constants may still be Variable
  or Constant if declared constant? Phase 3 uses Variable), table fields →
  Field, `@class` → Class, `@alias` → TypeParameter (documented mapping),
  `@enum` → Enum, enum members → EnumMember, `@type`/table declarations →
  Variable/Class as appropriate. Nested named functions appear as children of
  their enclosing function; table fields/methods appear as children of their
  static table symbol when the table has a name (otherwise top-level).
- Ranges: `range` covers the full declaration; `selectionRange` covers the
  name token (origin-converted). Symbols sorted by source position. No
  `@deprecated` diagnostics/UI yet beyond doc display.

## 4. APIs: LSP capabilities added

Added server capabilities in `initialize` result (in addition to Phase 2):

- `completionProvider`: `{ "triggerCharacters": [".", ":", "@"], "resolveProvider": false }`
  (`@` is added by the later [annotation-completion.md](annotation-completion.md) spec)
- `signatureHelpProvider`: `{ "triggerCharacters": ["(", ","],
  "retriggerCharacters": [","] }`
- `definitionProvider`: `true`
- `documentSymbolProvider`: `true`
- `hoverProvider` remains `true` (Phase 2 budget hover + Phase 3 symbol hover)
- No codeAction/semanticTokens/inlayHint/folding/formatting/references/rename/
  workspaceSymbol yet (later phases).

Documentation comments (shared scanner):

- Phase 3's `internal/luacats` scanner extracts, for a declaration's attached
  contiguous `---` comment block, the prose description and recognized tags
  (`@param`, `@return`, `@type`, `@deprecated`, `@class`, `@field`, `@alias`,
  `@enum`, `@generic`, `@overload`, `@cast`, `@diagnostic`, `@meta`, `@vararg`)
  for display only; malformed/unknown tags are shown raw or omitted without
  diagnostics; no type checking/inference in Phase 3.
- Phase 4 replaces/augments this scanner with the full annotation parser; API
  and doc attachment rules are shared.

## 5. Completion

### 5.1 Context detection and receivers

- Trigger characters `.` and `:` (plus normal identifier typing by client).
- Completion is suppressed (returns `CompletionList{isIncomplete:false,
  items:[]}` or null) inside comments, strings, numeric literals, and
  non-code cart sections/header. Completion only operates on code regions.
- After `.` or `:` (member context):
  - resolve the receiver expression immediately before the trigger: a
    name/field chain (`a`, `a.b`, `a.b.c`) or parenthesized/string literal;
    member completion is **only** for statically known receivers:
    - table receiver: resolves to a static table binding/field-chain whose
      member set was collected (§3.1) → offer its static members;
    - string receiver: expression is a string literal, or an identifier/field
      whose latest declaration/simple assignment in scope is a string literal,
      or whose attached doc block has a recognized `@type string`/`@param ...
      string`/`@return string` annotation for that symbol → the receiver is
      known to be a string. PICO-8 0.2.7 exposes no string methods (`API-001`),
      so both `.` and `:` member completion return no items; the resolver
      still supports declared string methods for future versions;
    - anything else (unknown receiver, call result, index expression, dynamic
      field, `self` without static table context) → **no member suggestions**.
  - globals/keywords/API items are never offered after `.`/`:`.
- In name/expression positions: candidates are local/parameter/loop bindings
  in scope, all cart globals/functions (including later declarations), type
  names from annotations? (type names are annotation-position only, not value
  completion), built-in catalog functions/callbacks, and Lua/PICO-8 keywords.
  Receiver members are not offered in plain name position (no implicit `self`
  completion in Phase 3).

### 5.2 Filtering, case, and replacement range

- Match typed prefix using the verified case-sensitive identifier rules
  (`ID-001`/`ID-002`); inserted API names are canonical lowercase.
  `filterText` is the original spelling.
- Replacement range = identifier prefix immediately before cursor (for member
  context, starts after `.`/`:`; trigger char not replaced; starts after
  leading digit? identifiers only). Byte offsets converted to LSP positions;
  UTF-8/UTF-16 aware; empty range insertion at trigger when no prefix.
- `CompletionList{isIncomplete:false, items:[...]}`; full item data returned
  directly (no resolve). Exception: while the typed prefix is a non-empty
  proper prefix of a Phase 12 `p8-` glyph alias (`p`, `p8`), ordinary
  completion returns `isIncomplete:true` so clients re-request completion as
  the token grows through the hyphen; active `p8-*` glyph responses remain
  `isIncomplete:false` (see [PHASE_12.md](PHASE_12.md) §4.1).

### 5.3 Ranking and item content

- Ranking (`sortText` with fixed prefixes; alphabetical/lowercased name tie):
  1. locals, parameters, loop variables in scope;
  2. receiver members (member context);
  3. cart globals/functions;
  4. built-in API catalog functions/callbacks (plus any declared string
     methods in member context; none in 0.2.7);
  5. keywords;
  6. curated snippets.
- Item mapping:
  - API function/callback: kind `Function`, `label` name, `detail` signature
    string (e.g., `spr(n, x, y, [w], [h], [flip_x], [flip_y]) — >?` use
    canonical formatter: `name(required, [optional], ...)` with return arrow
    `→ types` when documented), `documentation` Markdown (summary + manual
    link + deprecation note), `insertText` plain name, `filterText` name.
  - string method in member context (future catalogs; none in 0.2.7): kind
    `Method`, detail signature, documentation; `insertText` name.
  - user local/param/global/function/field: kind Local values → Variable (or
    Constant for `@enum`? keep Variable), functions → Function, methods →
    Method, fields → Field; `detail` shows syntactic signature/type
    annotation text when present or declaration kind; `documentation` shows
    attached doc block Markdown/definition location summary.
  - keywords: kind `Keyword`, plain insert.
  - snippets: kind `Snippet`, curated set (Phase 3 initial: control-flow
    templates for `if`, `if-else`, `for`, `while`, `repeat`, `function`,
    `local function`, print shorthand `?`; bodies use tab stops/placeholders
    in plain LSP snippet syntax). Snippets are not offered in member context.
- No custom `commitCharacters` in Phase 3.

## 6. Hover

- Hover request returns `Hover{contents: MarkupContent{kind: markdown},
  range?}` or null.
- **Budget hover (Phase 2) takes precedence on the cart budget anchor line**
  (first `__lua__` delimiter line); symbol hover applies on code tokens
  elsewhere (for standalone `.lua` first-line anchor, symbol hover wins when
  cursor is on a hoverable token; budget hover applies at non-token/whitespace
  positions on the anchor line).
- **API symbol hover** (catalog functions/callbacks/aliases, plus any declared
  string methods):
  Markdown containing:
  - fenced code block signature(s) (`name(params) → returns` / function
    signature for each overload),
  - original summary paragraph,
  - parameters/returns lists when documented,
  - `Deprecated:` note if `@deprecated`,
  - pseudo-enum code notes when hovered symbol/param is an alias (code list
    from docs),
  - link `[PICO-8 manual](manualURL)`.
- **User symbol hover** (locals/params/globals/functions/member bindings):
  - header code block with declaration snippet or syntactic function
    signature (if function/method; implicit `self` shown for colon methods),
  - symbol kind and definition location (`file:line` origin path),
  - attached doc comment block rendered as Markdown: prose + recognized tags
    formatted (`@param name type — text`? display tag info clearly), unknown
    tags as raw text/code; no inferred types until Phase 4.
- User globals that shadow catalog built-ins hover as the user symbol (with
  optional note that a built-in exists? no note in Phase 3). Unknown/dynamic
  symbols return null. Hover never fires on whitespace, strings/comments
  (except doc comments on declaration when position resolves to symbol token),
  or non-code sections.

## 7. Signature help

- For **API calls** (catalog functions, callbacks called explicitly, and any
  declared string methods via known string receiver; none in 0.2.7):
  determine the call context at cursor
  from CST/tokens (innermost unclosed call containing position; handle nested
  calls/parentheses/brackets/braces; table-call syntax `f"x"`/`f{...}`
  counts as one argument at the value position).
- Compute `activeParameter` = number of top-level commas before cursor in the
  active argument list (0-based), clamped per signature (vararg/optional
  parameters: `activeParameter` for vararg param continues for extra args).
- Response: `SignatureHelp{signatures: [SignatureInformation...],
  activeSignature, activeParameter}`. Each signature label is the canonical
  signature string; `parameters` array has `label` as `[start,end]` offsets
  into the signature label or exact parameter substring; optional parameters
  shown as `name?` / `[name]` per catalog display convention (use canonical
  `[optional]`; vararg `...`). `documentation` Markdown from summary/param
  docs. `activeSignature`: pick the overload whose arity/optional boundaries
  match the current argument count (Phase 3 has no types); if ambiguous or no
  arity match, first signature. Overloads/signatures ordered primary first
  then `@overload` order.
- User-defined functions return null in Phase 3 (Phase 4 adds annotated/
  inferred user signatures). Unknown/ambiguous call targets return null.
- Trigger chars `(` and `,`; retrigger `,`.

## 8. Go-to-definition

- Request `textDocument/definition` returns `Location | Location[] | null`
  (server returns array of Locations sorted/deduped, or null when no target):
  - locals/params/loop vars → unique declaration name-token range;
  - globals/functions/static table members → all static definition sites
    (`Location[]`), deduped/origin-mapped; innermost lexical binding wins;
  - annotation type names (`@class`/`@alias`/`@enum` references) → declaration
    in comment/analysis origin (Phase 3 basic support within same unit/meta?
    user meta files arrive Phase 4; within same cart comment spans suffice);
  - catalog built-ins and callbacks → no definition target (`null`; hover
    carries manual link);
  - dynamic/unknown/whitespace/strings/comments/non-code → `null`.
- **Included origins:** definitions in included `.lua` map to that file's
  name-token range; definitions in included `.p8`/`.p8:N` map through the
  source map to the origin cart's matching tab/`__lua__` byte span (origin
  URI + line/character). Same physical definition included/expanded multiple
  times dedupes to one Location. Targets may be unopened files; non-code cart
  sections are never targets.
- **Optional nice-to-have:** definition on an `#include` directive filename
  (cursor on filename portion) returns the included file start (or selected
  `.p8` tab start); may be omitted if probe grammar is not yet stable.

## 9. Fixtures, tests, verification

- **Catalog tests:** loader/manifest validation, definitions↔manifest↔coverage
  bijection, category/manualURL presence, callbacks/pseudo-enum aliases,
  string-method loader support (none embedded per `API-001`), canonical
  signature formatting, example snippets parse.
- **Symbol/golden fixtures:** `testdata/symbols/<slug>/` (carts/includes) with
  golden expectations for completion item labels/ranks/kinds, hover Markdown
  snapshots, signature help selections/activeParameter, definitions
  (`{file,start,end}`), document symbol trees. Include scopes/shadowing/
  forward globals, nested functions, table members (literal/assignment/
  method), string-receiver suppression on literals/annotated vars, suppression
  in comments/strings/non-code, unknown receiver returns empty, and
  case-sensitive identifier behavior per `ID-001`/`ID-002`.
- **LSP integration tests:** initialize capabilities include new providers;
  request sequences over in-memory/stdio harness; multiple tabs/includes;
  hover precedence with budget anchor; definition to unopened included file
  and `.p8` tabs.
- **Benchmarks:** completion/hover/definition query latency on max-size cart
  and catalog lookup startup/load time; baseline recorded.
- **Probe updates:** `API-*` results recorded in `quirks.md`, manifest notes,
  catalog definitions/tests together; `ID-*` case rules consumed from Phase 1
  rule table.
- **Exit criteria verification:** matches ROADMAP Phase 3 exit criteria:
  features pass integration tests on multi-tab carts with includes; catalog
  validation confirms manual coverage and no stock Lua globals; user symbols
  resolve across boundaries; benchmarks within Phase 2 envelope.

## 10. Out of scope for Phase 3

- Type inference/checking, annotation validation diagnostics, `@meta` user
  files, type-aware completion/hover/signature (Phase 4).
- Workspace-wide index/references/rename/workspace symbols (Phase 5);
  semantic tokens/formatting/inlay hints/folding/code actions (Phase 6);
  plugins (Phase 7); release tooling (Phase 8).
- Member/type inference through dynamic tables, metatables, calls, or aliases
  beyond direct static constructs listed in §3.1; completion/go-to-definition
  inside type annotations beyond simple type-name references.

## 11. Implementation record (2026-12-20)

- **Packages:** `internal/luacats` (shared LuaCATS doc-comment/tag and
  type-expression parser, pinned subset, definition-file parser);
  `internal/catalog` (embedded `data/*.lua` + `manifest.json`, loader,
  validation, coverage checklist test, lookup and canonical signature/hover
  formatting); `internal/analysis` (symbol scopes/bindings/static member sets/
  type-name comments, references, doc-comment scanner, completion/hover/
  signature-help/definition/document-symbol queries); `internal/lsp`
  (completion, symbol hover with Phase 2 budget precedence, signature help,
  definition, document symbols and capability additions); `internal/assembly`
  include-directive target metadata for include-filename definition.
- **Open decisions resolved:**
  - Catalog content/coverage: full documented PICO-8 0.2.7 manual API
    (121 manifest entries: 112 global functions including documented
    `select`, 4 fixed callbacks, 4 `pico8.*` pseudo-enum aliases, and the
    non-runtime `string` type class); `testdata/catalog-coverage.txt` is the
    golden manual checklist (symbols plus stat codes/extcmd commands/buttons/
    colors); manifest schema v1 fields and absolute manual URL anchors
    recorded in [catalog-workflow.md](catalog-workflow.md).
  - Pinned LuaCATS/LuaLS syntax subset and reference snapshot
    (`lua-language-server` commit `1d3993ba`, 2026-12-13; retrieved
    2026-12-20) recorded in [catalog-workflow.md](catalog-workflow.md) §3 and
    [types.md](types.md). Manifest fields: `category`, `manualURL`,
    `callback`, `variadicReturns`, `stringMethod`, `deprecated`, `notes`,
    `examples`.
  - Probe gates: `API-001`..`API-005` verified with real PICO-8 0.2.7
    (`testdata/probes/{api-semantics,api-callbacks,api-callbacks-60,api-string-method-error}/`)
    and recorded in [quirks.md](quirks.md):
    strings have no metatable/methods/no `string` global; callbacks fixed to
    `_init`/`_update`/`_update60`/`_draw`; optional forms/defaults and return
    arity observed (including `print`'s two numeric returns noted in manifest);
    stock Lua library globals absent.
  - Implementation details: completion is case-sensitive prefix matching with
    replacement `TextEdit` ranges, full items returned directly
    (`isIncomplete:false`, except Phase 12 `p`/`p8` alias-prefix signaling),
    fixed ranking groups 1–6, curated eight-snippet set
    (`if`, `if-else`, `for`, `while`, `repeat`, `function`, `local function`,
    `? print`); hover Markdown format with signature code block, kind/location,
    doc prose/tags; optional `#include` filename go-to-definition implemented.
- **Fixtures/tests:** catalog loader/validation/coverage/example-parse tests;
  `testdata/symbols/` golden fixtures (`multi-tab`, `signature-string`,
  `scopes-shadowing`, `completion-contexts`) for completion
  ranks/kinds/replacement, hover Markdown snapshots, signature help active
  signature/parameter, cross-file definitions (`{file,start,end}`),
  scope/shadowing/loop/repeat/outline behavior, suppression and case
  sensitivity, and document-symbol trees; analysis unit tests for
  scopes/shadowing/forward globals/table members/string receivers (empty member
  results per `API-001`)/suppression/
  UTF-8 replacement; LSP integration tests for capabilities, multi-tab cart
  includes, hover precedence, unopened definition targets, `.p8:N` tab
  mapping, include-filename definition, and tab-grouped outlines.
- **Benchmarks recorded locally (Go 1.27.5, linux/amd64, AMD Ryzen 7 7840U;
  max synthetic cart ~54k chars):**
  - `BenchmarkCompleteMaxCart-16` ~13 µs/op, 2.6 KB/op, 35 allocs
  - `BenchmarkHoverMaxCart-16` ~73 µs/op, 129 KB/op, 28 allocs
  - `BenchmarkDefinitionMaxCart-16` ~0.26 µs/op, 96 B/op, 5 allocs
  - `BenchmarkCatalogLoad-16` ~1.13 ms/op, 1.5 MB/op, 10,158 allocs (uncached
    `loadFS` parse+validation per op; runtime `Default()` loads once via
    `sync.Once`)
  - `BenchmarkCatalogLookup-16` ~70 ns/op, 0 allocs
