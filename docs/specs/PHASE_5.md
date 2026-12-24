# Phase 5 — Workspace Intelligence and Refactoring

**Status:** Stable (Phase 5 implemented; probes ID-*/INC-* verified; see §10)
**Phase:** 5
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_2.md](PHASE_2.md), [PHASE_3.md](PHASE_3.md),
[PHASE_4.md](PHASE_4.md), [quirks.md](quirks.md),
[workspace.md](workspace.md)

## 1. Purpose and scope

Phase 5 adds cross-cart workspace awareness and safe refactoring:

- the workspace-wide index over all discovered carts, configured standalone
  `.lua` units, their include graphs, and configured meta files;
- file-watcher lifecycle, background indexing with progress/cancellation,
  content-hash invalidation, and snapshot/caching infrastructure;
- find-references, rename (with `prepareRename` validation, shared-`.lua`
  conflict handling, and atomic multi-file edits), workspace symbols, and
  cross-cart navigation through `#include` relationships;
- editor file-operation support (`willRenameFiles`, `didRenameFiles`,
  `didDeleteFiles`) including rewriting `#include` paths;
- full per-workspace-folder configuration, standalone-glob matching, and
  multi-root behavior;
- workspace fixtures, integration tests, and large-workspace benchmarks.

**Boundaries:** Phase 2–4 unit analysis behavior is reused and extended; no
semantic tokens/formatting/inlay hints/folding/code actions (Phase 6), plugins
(Phase 7), or release tooling (Phase 8). Cross-cart symbol relationships exist
only through `#include` resolution; unrelated carts never share symbol
identities even with identical names.

**Probe gates:** identifier case/validity rules for query matching and new
rename names (`[PROBE: ID-*]`, Phase 1 rules), and `#include` path forms for
file-rename edits (`[PROBE: INC-*]`). Probe-tagged rule tables remain
data-driven.

## 2. Packages and architecture

| Package | Responsibility |
|---|---|
| `internal/workspace` | Folders/ownership, effective configs, discovery registry, include graph, overlays, watchers, background indexer, progress/cancellation, immutable `workspace.Snapshot` |
| `internal/analysis` | Per-unit outputs extended with symbol/occurrence tables, reference-query helpers, type/annotation occurrence spans for shared `.lua` contexts |
| `internal/index` | Workspace-wide symbol/reference index built from unit outputs: symbol keys, occurrence lookup by name/case rules, workspace-symbol query, reference aggregation |
| `internal/refactor` | Pure rename/prepareRename plan/conflict engine and file-rename `#include` rewrite planner (returns edits/diagnostics/errors; no LSP types) |
| `internal/lsp` | New request handlers + file-operation and watcher registrations |

All results are derived from one immutable snapshot per request. Unit
analyses remain cached by content hashes; the workspace index is derived data
rebuildable from unit outputs.

## 3. Workspace snapshot, indexing, and lifecycle

### 3.1 Folders, ownership, and effective config

- Workspace folders come from `workspaceFolders` (or `rootUri`/`rootPath` as
  a single folder); `workspace/didChangeWorkspaceFolders` adds/removes roots.
  Roots are canonicalized; duplicate roots dedupe.
- **Ownership:** every file belongs to the workspace folder with the deepest
  matching root prefix (innermost wins for nested roots); a file is never
  analyzed twice for the same role. Files outside any folder (opened `.p8` or
  opt-in standalone `.lua`) use defaults + global user settings (if any) and
  have no `.picolsp.json`.
- **Effective config per folder** (Phase 2 precedence extended to all
  fields): defaults < folder-root `.picolsp.json` < LSP settings returned by
  `workspace/configuration` scoped to that folder (section `picolsp`). No
  nested `.picolsp.json`, no inheritance between roots. `files.
  standaloneLuaGlobs`, `workspace.exclude`, `metaFiles`, budget/diagnostic/
  inlay-hint settings are per folder.
- Config reload (`didChangeConfiguration`, `.picolsp.json` watched event,
  folder changes) reloads affected folders, rebuilds snapshots, invalidates
  caches by config hash, reindexes, republishes diagnostics/code lenses.
- **Standalone `.lua` globs:** patterns match files under the owning folder
  (POSIX relative paths, Phase 2 glob semantics) only when not excluded by
  `workspace.exclude` or the hidden-directory rule; open documents still
  analyzed via explicit language ID. A `.lua` included by any discovered cart
  is analyzed in cart contexts only (no standalone unit); otherwise matching
  globs make it a standalone unit. Changing globs adds/removes standalone
  contexts and reindexes.

### 3.2 Index membership and include graph

- Indexed units: every `.p8` cart discovered under each folder (hidden dirs +
  `workspace.exclude` skipped, directory symlinks not traversed) plus opened
  `.p8` docs outside roots; configured standalone `.lua` units; configured
  `metaFiles` (as definition-only sources per folder).
- Explicit `#include` targets are always followed even if excluded or outside
  the workspace root (read-only); they join the including cart's unit context
  but their directories are not scanned for additional carts unless inside a
  workspace folder.
- Shared `.lua` files remain one physical file analyzed per parent cart
  context; index records per-context occurrences and physical locations;
  queries dedupe physical locations.
- `.p8.png`/`.p8.rom` are never indexed. Untitled/non-file documents remain
  session-only and are not workspace-indexed.

### 3.3 Watchers and file lifecycle

- When the client supports `workspace.didChangeWatchedFiles.
  dynamicRegistration`, register per workspace folder watchers with kind
  Create|Change|Delete (value 7) for globs `**/*.p8`, `**/*.lua`,
  `**/.picolsp.json` (base = folder URI), tracked by registration ID;
  unregister on folder removal/reinitialization. Without support, no disk
  watchers are registered (open-document notifications and config reload on
  requests still work).
- Watched events: Created/Changed/Deleted `.p8`/`.lua` add/remove/modify units
  and include edges, invalidate only affected units via reverse include graph
  (cart → contributors; file → parent carts/standalone units), update index,
  republish/clear diagnostics, refresh code lenses. `.picolsp.json` reloads
  the folder config. Events are coalesced in a short debounce window
  (`watchDebounce = 150ms` constant, implementation-tested with a fake clock);
  request cancellation/versioning prevents stale publications.
- Open documents always override disk for analysis and include resolution;
  `didClose` falls back to disk content (re-analyzing if changed); watched
  disk events update closed-file state. `didSave` remains a no-op for content.
- Editor file operations: `didRenameFiles`/`didDeleteFiles` notifications
  update the registry/include graph/index immediately (idempotent with any
  later watcher events); see §5 for `willRenameFiles`.

### 3.4 Background indexing, progress, caching, performance

- Initial discovery and indexing run asynchronously after `initialized` and
  after folder/config changes. Open-document analysis stays prioritized over
  background warm-up.
- When the client supports `window.workDoneProgress`, report indexing with a
  `$/progress` workDoneProgress token (begin/report/end; one shared token
  `picolsp/index`; report processed/total units). Without support, index
  silently. Indexing is cancellable and restarts on newer snapshots; requests
  needing not-yet-indexed units
  (`workspace/symbol`, `references`, `rename`, file operations) await the
  current index build or analyze required units on demand, honoring request
  cancellation.
- Caches: per-file parse/counter results keyed by content hash; per-unit
  analysis keyed by hash of all contributing file contents + effective config
  + meta file hashes; per-unit index data derived from the same cache.
  Cache entries unreferenced by the current snapshot and not open are
  evicted on snapshot refresh (no persistent disk cache, no separate LRU
  tuning in Phase 5). Compiled lookups use content-addressed immutable
  structures so handlers never block on locks while reading a snapshot.
- Benchmarks (synthetic workspaces, baseline recorded): workspace with many
  carts/shared includes/large files measuring index build,
  references/rename/workspace-symbol latency, memory, and invalidation on a
  single edit. Persistent caches may be revisited in a later phase if needed.

## 4. References and symbol queries

### 4.1 Symbol identity and occurrence tables

- Per-unit analysis emits occurrences `{symbolKey, role (declaration |
  reference | write), origin span, origin URI}` keyed by:
  - locals/params/loop vars: `(unitID, bindingID)` lexical binding;
  - globals/functions: `(unitID, normalizedGlobalName)` per cart context;
  - table/class members: `(owner binding/type key, normalizedMemberName)`;
  - annotation type names: `(unitID or meta scope, type name)` resolved to
    their `@class`/`@alias`/`@enum` declaration;
  - built-ins: `catalog:<normalized name>` when no user symbol shadows it.
- Normalization uses `[PROBE: ID-*]` case rules; original spelling/ranges are
  preserved for display and edits.
- Shared `.lua` physical occurrences appear in every parent unit context with
  that context's symbol keys; index queries union results and dedupe by
  physical `(URI, span)`.

### 4.2 Find references

- `textDocument/references` resolves the symbol at the cursor:
  - user symbols: exact binding/lookup semantics from Phase 3–4 (locals
    respect shadowing; globals per cart context; static table members incl.
    dot and constant-string bracket keys, colon/dot methods; annotation type
    names; overloads map to the function symbol; generic params local to
    declaration);
  - dynamic keys (`t[k]`), unknown receivers, and unrelated carts are never
    matched; include relationships are the only cross-cart path;
  - cursor on built-in catalog usage returns all indexed uses resolved to
    that built-in (not shadowed), sorted/deduped;
  - cursor on whitespace/comments/non-code/unresolved symbol returns `null`.
- Shared `.lua`: cursor occurrence is resolved in every parent cart context;
  results are the union across contexts mapped to physical locations, deduped
  and sorted by URI/position. `context.includeDeclaration` controls whether
  declaration occurrences are included (default honoured per LSP).
- Results are `Location[]` with origin file/tab positions (included `.p8`
  mapped to origin cart tabs via the Phase 2 source map; annotation
  occurrences map to comment spans). Requests are cancellable; no artificial
  result cap (cancel/performance handled by index).

## 5. Rename and file operations

### 5.1 `textDocument/prepareRename`

- Valid cursor positions (on a renameable symbol occurrence) return
  `{range, placeholder}` where `range` covers the symbol token (string
  bracket keys: inner key span; annotation occurrences: identifier span) and
  `placeholder` is the current spelling.
- Refusals return a JSON-RPC error with LSP code `RequestFailed` (-32803) and
  an explanatory message:
  - cursor not on a symbol occurrence → `null` response;
  - built-in catalog symbols → message identifying it as a built-in API name
    (manual link in hover);
  - dynamic/unresolved/unknown/dynamic-key occurrences → message;
  - shared `.lua`/multi-context inconsistency (declaration/occurrence resolves
    to different bindings/kinds/declarations across parent carts) → message
    listing conflicting cart URIs;
  - symbols with no editable code/annotation location (virtual/external-only)
    → message.
- Reason templates are fixed strings (exact wording locked by tests), e.g.:
  `cannot rename built-in PICO-8 API symbol '<name>'`,
  `cannot rename '<name>': it resolves differently across including carts:
  a.p8, b.p8`.

### 5.2 Rename validation and edit construction

- **New name validation:** must be non-empty; must match PICO-8 identifier
  grammar/case rules (`[PROBE: ID-*]`) and not be a keyword (case-normalized
  comparison); field renames require a valid identifier (kept as dot or
  string-key form as appropriate); invalid → `RequestFailed` with clear
  message.
- **Conflict checks** (normalized-name comparisons):
  - globals: new name must not match a catalog built-in API/callback name and
    must not collide with another global definition in any affected cart
    context;
  - locals/params/loop vars: must not collide with another binding of the
    same name in the same scope/namespace (target itself excluded);
  - table/class members: must not collide with another member on the same
    owner/class (including inherited fields? inherited collision refused);
  - annotation type names: must not collide with another type declaration in
    the same type namespace across affected contexts/meta scope;
  - `@generic` params: no collision within their declaration.
  Conflicting renames are refused (no partial edits).
- **Edit set:** replaces symbol token spans only, preserving quotes/brackets
  (string-key rename edits the inner key text), delimiters, whitespace, and
  line endings; comment/annotation edits only inside comment text spans;
  never header/section delimiters/non-code regions. Edits sorted per document
  in descending byte order, verified non-overlapping; returned as
  `WorkspaceEdit{changes: {uri: TextEdit[]}}` (origin URIs/locations).
- **Shared `.lua` and multi-cart semantics:**
  - analyze the target occurrence/declaration in every parent cart context;
  - if all contexts agree on the same physical declaration/binding kind,
    rename the physical declaration plus every true reference across all
    parent carts (cart `.p8` tabs and other included files), deduped by
    physical location, in one atomic edit set; shared locals declared in the
    `.lua` are one physical binding whose per-cart references are all updated;
  - shared globals include all true references/definitions in each parent
    context (including extra cart definitions/uses); check conflicts in every
    affected context;
  - if contexts disagree (target resolves differently, e.g. shadowed by a
    parent cart's preceding local, different binding kind, type conflict for
    declaration identity), refuse via `prepareRename`/`rename` messages;
    occurrences shadowed in one context are not edited there;
  - any failed/conflicting/unavailable context aborts the whole rename
    (never partial).
- **Type annotations:** `@class`/`@alias`/`@enum` declarations are a separate
  type-level namespace resolved by cursor context (`@` comment position vs
  code position). Renames update declaration name and all resolved annotation
  references (`@type`, `@param`, `@return`, `@field`, `@cast`, `@generic`,
  nested type expressions) within the affected compilation/meta scope,
  including meta-file declarations shared across a folder. Overloads are not
  symbols (function symbol covers all). `@generic` params rename only within
  their declaration's annotations.
- **Rename response:** `WorkspaceEdit` with all edits or `null` only when
  there are no changes (normally an error/refusal); no server-side application
  of edits; clients apply standard edits.

### 5.3 File operations (`#include` paths)

- Server capability: `workspace.fileOperations` with filters:
  - `willRename`/`didRename`: pattern `**/*.{lua,p8}` (file scheme);
  - `didDelete`: pattern `**/*.{lua,p8}`.
  (Clients that do not advertise/send these keep working via watcher events.)
- **`workspace/willRenameFiles` handler:** for each renamed file pair
  (old→new URI), find every `#include` directive across indexed carts/
  standalone roots whose resolved target is the old file (path resolution per
  `[PROBE: INC-*]`), and rewrite the filename portion to the new relative
  path from the cart's directory:
  - edit span covers only the filename portion of the directive line (not
    `#include`, whitespace, or `.p8:N` suffix; tab selector suffix preserved
    for `.p8` targets);
  - preserve directive keyword casing, leading/trailing whitespace, and path
    separator style (use `\` if original filename used it, else `/`); write
    a clean relative path (`.`/`..` segments as computed; leading `./` not
    added);
  - only directive lines in code regions are edited; non-code/header bytes
    untouched; edits non-overlapping, sorted descending, returned as a
    `WorkspaceEdit` (`changes`);
  - no edits when paths are outside `file` scheme, target directories, or no
    directive resolves to the renamed file; conflicts/invalid relative paths
    are skipped with a log warning (no destructive partial paths).
- **`didRenameFiles` / `didDeleteFiles`:** update registry/include
  graph/index and diagnostics immediately (idempotent with watcher events).
  If clients do not support file operations, watchers still keep the index
  consistent, but include paths are not rewritten.

## 6. Workspace symbols

- Capability `workspaceSymbolProvider: true`; request `workspace/symbol`
  returns `WorkspaceSymbol[]` sorted/deduped.
- **Included symbols:** user-defined globals/functions, table/class members
  and methods, LuaCATS `@class`/`@alias`/`@enum` declarations, and statically
  declared enum member constants as `EnumMember` from indexed carts,
  configured standalone `.lua` units, shared includes, and configured user
  meta files. Excluded: locals/params/generic
  parameters, catalog built-ins, anonymous/dynamic symbols, non-code content.
  Shared files/symbols appear once per physical definition (deduped across
  parent carts); overloaded functions appear once.
- `name` = simple symbol name; `containerName` = physical file basename
  (`game.p8`, `lib.lua`, `lib.meta.lua`); `location` = origin URI + selection
  range of definition name token (full definition range optional); LSP
  `SymbolKind` mapping: functions → Function, methods → Method, variables/
  globals → Variable, fields → Field, `@class` → Class, `@enum` → Enum, enum
  members → EnumMember, `@alias` → TypeParameter.
- **Query/ranking:** match query against name (case-normalized per `[PROBE:
  ID-*]`); empty query matches all; rank categories: exact match (0) > prefix
  (1) > substring (2), then relative path ascending, start byte ascending,
  symbol kind ascending, name ascending. Result cap **1000** entries after
  sorting; no resolve provider.
- Type names are searchable in workspace symbols; symbol name collisions
  across carts remain separate entries with distinct locations/containers.

## 7. LSP capabilities and handlers added

- Capabilities added in `initialize` result (beyond Phases 2–4):
  - `referencesProvider: true`
  - `renameProvider: { "prepareProvider": true }`
  - `workspaceSymbolProvider: true`
  - `workspace.fileOperations`: `{ "willRename": { "filters": [...] },
    "didRename": { "filters": [...] }, "didDelete": { "filters": [...] } }`
    (filters per §5.3)
- Notifications/requests: `textDocument/references`,
  `textDocument/prepareRename`, `textDocument/rename`, `workspace/symbol`,
  `workspace/willRenameFiles`, `workspace/didRenameFiles`,
  `workspace/didDeleteFiles`, dynamic `client/registerCapability`/
  `unregisterCapability` for watchers, `$/progress`.
- Capability-dependent degradation: without dynamic watcher support rely on
  open docs/config reload; without `workDoneProgress` index silently; without
  file-operation support include paths are not rewritten (watchers/did
  events still keep index consistent where delivered).

## 8. Fixtures, tests, verification

- **Fixtures:** `testdata/workspace/<scenario>/` directories contain
  multiple carts, includes, meta files, and per-folder `.picolsp.json` plus
  golden outputs: `references.golden.json` (`[{file,start,end}]`),
  `rename.golden.json` (either edit maps per file or expected refusal
  message), `workspace-symbols.golden.json` (ordered names/URIs/ranges),
  `file-rename.golden.json` (include rewrite edits). Scenarios: shared `.lua`
  multi-cart consistent/conflicting rename; shadows across carts; member/
  method/annotation/class/alias/generic rename and conflicts; built-in
  reference/rename; multi-root nested ownership + per-folder config/globs;
  exclude/include-outside-root; watchers create/change/delete; folder
  add/remove; config reload.
- **Unit tests:** index key/occurrence construction and dedupe; reference
  resolution incl. shadowing/include boundaries/built-ins/annotations;
  prepareRename refusal messages and name validation; conflict checks; edit
  sorting/non-overlap; shared-`.lua` atomic/refusal logic; include-path
  rewrite preservation (keyword case, separators, `.p8:N` suffix);
  workspace-symbol ranking/cap/container/kinds; ownership/glob/config merge;
  debounce/coalescing with fake clock; cache invalidation/eviction.
- **LSP integration tests:** headless harness with real notifications:
  initialize with folder/workspace capabilities; background indexing progress
  begin/report/end; workspace/symbol queries; references/rename across carts;
  refusal errors; watcher registration/unregistration and file events;
  `willRenameFiles` edits and `didRenameFiles` graph updates; config/folder
  changes; cancellation of long queries; fallback when capabilities absent.
- **Benchmarks:** synthetic large workspace (many carts, shared includes,
  max-size-ish files): index build, references, rename planning,
  workspace-symbol query latency/memory; recorded baseline for Phase 8.
- **Probe updates:** `ID-*` affects matching/validation and `INC-*` affects
  include-path resolution/rewrites; rule tables update spec/fixtures/tests
  together.
- **Exit verification:** matches ROADMAP Phase 5 exit criteria (references/
  rename across tabs/includes/carts with conflict validation; workspace
  symbol/cross-cart navigation respects excludes/config; multi-root config
  and watcher invalidation; large-workspace benchmarks/memory tracked).

## 9. Out of scope for Phase 5

- Call hierarchy/type hierarchy, code actions/refactors beyond rename (e.g.
  extract to include file), semantic tokens/formatting/inlay hints/folding
  (Phase 6), plugins (Phase 7), release/benchmark CI gating (Phase 8).
- Persistent on-disk indexes/caches; cross-cart symbol relationships without
  `#include`; dynamic-key/string-eval field references; rename of built-in
  API symbols or catalog aliases/classes.

## 10. Implementation notes

- Implemented packages: `internal/index` (occurrence tables, references,
  rename occurrence collection, workspace symbols, meta-file scanning),
  `internal/refactor` (pure rename/prepareRename validation/conflict engine
  and `#include` rewrite planner across carts/standalone roots),
  `internal/workspace` (standalone-glob discovery, content/config/meta-hash
  unit cache with eviction, snapshot index build, cancellable/progress
  snapshot builds), and `internal/lsp` (references, prepareRename, rename,
  workspace symbols, file operations, debounced folder watchers, background
  indexing with one shared `picolsp/index` progress token).
- Resolved open decisions: one shared indexing progress token; enum member
  constants included as `EnumMember`; fixed refusal message strings locked in
  `workspace.md` and tests.
- Fixtures: `testdata/workspace/{shared-include,shared-conflict,annotations,
  multi-root,file-rename}/` with `references.golden.json`,
  `rename.golden.json`, `workspace-symbols.golden.json`, and
  `file-rename.golden.json` checked by fixture tests.
- Verification: unit tests in `internal/index`, `internal/refactor`,
  `internal/workspace`; LSP integration tests for capabilities, progress
  begin/report/end, references/rename/refusals, workspace symbols, watcher
  registration/events/lifecycle, file operations, and fake-clock debounce.
- Benchmarks (`BenchmarkWorkspaceIndexLarge`, `BenchmarkReferencesLarge`,
  `BenchmarkRenamePlanLarge`, `BenchmarkWorkspaceSymbolsLarge`,
  `BenchmarkIncrementalSingleCartEdit` in `internal/refactor`): synthetic workspace
  with 60 carts, 5 shared include libraries, and 80 locals per cart. Local
  linux/amd64 spot baseline (Go 1.27.5, AMD Ryzen 7 7840U, `-benchtime=2x`):
  snapshot/index build ~77 ms and ~166 MB allocated/op; shared-symbol
  references ~0.48 ms, rename plan ~0.49 ms, workspace-symbol query ~35 µs,
  single-cart overlay edit snapshot ~80 ms (dominated by snapshot index
  rebuild). Baseline recorded for Phase 8 gating revisits.
