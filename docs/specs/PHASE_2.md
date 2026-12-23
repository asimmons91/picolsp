# Phase 2 — Cart Model, Source Assembly, and Budget Feedback

**Status:** Stable (Phase 2 implemented; probe-gated rules verified)
**Phase:** 2
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_0.md](PHASE_0.md), [PHASE_1.md](PHASE_1.md),
[quirks.md](quirks.md), [cart-format.md](cart-format.md),
[counting.md](counting.md), [config.md](config.md)

## 1. Purpose and scope

Phase 2 delivers the first usable PicoLSP server:

- the lossless, code-focused `.p8` text-cartridge model (header, sections,
  `__lua__` regions, `-->8` tabs, conservative structural diagnostics, byte
  preservation);
- `#include` resolution and the assembled-program builder with a bidirectional
  source map and per-contributor attribution;
- the stdio LSP server foundation (lifecycle, full document sync, workspace
  folders, position encoding/UTF conversion, immutable snapshots, logging,
  headless integration harness);
- budget analysis and standard-LSP feedback (cart totals, breakdown, threshold
  and over-limit diagnostics, code-lens summary, hover breakdown, informational
  lenses on included `.lua` files, syntax diagnostics wired for cart/included
  code);
- the Phase 2 configuration foundation (`.picolsp.json`, LSP settings,
  precedence, schema, validation, `.picolsp.json` watching) and workspace cart
  discovery skeleton;
- cart-aware CLI counting (`picolsp tokens`) and a minimal `picolsp check`.

**Boundaries:**
- Phase 1 owns lexing/parsing/counting over flat source bytes. Phase 2 feeds
  the assembled flat buffer to it and maps results back to origin locations.
- Phase 2 does **not** implement API awareness, completion/hover docs,
  symbols, or navigation (Phase 3), LuaCATS/type checking (Phase 4),
  workspace-wide references/rename/workspace symbols (Phase 5), semantic
  tokens/formatting/inlay hints/folding/code actions (Phase 6), plugins or the
  optional custom budget protocol (Phase 7), or release tooling (Phase 8).

**Probe-gated rules:** `#include` grammar and assembly byte semantics
(`INC-*`), cart tolerance edges (`CART-*`), and character-counting details
(`CHAR-*`; `CHAR-001` verified as 65,535) were verified against PICO-8 0.2.7
and are recorded in [quirks.md](quirks.md). Inline `(probed: ID-xxx)` notes
identify evidence anchors; behavior remains backed by fixtures and tests so
later probe refinements update spec, quirks, fixtures, and code together
(§10).

## 2. Package layout and core data model

Flat packages under `internal/` (in addition to Phase 1 packages):

| Package | Responsibility |
|---|---|
| `internal/cart` | Lossless `.p8` cart parser/model: header, sections, code regions, tabs, structural diagnostics, byte-preserving edit helpers (no filesystem) |
| `internal/assembly` | Include directive scanning/resolution interface, assembled flat buffer, `SourceMap`, contributor attribution, include diagnostics |
| `internal/analysis` | Pure per-unit analysis: build cart/standalone analysis snapshot from source inputs (cart bytes, included file contents, config), run lexer/parser/counters, compute diagnostics/budget/breakdown/lens/hover models |
| `internal/config` | Config schema types, defaults, per-key validation, layer merging, glob matching helpers, warnings |
| `internal/workspace` | Workspace folders, cart discovery registry, include graph (cart → contributors, file → parent carts), open-document overlay, per-folder config state, immutable workspace snapshots |
| `internal/lsp` | JSON-RPC/LSP server on `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2`, handlers, capability negotiation, position encoding conversion, publication/refresh, logs |
| `internal/source` | `Span` and flat-source helpers (from Phase 1) |
| `cmd/picolsp` | CLI wiring: server mode, `tokens`, `check`, `version` |

No LSP types leak into `cart`, `assembly`, `analysis`, or `config`. All
analysis outputs use flat byte offsets or origin byte offsets + URIs; LSP
line/character conversion happens only in `internal/lsp`.

Core immutable snapshot types (names/fields may be refined in implementation,
contracts are normative):

- **`cart.Cart`** — original bytes; parsed header (marker present, format
  version optional); ordered `Sections` with exact spans; `CodeRegions` (all
  `__lua__` payload spans in file order); `Tabs` (root code split at `-->8`
  markers); structural findings. Lossless: concatenating all section spans and
  header/ignored gaps reproduces the input bytes exactly. Editing helpers
  compute code-region-only replacements; non-code bytes are never rewritten.
- **`assembly.Segment`** — `{FlatStart, FlatEnd int; Kind (RootCode |
  IncludedCode | Synthetic); OriginURI string; OriginStart, OriginEnd int;
  Contributor ContributorKey}`. Non-synthetic segments are verbatim byte maps
  (`FlatEnd-FlatStart == OriginEnd-OriginStart`); synthetic segments have no
  origin and are attributed to a contributor. Segments are sorted,
  contiguous, and partition `[0, len(flat))`.
- **`assembly.SourceMap`** — wraps `[]Segment`:
  - `FlatToOrigin(offset int) (OriginPos, bool)` for offsets in
    `[0, len(flat))` (returns synthetic/not-mapped when inside a synthetic
    segment); span mapping uses start mapping and boundary rules in §4.5.
  - `OriginToFlat(uri string, offset int) []FlatPos` returning all flat
    offsets for that origin byte (multiple for repeated includes), sorted.
  - `SegmentsForOrigin(uri string)` and segment iteration.
- **`assembly.Assembled`** — `{Text []byte; Map *SourceMap; Contributors
  []ContributorSummary (key, kind, URI, tab index/name, label, spans);
  Diagnostics []OriginDiagnostic}` (include/assembly diagnostics carry origin
  locations directly).
- **`analysis.Unit`** — immutable analyzed compilation/budget unit (a cart or
  standalone `.lua`): root URI/kind, assembled buffer/map, Phase 1 parse tree
  and token/character counts, diagnostics (origin locations + flat spans),
  budget summary/breakdown, lens/hover data, content hashes of all inputs.
- **`workspace.Snapshot`** — immutable view of folders, configs, registry,
  include graph, overlay documents, and lazily/eagerly built `analysis.Unit`s;
  request handlers read one snapshot so results are consistent and concurrent.

## 3. Lossless `.p8` cart model

### 3.1 Header and sections

- A `.p8` cart is text bytes (no encoding conversion; CRLF/LF/CR preserved).
- **Header:** first line contains the case-sensitive substring
  `pico-8 cartridge` (any text before/after allowed) → header recognized;
  otherwise emit `cart-header-missing` (Warning) and continue best-effort.
  The second line is parsed best-effort for `version <integer>` (surrounding
  whitespace tolerated) to record the cartridge format version; the line is
  otherwise ignored. The header `version` is a cart-format version, not the
  PICO-8 release version. Lines before the first recognized section delimiter
  are ignored (not code, preserved but unused).
- **Section delimiters** (recognized when a line starts at column 0 with one
  of these tokens/prefixes; any trailing characters on that line are
  discarded/preserved as part of the delimiter line, not content):
  `__lua__`, `__gfx__`, `__gff__`, `__label__`, `__map__`, `__sfx__`,
  `__music__`, `__change_mask__`, `__meta:<key>__` (metadata sections,
  PICO-8 0.2.4+). Sections may appear in any order, repeated, or omitted; all are
  preserved in order. A section's payload is the exact byte range from after
  its delimiter line's newline to the start of the next recognized delimiter
  line or EOF. Unknown `__foo__` lines are not section delimiters (they stay
  inside the current section/code and are handled by the lexer as code if in
  code).
- Non-code sections are opaque payloads; no asset content is parsed or
  validated.
- **Code regions:** every `__lua__` payload is a code region in file order.
  Missing `__lua__` → `cart-missing-lua` (Warning; no lexing/parsing/budget/
  lens for that cart). Multiple `__lua__` regions are concatenated in file
  order for assembly; tab detection runs over the combined root cart code
  stream.
- **Tabs:** an exact `-->8` line in root code is a tab separator when the
  current tab has content and at least one line follows it; otherwise it is
  an ordinary comment line (`(probed: CART-005)`). A leading/trailing marker
  therefore does not create an empty tab, and consecutive markers collapse
  into the current tab content after the first split. Marker lines remain in
  the code buffer as line comments (Phase 1 lexer treats them as trivia).
  Tab metadata: 0-based ordinal, byte range (marker line belongs to the new
  tab), optional name from the first line after the marker when that line is
  a line comment (trimmed comment text; else label `Tab <ordinal+1>`).
  Include `.p8:N` uses 0-based tab indices (`(probed: INC-004)`).
- **Version tolerance:** header format versions older than or equal to the
  highest known 0.2.7 format version are accepted silently; newer versions
  emit `cart-future-version` (Warning) and analysis continues best-effort.
  Highest known format version lives in one constant/spec value backed by
  fixtures. Missing/unparseable version line is accepted silently.
- **Unsupported binary formats:** `.p8.png` and `.p8.rom` documents are never
  parsed/lexed. If opened via LSP, emit one `unsupported-cart-format` Warning
  at document start (`[0,0)`), perform no features, clear on close, log once
  (§7.7).

### 3.2 Structural diagnostics

Only code-affecting structural problems produce diagnostics (no asset
validation):

| Code | Default severity | Trigger | Range |
|---|---|---|---|
| `cart-header-missing` | Warning | First line lacks `pico-8 cartridge` | First line content span (or `[0,0)` if empty) |
| `cart-missing-lua` | Warning | No `__lua__` section | `[0,0)` document start |
| `cart-future-version` | Warning | Parsed header version > highest known 0.2.7 format version | Version line content span |

Duplicate/non-code sections, unknown text outside code, trailing junk after
delimiters, and unparseable/old header versions stay silent unless probes show
PICO-8 rejects them (`(probed: CART-*)`). Diagnostics carry origin byte spans;
LSP ranges are computed from them (§7.3).

## 4. `#include` resolution, assembly, and source mapping

### 4.1 Directive grammar (probe-pinned)

- A directive is a line in root cart code (or standalone `.lua` root), in
  normal Lua lexical context (not inside a long string/comment or short
  string), that consists of optional leading spaces/tabs, lowercase
  `#include`, one or more ASCII spaces (not a tab), and a non-empty filename
  through end of line with trailing spaces/tabs trimmed (`(probed: INC-001)`,
  `(probed: INC-002)`, `(probed: INC-003)`). Interior spaces in filenames are
  preserved; quotes and trailing comments are literal filename characters.
- Lines that look like `#include` but do not match the directive grammar
  (uppercase/mixed case, tab separator, no separator, `# include`, standalone
  keyword) are ordinary Lua code (e.g., `#include` alone remains `#` length +
  identifier).
- Recognized directives are replaced in place per §4.3; they are never passed
  to the Phase 1 lexer as code. Line scanning tracks Lua lexical state so
  directive-like text inside strings/comments is not recognized.

### 4.2 Resolution semantics

- Resolve filenames relative to the directory of the root cart (or standalone
  `.lua` file) using host filesystem path semantics (`filepath.Clean`),
  read-only; `..` is allowed (no workspace sandbox); workspace exclude globs
  never block explicit includes. Absolute paths and peculiar path forms use
  host `filepath.Join(rootDir, target)` semantics in Phase 2 (a leading
  separator is joined relative to the cart directory); missing targets yield
  an include diagnostic. PICO-8 behavior for absolute include paths is listed
  as an open follow-up in §10.
- **Target kinds** (non-`.p8` plaintext files are accepted per the manual's
  "plaintext file" wording; `.lua` is canonical):
  - **Plaintext code file** (`.lua` or other non-binary-cart regular file):
    include its full bytes.
  - **`.p8` text cart (no `:N`):** include the code of all its `__lua__`
    regions/tabs in file order; tab-marker inclusion is pinned by `INC-006`.
    The target cart is parsed with the `cart` model; target structural quirks
    are tolerated; no recursive include processing.
  - **`.p8:N`:** include only the selected 0-based tab's code (probed:
    `INC-004`); recognized marker lines are excluded and a final newline is
    ensured for non-empty content. Invalid/out-of-range/non-digit index →
    `include-invalid-tab` (PICO-8 also accepts `-1` as all tabs and treats
    `abc` as empty; these probe quirks are recorded in `quirks.md` and stay
    diagnostic errors in PicoLSP).
  - **`.p8.png` / `.p8.rom` / directories / other unsupported targets** →
    `include-unsupported`.
- **Non-recursive:** included content is never scanned for expansion. Any
  directive-looking line inside included content yields `include-nested`
  (Error) at that line in the included source and is left verbatim in the
  flat buffer (a self-include behaves the same; the root directive is expanded
  once and the nested line inside its content is diagnosed). Phase 1 syntax
  diagnostics whose spans lie entirely inside a line carrying an
  include-generated error are suppressed to avoid cascades.
- **Repeated top-level includes** are each expanded and counted; no dedupe.
- **Errors** (all Error severity; anchored to the full directive line content
  span, excluding line ending, in the origin file):
  - `include-not-found` — target missing, unreadable, or not a regular file.
  - `include-nested` — directive inside included content (not expanded).
  - `include-invalid-tab` — `.p8:N` out of range/invalid.
  - `include-unsupported` — `.p8.png`/`.p8.rom`, directory, or unsupported
    target.
  Failed includes contribute no code bytes; their directive line is removed
  according to the same replacement/newline rules as successful includes
  (`INC-008`).
- Include resolution reads file contents through the workspace overlay/resolver
  (open unsaved buffers override disk for included `.lua`/`.p8` files too).
- **Standalone `.lua`:** a configured standalone `.lua` file is the root of
  its own unit; the same directive scanning/resolution rules apply relative to
  its directory (`(probed: INC-007)` confirmed PICO-8 expands includes in
  `.lua`-as-cartridge mode). If the file is included by any discovered cart,
  it is analyzed only in those cart contexts (no standalone unit) per earlier
  decisions.

### 4.3 Assembly algorithm and replacement semantics

1. Extract root code text (all `__lua__` payloads in file order; standalone:
   full file bytes), preserving exact bytes and origin offsets. Split into
   root segments/tabs per §3.1; every root byte maps verbatim.
2. Scan root code line by line for directives (§4.1); copy non-directive
   lines verbatim into the flat buffer with root origin mapping.
3. For each matched directive: resolve target; append included content
   segments (verbatim mapping to included file bytes; target cart tab/region
   bytes for `.p8` includes) with contributor = included file/resolved target
   URI; emit include diagnostics as applicable. Included content is copied
   verbatim (no recursive expansion).
4. **Exact byte semantics** (`(probed: INC-006)`, `(probed: INC-008)`,
   `(probed: CHAR-003)`, `(probed: CHAR-006)`): normalize CRLF to LF and
   truncate each line at NUL; loader quirks also turn an interior bare CR into
   a line break consuming the next byte, and a trailing bare CR at EOF drops
   the CR plus the preceding byte. Strip one final newline from root code
   only; plaintext include content preserves its own trailing newlines. A
   plaintext directive line (including its line ending) is replaced by
   `\n` + normalized content + `\n\n` (three synthetic bytes when the
   content is empty; failed plaintext includes use the same empty-content
   replacement). `.p8` includes insert no wrapper newlines; all-tabs removes
   recognized `-->8` lines plus the newline immediately before each, while a
   selected tab excludes marker lines and ensures a final newline for
   non-empty content. Inserted bytes are `Synthetic` segments attributed to
   the included contributor; the assembled flat buffer and character count
   must match PICO-8 `INFO` for all oracle fixtures.
5. Result: contiguous segments covering the flat buffer; include diagnostics
   anchored in origin coordinates; `Contributors` metadata for breakdown.

### 4.4 Contributors and attribution

- Contributor keys: **cart tab** (`kind: "cart-tab"`, root cart URI, 0-based
  tab ordinal, label from tab name or `Tab <n>`) and **external file**
  (`kind: "file"`, included target URI, display label = path as resolved
  relative to the cart when inside its directory else cleaned path). Repeated/
  multi-tab includes aggregate into one external-file contributor per target
  URI; root cart tabs stay separate contributors. (For `.p8` includes, the
  external file URI is the target `.p8`; all its included code contributes to
  that file contributor.)
- **Token contributions:** each significant token's count is attributed to
  the contributor of the segment containing its start byte (tokens spanning
  segments use start byte). **Character contributions:** each counted
  character unit (per `counting.md`) is attributed to the contributor of the
  segment containing its first byte. Synthetic bytes are attributed to the
  contributor recorded on their segment (include expansion file; any
  top-level synthetic bytes to the owning root tab/cart).
- Breakdown entries include contributors with nonzero tokens or characters;
  sorted by tokens desc, characters desc, label asc, key asc. Include-related
  diagnostics and syntax diagnostics map via the source map to origin URIs/
  ranges.

### 4.5 Source map mapping rules

- `FlatToOrigin(offset)`: binary search segments for `FlatStart <= offset <
  FlatEnd`; non-synthetic → `OriginStart + (offset - FlatStart)` with the
  segment's URI; synthetic → not mapped. For span ends at a segment boundary,
  map end to the end of the same origin segment when the start mapped there
  (verbatim segment), else fall back to next segment start. Offsets outside
  `[0, len(flat))` return not-found.
- `OriginToFlat(uri, offset)`: all segments with that URI whose origin range
  contains `offset` (including range ends), returning `FlatStart + (offset -
  OriginStart)` sorted. Multiple results are possible (repeated includes).
- Position conversion to LSP lines/characters happens in `internal/lsp` on
  origin files; flat↔origin byte mapping is the only cross-file mapping in
  analysis.

## 5. Diagnostics catalog and publication (Phase 2)

### 5.1 Catalog

All diagnostics have `source: "PicoLSP"`, stable lowercase kebab-case codes,
byte spans converted to LSP ranges in the origin document, and messages that
include used/limit/overage or path/reason as applicable. Default severities:

| Code | Default | Meaning / anchor |
|---|---|---|
| `syntax-error` | Error | Phase 1 lexer/parser errors (attributed by token span/origin) |
| `cart-header-missing` | Warning | §3.2 |
| `cart-missing-lua` | Warning | §3.2 |
| `cart-future-version` | Warning | §3.2 |
| `include-not-found` | Error | §4.2 directive line span |
| `include-nested` | Error | §4.2 nested directive line span |
| `include-invalid-tab` | Error | §4.2 directive line span |
| `include-unsupported` | Error | §4.2 directive line span |
| `unsupported-cart-format` | Warning | Binary cart opened; `[0,0)` document start |
| `token-threshold` | Warning | Token usage reached warning threshold; §6 anchor |
| `token-limit` | Error | Token usage > token limit; §6 anchor |
| `char-threshold` | Warning | Character usage reached warning threshold; §6 anchor |
| `char-limit` | Error | Character usage > char limit; §6 anchor |

(Structural/include/syntax defaults are fixed in Phase 2; see §8.1.)

- **Severity overrides:** `diagnostics.severities` maps the four budget
  diagnostic codes (`token-threshold`, `token-limit`, `char-threshold`,
  `char-limit`) to `error | warning | information | hint | off`; later
  phases register their own codes. Unknown codes/values produce config
  warnings and are ignored. Effective severity = override if present else
  catalog default. `budget.warnings = false` additionally forces
  `token-threshold` and `char-threshold` off regardless of override.
- **Message templates (English, stable content):**
  - `token-limit`: `Token limit exceeded: <used> / <limit> (+<over> over)`
  - `token-threshold`: `Token usage at <used> / <limit> (<remaining>
    remaining; warning threshold <threshold>%)`
  - character analogs replace `Token` with `Character`.
  - include codes include the resolved/raw target path and reason; structural
    messages match §3.2/§4.2 descriptions. Exact wording may be tightened by
    tests but fields used/limit/over/remaining/path/code must appear.
- **Budget relatedInformation:** top 5 contributors with nonzero contribution
  sorted as §4.4; each item has `location` = origin location of that
  contributor's first code byte (root tab: `__lua__` delimiter line for tab 0,
  `-->8` marker line for later tabs; external `.lua`: line 0 col 0; external
  `.p8`: target's first `__lua__` line/selected tab start) and message
  `<label>: <tokens> tokens, <chars> characters`. Non-budget diagnostics have
  no `relatedInformation` in Phase 2.

### 5.2 Publication and clearing

- Push diagnostics via `textDocument/publishDiagnostics` (no pull diagnostic
  provider in Phase 2). Diagnostics are grouped per origin document URI.
- Publish for all open documents (syntax/diagnostics in that document) plus
  cart-level diagnostics on `.p8` cart URIs affected by any open contributor
  change, even if the `.p8` document itself is not focused/open (clients decide
  display). On `didClose`, clear diagnostics for closed non-cart documents and
  standalone units no longer active; clear diagnostics for removed carts;
  keep workspace cart diagnostics updated while workspace carts exist.
- Coalesce updates per analysis pass; never publish stale results (drop
  results older than a newer snapshot/version). Include document `version`
  when publishing for open documents whose version is known.
- Included `.lua` budget diagnostics are never emitted on the `.lua` document
  (cart-level budget diagnostics live on the `.p8` document); syntax/include
  diagnostics appear on the origin file as specified.

## 6. Budget analysis and feedback

### 6.1 Totals, limits, and threshold math

- Budget unit = assembled flat buffer of a cart or standalone `.lua` unit. Token
  total = `counting.CountTokens(parse.Tokens).Total`; character total =
  `counting.CountChars(flat)`. Both must match oracle fixtures.
- Fixed limits from the counting/dialect spec for PICO-8 0.2.7: token limit
  `8192`; character limit `65,535` (oracle-pinned in `counting.md`;
  `CHAR-001` verified from PICO-8 0.2.7 `INFO`). Not user-configurable.
- `budget.warningThreshold` (integer percent `1..100`, default `90`; invalid
  → config warning + default). Per metric (`used`, `limit`), integer math:
  1. if `used > limit`: emit `<metric>-limit` (Error default).
  2. else if `budget.warnings` is true and `used * 100 >= limit * threshold`:
     emit `<metric>-threshold` (Warning default).
  3. else: no budget diagnostic for that metric.
  At most one budget diagnostic per metric per unit; exactly at limit is not
  an error (threshold warning applies if threshold ≤ 100).

### 6.2 Anchoring and surfaces

- **Budget anchor:** `.p8` cart = full first `__lua__` delimiter line content
  range (excluding line ending); standalone `.lua` = first line content range
  (empty file: `[0,0)`). Both `token-*` and `char-*` diagnostics use this
  anchor. Missing `__lua__`: no budget diagnostics/lens/hover for that cart.
- **Code lens (display-only in Phase 2, no command):**
  - Cart/standalone anchor line: title `<Tokens>: <used> / <limit> (<left>
    left)   Characters: <used> / <limit> (<left> left)`; when over limit a
    metric reads `(+<over> over)` instead of remaining. Empty `__lua__` still
    shows a `0 / limit` lens at the delimiter line.
  - Included `.lua` files: one informational lens per parent cart anchored at
    the top of the file (first line content range, or `[0,0)` if empty):
    `<cart label>: <tokens>/<tokenLimit> tokens · <chars>/<charLimit> chars ·
    this file: <tTokens> tokens / <tChars> chars`, listed in stable cart-URI
    order when multiple parent carts. No budget diagnostics are emitted on
    included `.lua` files.
  - `budget.codeLens = false` hides all budget lenses (cart, standalone,
    included-file informational). `codeLensProvider.resolveProvider = false`.
- **Hover breakdown:** hovering anywhere on the budget anchor line returns
  Markdown: heading `PICO-8 cart budget — <cart name or label>`, a summary
  line (`Tokens: used / limit (left/over)`, same for characters), a Markdown
  table of contributors (`Contributor | Kind | Tokens | Characters`) from the
  §4.4 breakdown plus a `Total` row, and a note of the warning threshold.
  Included `.lua` anchor line hover (if requested) returns the same breakdown
  for each parent cart; non-anchor lines return null in Phase 2 (Phase 3
  symbol hover takes precedence later).
- **Refresh:** recompute on any change to the unit or a contributor. Publish
  diagnostics and call `workspace/codeLens/refresh` when the client advertises
  `workspace.codeLens.refreshSupport`; otherwise recompute on the next
  `textDocument/codeLens` request. Code lens/hover data live in the immutable
  `analysis.Unit` snapshot.
- **No custom protocol in Phase 2:** structured budget push notifications and
  the budget pull command/UI detail are Phase 7's capability-negotiated
  protocol; Phase 2 exposes hover breakdown/CLI output only.

## 7. LSP server foundation

### 7.1 Transport, CLI flags, logging

- `picolsp` (or `picolsp --stdio`) serves LSP over stdio; stdout carries only
  LSP frames; logs go to stderr or a log file. `--log-level
  error|warn|info|debug` (default `warn`); `--log-file <path>` optional
  (append/truncate at start). `--tcp <host:port>` starts a debug TCP listener
  (one LSP session per connection, handled sequentially; loopback recommended
  in docs) for debugging/integration; no auth (debug-only).
- Protocol library: `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` per Phase 0
  spike result (or recorded fallback). Unknown methods: standard
  method-not-found; notifications ignored; malformed params: invalid params;
  never crash on bad client input; honor shutdown/exit lifecycle.
- **Capabilities advertised in `initialize` result:**
  - `positionEncoding`: negotiated encoding
  - `textDocumentSync`: `{openClose: true, change: 1}` (Full)
  - `codeLensProvider`: `{resolveProvider: false}`
  - `hoverProvider`: `true`
  - `workspace`: `{workspaceFolders: {supported: true, changeNotifications:
    true}}`
  - `serverInfo`: `{name: "picolsp", version: <server version>}`
  - No other feature capabilities in Phase 2.
- **Client capability use:** `general.positionEncodings` (pick `utf-8` if
  offered else `utf-16`; default `utf-16`), `workspace.configuration`,
  `workspace.workspaceFolders`, `workspace.didChangeWatchedFiles.dynamicRegistration`,
  `workspace.codeLens.refreshSupport`.

### 7.2 Position encoding and conversions

- Internal positions are byte offsets (flat or origin); `internal/lsp`
  converts to/from LSP `(line, character)` for the negotiated encoding
  (`utf-8` byte columns, or `utf-16` code-unit columns; default UTF-16).
  Lines end at `\n`, `\r\n`, or bare `\r`; the line-ending bytes are not part
  of line content; offsets at EOF map to the final line/column. Surrogate
  pairs count as 2 UTF-16 units; invalid UTF-8 bytes count as single units
  deterministically (UTF-8 preferred when offered). Round-trip and mixed
  line-ending tests are required.
- Document URIs are normalized `file://` URIs in canonical vscode-uri encoding;
  paths are percent-encoded once (spaces and literal `%XX` sequences
  round-trip) and decoded once on the host-path boundary; Windows drive paths
  use a leading slash with canonical drive-letter/colon encoding
  (`file:///c%3A/...`), matching the LSP transport. Non-`file` URIs are accepted
  only as open-document overlays and are inert in Phase 2 (no analysis,
  diagnostics, lenses, hover, or disk/include resolution; `untitled:` is not
  treated as a standalone unit).

### 7.3 Document lifecycle and snapshots

- Full sync: `didOpen` stores overlay text/version/language ID; `didChange`
  (full text) replaces content and bumps snapshot; `didClose` removes overlay
  and reverts to disk for closed files (cart documents remain in workspace
  registry if discovered). `didSave` is a no-op for content (overlay already
  current; disk watcher/config reload handled separately).
- Document classification:
  - `.p8` by URI path extension → cart unit (always, even outside workspace
    roots/excludes when opened).
  - `.p8.png` / `.p8.rom` → binary cart handling (§3.1).
  - `.lua`: if included by one or more discovered carts → analyzed in each
    parent cart context (diagnostics published on the `.lua` doc from those
    contexts; budget surfaces only via parent cart/informational lenses). If
    not included by any cart: standalone unit only when it matches
    `files.standaloneLuaGlobs` of its owning folder/config or was opened with
    language ID `pico8-lua`; otherwise the document is inert (no diagnostics/
    features). Plain `lua` didOpen never opts into standalone mode by itself.
  - Standalone `.lua` matching globs but later included by a cart → cart
    context wins (no duplicate standalone unit).
- **Concurrency:** each change produces a new immutable `workspace.Snapshot`
  (copy-on-write/derived); analysis runs with cancellation/version checks;
  handlers read a single snapshot for the whole request. Incoming LSP
  messages are dispatched in wire order (while the read loop remains free for
  client callbacks), so notifications and subsequent requests cannot overtake
  each other. Stale analysis results are never published or applied.
- **Discovery:** on initialize (and workspace-folder changes), recursively
  find `.p8` files under each workspace folder, skipping any directory whose
  name starts with `.` and any path/directory matching `workspace.exclude`
  (§8.1); do not traverse directory symlinks inside the tree (an explicitly
  configured workspace-root symlink is resolved); canonicalize and dedupe
  paths (deepest folder owns a file in nested roots); opened documents outside
  roots are tracked session-wide. `workspace/didChangeWatchedFiles` registration is
  limited in Phase 2 to `**/.picolsp.json` (when dynamic registration is
  supported) for config reload; broader `.p8`/`.lua` watchers and background
  indexing belong to Phase 5. Closed files are read from disk on demand.

### 7.4 Handlers in Phase 2

- Lifecycle: `initialize`, `initialized`, `shutdown`, `exit`.
- Notifications: `textDocument/didOpen`, `didChange`, `didClose`, `didSave`
  (no-op), `workspace/didChangeConfiguration` (re-pull settings/reload),
  `workspace/didChangeWorkspaceFolders` (recompute roots/ownership),
  `workspace/didChangeWatchedFiles` (`.picolsp.json` reload).
- Requests: `textDocument/codeLens` (cart/standalone budget lens; included
  `.lua` informational lenses; empty otherwise), `textDocument/hover` (budget
  anchor line breakdown only; null elsewhere), plus standard client requests
  the server sends (`workspace/configuration`, `client/registerCapability`,
  `workspace/codeLens/refresh`, `window/showMessage`).
- Server notifications: `textDocument/publishDiagnostics`.
- Workspace folders: `workspaceFolders` or `rootUri`/`rootPath` fallback;
  per-folder effective config; file outside any folder uses defaults +
  global settings (if any) and has no `.picolsp.json`.

## 8. Configuration and CLI

### 8.1 Configuration schema (Phase 2 active keys)

- Shared schema for workspace-root `.picolsp.json` (one per workspace folder
  root; no nested config files) and LSP settings section `picolsp`, also
  checked in as `docs/schemas/picolsp.schema.json` for editor/docs
  consumption. Runtime validation is hand-written per-key in `internal/config`
  (no JSON-Schema library dependency); contract tests verify schema document
  and validator agree on canonical good/bad configs.
- Precedence per workspace folder: built-in defaults < root `.picolsp.json` <
  LSP settings returned by `workspace/configuration` for section `picolsp`
  scoped to that folder. Merge is per key; maps (`diagnostics.severities`)
  merge key-wise (higher layer overrides individual codes); arrays replace
  lower layer when present.
- Active keys and defaults:
  - `files.standaloneLuaGlobs`: `[]` (string array of glob patterns relative
    to folder root)
  - `workspace.exclude`: `[]` (string array; hidden directories are always
    skipped by discovery rule independent of this list)
  - `budget.warningThreshold`: `90` (integer 1–100)
  - `budget.warnings`: `true`
  - `budget.codeLens`: `true`
  - `diagnostics.severities`: `{}` (map code → `error`/`warning`/
    `information`/`hint`/`off`; Phase 2 supports the four budget codes
    `token-threshold`, `token-limit`, `char-threshold`, `char-limit`; later
    phases register additional codes)
- Reserved/inactive keys accepted for forward compatibility but with no
  behavior in Phase 2: `metaFiles`: `[]` (Phase 4), `experimental.
  budgetNotifications`: `true` (Phase 7; default matches `PHASE_7.md` and
  `config.md`).
- **Glob semantics:** POSIX-style paths relative to the workspace folder;
  `*` and `?` do not cross `/`; `**` crosses path segments; `[...]` character
  classes supported; no brace expansion or `!` negation in Phase 2. Excludes
  match both file and directory relative paths (a directory excluded prunes
  its subtree; pattern `dir/**` excludes everything under `dir`). Invalid
  patterns produce a config warning and are ignored.
- **Errors:** JSON syntax/file errors → ignore file (defaults used), log +
  `window/showMessage` Warning once per load; unknown keys or invalid values →
  per-key fallback to lower layer/default, collected config warnings sent via
  log + one `window/showMessage` Warning per reload (deduplicated; no spam).
  Config reload triggers snapshot rebuild, reanalysis, diagnostics/lens
  refresh.
- Settings are pulled on `initialized`, after `workspace/didChangeConfiguration`,
  and when `.picolsp.json` changes; if client lacks `workspace.configuration`
  capability, only defaults + file config apply.

### 8.2 `picolsp tokens` (cart-aware extension)

- Accepts `.p8` text carts (assembled totals + breakdown), flat `.lua`/text
  files (Phase 1 flat counting), and stdin `-` (flat). `.p8.png`/`.p8.rom`
  rejected with clear error.
- Human output: flat file as Phase 1 (`<path>: <tokens> tokens, <chars>
  chars`). Cart:
  ```text
  game.p8: 7420 tokens, 41200 chars
    Tab 1 (init): 3000 tokens, 18000 chars
    lib.lua: 4420 tokens, 23200 chars
  ```
  Breakdown lines use the §4.4 contributors sorted the same way; omitted when
  empty. Multiple paths add a final `total:` line as in Phase 1.
- `--json`: Phase 1 schema fields (`schemaVersion: 1`, `files[]`, `total`)
  plus for cart entries optional `"breakdown": [{"label","uri","kind",
  "tab": <0-based ordinal, omitted for files>, "tokens", "chars"}]` and
  `"path"` for file contributors; flat entries unchanged. Include/structural errors
  are reported to stderr for human mode and in a `"diagnostics"` array
  (`{code, severity, message, uri?, start?, end?}`) for JSON mode; exit code
  1 when diagnostics include Error severity or on I/O/usage errors, else 0.
  (This extends the Phase 1 JSON contract additively; Phase 1 spec notes the
  extension.)

### 8.3 `picolsp check` (minimal Phase 2 version)

- Implemented in Phase 2 for cart/include/syntax/budget diagnostics over paths
  (`.p8` carts, flat `.lua`/text files treated as standalone units; stdin `-`
  flat). Type/annotation diagnostics arrive in Phase 4; `check` gains them
  when available.
- Output: human lines `<path>:<line>:<column>: <severity> <code>:
  <message>` (1-based line/column for CLI) or `--json` schema v1:
  `{"schemaVersion":1,"files":[{"path","tokens","chars","diagnostics":
  [{"code","severity","message","uri"?,"start","end",
  "relatedInformation"?}]}], "total":{...}}` where `start`/`end` are 0-based
  byte offsets in the origin file/path; `uri` is present when a diagnostic is
  anchored in an included origin file different from the checked root.
  Per-file I/O failures in JSON mode use `{"path": ..., "error": "...",
  "diagnostics": []}` and omit `tokens`/`chars` (mirroring `tokens --json`).
  Breakdown optional as in §8.2. Exit 0 if no Error-severity diagnostics, 1
  if any Error or I/O/usage error.
- `picolsp version`/`--version` remain as Phase 0/1 (server version + PICO-8
  target); `serve` alias remains unnecessary.

## 9. Fixtures, tests, and verification

### 9.1 Fixtures

- Categories: `testdata/carts/<slug>/` (structural tolerance/future version/
  binary fixtures via `main.p8` or raw files), `testdata/includes/<slug>/`
  (`main.p8`/`main.lua` root + included files; oracle counts via PICO-8
  `INFO` where applicable), continuing `counting/`/`parser/` flat fixtures.
- Manifest schema: Phase 0 `meta.json` + optional `expected.syntaxErrors` and
  Phase 2 expectations as needed. Diagnostic goldens live alongside as
  `diagnostics.golden.json`: array of `{file, code, severity, start, end}`
  where `file` is the path relative to the fixture directory (origin file),
  `start`/`end` are byte offsets in that file; messages are not golden
  (asserted by unit tests/contains-checks). Budget expectations use
  `expected.tokens`/`expected.chars` from `INFO` on the assembled cart;
  fixtures with includes record capture method in `notes` and optionally
  `capture.p8`.
- Third-party fixtures only with permissive license/provenance (Phase 0
  rules). Probe fixtures from `quirks.md` (`INC-*`, `CART-*`, `CHAR-*`) reuse
  this layout.
- Optional external corpus runner: extend the Phase 1 env-var-gated test
  (`PICOLSP_EXTERNAL_CORPUS`) to also process `.p8` carts through the Phase 2
  pipeline (not run in CI by default).

### 9.2 Required tests and verification

- **Unit tests:** cart header/section/tab parsing and lossless invariants;
  structural diagnostics; include scanning/resolution (mock resolver for
  missing/nested/invalid/unsupported/repeated/self-include); assembly
  segments/synthetic bytes/source-map round trips (every segment boundary,
  repeated includes, origin↔flat); contributor attribution including
  multi-byte glyphs and synthetic bytes; threshold math boundaries
  (`threshold*limit` exact edge, `limit`, `limit+1`, threshold 1/100);
  config parser/merger/validation/glob matching/precedence/fallback; position
  conversion (LF/CRLF/CR, UTF-8/UTF-16, emoji/P8SCII, invalid bytes, EOF);
  unsupported binary handling.
- **Golden tests:** `counting/` oracle fixtures through flat and cart assembly
  match `INFO`; `includes/` assembled totals match oracle; `parser/`
  acceptance fixtures parse with zero diagnostics; golden diagnostic fixtures
  match codes/severities/spans.
- **LSP integration tests:** headless harness over in-memory pipes and a
  subprocess stdio smoke test: initialize capabilities/position encoding,
  open cart → diagnostics/code lens/hover; edit invalidating budget →
  updated diagnostics/lens; included `.lua` edits update parent cart;
  included `.lua` lens; standalone `.lua` opt-in by glob and `pico8-lua`;
  inert unrelated `.lua`; missing/nested include diagnostics; config
  precedence and `.picolsp.json` reload/warnings; workspace folder exclusion
  and hidden-directory skipping; unsupported binary open/close;
  `workspace/codeLens/refresh` path when supported and fallback; shutdown/
  exit. Manual dogfooding in a real editor (e.g. Neovim built-in LSP) via
  stdio to confirm setup instructions.
- **CLI tests:** `tokens` and `check` human/JSON/exit codes for flat, cart,
  include-error, and binary inputs.
- **Benchmarks:** max-size cart assembly/analysis, include-heavy cart,
  source-map lookup; baseline recorded in Phase 2; Phase 8 CI compares.

## 10. Probe gates and spec maintenance

- `INC-*` → directive grammar/recognition, resolution path forms, `.p8:N`
  index base/tab selection, replacement newline/CRLF semantics, `.p8` include
  marker content, `.lua`-as-cartridge include behavior, nested diagnostics.
- `CART-*` → tab marker matching, duplicate `__lua__` behavior, section
  delimiter tolerance, future header version handling, highest known format
  version.
- `CHAR-*`/`TOK-*` → limits and counting rules consumed by budget math and
  assembly accounting (e.g., whether directive lines/`-->8` markers count).
- `SYN-*` → syntax diagnostics surfaced through Phase 2 for cart/included
  documents.
- Open follow-up probes (not blocking Phase 2 exit): absolute/peculiar include
  path forms beyond the host `filepath.Join` semantics documented in §4.2,
  and exact PICO-8 treatment of non-digit/negative `.p8:N` selectors (PICO
  probe quirks recorded in `INC-004`).
- Any probe change updates `quirks.md`, the relevant spec, fixture manifests/
  goldens, rule tables, and tests together. Provisional code paths must remain
  probe-tagged data/constants.

## 11. Out of scope for Phase 2

- Completion/hover docs/signature help/go-to-definition/document symbols
  (Phase 3); LuaCATS/type checking/meta files (Phase 4); workspace-wide
  index/references/rename/workspace symbols/multi-root hardening (Phase 5);
  semantic tokens/formatting/inlay hints/folding/code actions (Phase 6);
  editor plugins and optional custom budget notification/command protocol
  (Phase 7); release/signing/CI hardening (Phase 8).
- Binary cart decoding, asset validation/editing, compressed-code-size
  feedback, token-optimization analytics, incremental text sync, pull
  diagnostics, remote/network file systems beyond `file://` overlays.

## 12. Implementation record (2026-12-19)

- **Packages:** `internal/cart` (lossless `Parse`, sections/code regions/tabs,
  structural findings, code-region replacement helpers); `internal/assembly`
  (`Assemble`, line-state directive scanning, `#include` resolution,
  normalization/tab quirks, source map, contributor spans, include
  diagnostics); `internal/config` (defaults, per-key validation, layering,
  POSIX glob matching, warnings); `internal/analysis` (assembled unit
  analysis, origin-mapped diagnostics with nested-line suppression, budget
  diagnostics/severity overrides, breakdown, lens/hover markdown, content
  hashes); `internal/workspace` (folders, excludes, overlays, discovery,
  snapshots, publish targets, include graph); `internal/lsp` (lifecycle,
  capability negotiation, UTF-8/UTF-16 position codec, stdio/TCP transport,
  snapshot refresh, diagnostics/code lens/hover, config pull/watch, logging
  levels); `cmd/picolsp` (server flags, cart-aware `tokens`, minimal `check`).
- **Probe results:** `INC-001`..`INC-008`, `CART-001`..`CART-005`, and
  `CHAR-006` (plus bare-CR loader details in `CHAR-003`) recorded in
  [quirks.md](quirks.md). Directive grammar is lowercase-only with
  spaces-only separator; `.p8:N` is 0-based; tab markers are exact interior
  `-->8` lines; assembly newline/CRLF/NUL/bare-CR and `.p8` tab replacement
  rules match recorded `INFO` probes and fixtures.
- **Fixtures:** `testdata/carts/` (`future-version`, `missing-header`,
  `missing-lua`, `duplicate-lua`, `tab-marker-exactness`,
  `unsupported-binary`) and `testdata/includes/` (`basic` 43/282/206,
  `plaintext-newline` 6/9/9, `plaintext-crlf` 6/10/10, `p8-tab-all` 6/7/7,
  `p8-tab-selected` 3/4/4, `directive-grammar`, `directive-context`,
  `include-errors`, `lua-root`) with
  `diagnostics.golden.json`; `testdata/quirks/` loader fixtures also pass
  through Phase 2 assembly against their captured `INFO` counts.
- **Verification:** unit/fixture tests for cart/assembly/config/workspace/
  analysis/position/LSP/CLI; in-memory LSP integration tests plus subprocess
  stdio smoke and malformed-frame smoke; `mise run check` and
  `mise run cross` pass; fuzz smoke targets `FuzzCartParse` and
  `FuzzAssemble` run clean. Manual editor dogfooding confirmed with Neovim
  0.13.0 headless built-in LSP (`vim.lsp.start` + `--stdio`): initialize,
  initial `publishDiagnostics`, `textDocument/codeLens`, budget-anchor hover,
  and edit-refreshed syntax diagnostics all passed. Optional external corpus
  runners: `PICOLSP_EXTERNAL_CORPUS=/path go test ./internal/analysis -run
  TestExternalCartCorpus` and the Phase 1 parser corpus runner.
- **Benchmarks recorded locally:** Go 1.27.5, linux/amd64, AMD Ryzen 7
  7840U; max cart input = 65,535 code chars / 8,190 tokens; run with
  `go test ./internal/assembly ./internal/analysis -run '^$' -bench .
  -benchmem -count=1`:
  - `BenchmarkAssembleMaxCart-16` ~1.81 ms/op, ~36 MB/s, 4.7 MB/op, 98 allocs
  - `BenchmarkAssembleIncludeHeavy-16` (200 includes) ~0.32 ms/op, 656 KB/op,
    2,120 allocs
  - `BenchmarkSourceMapLookup-16` ~1.42 µs/op, 112 B/op, 3 allocs
  - `BenchmarkAnalyzeMaxCart-16` ~5.92 ms/op, ~11 MB/s, 9.7 MB/op, 22,110
    allocs
  - Compare manually or in Phase 8 CI; no CI benchmark gate in Phase 2.
