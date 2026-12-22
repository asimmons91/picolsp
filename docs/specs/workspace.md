# Workspace and Refactoring Specification

**Status:** Stable (Phase 5 implemented)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[PHASE_5.md](PHASE_5.md), [quirks.md](quirks.md)

## Scope

Workspace-wide index, include graph, references, rename, workspace symbols,
file operations (`#include` rewrites), multi-root configuration, and
performance/caching. Detailed normative rules are implemented in Phase 5;
this specification records the final behavior.

## Decisions recorded

- **Index membership:** all `.p8` carts under workspace folders (hidden dirs +
  `workspace.exclude` skipped; directory symlinks inside the tree not
  traversed, an explicitly configured root symlink resolved) plus opened
  `.p8` docs; configured standalone `.lua` units (glob-matched under their
  owning folder, not excluded/hidden/meta, and not included by a cart);
  configured `metaFiles`. Explicit `#include` targets are followed even
  outside roots/excludes (read-only). Shared `.lua` remains one physical file
  analyzed per parent cart context; `.p8.png`/`.p8.rom` never indexed;
  untitled docs session-only.
- **Lifecycle:** open buffers overlay disk; content-hash caches; dynamic
  watchers for `**/*.p8`, `**/*.lua`, `**/.picolsp.json` per folder as
  relative patterns with base folder URI and `WatchKind` 7, coalesced in a
  trailing 150 ms debounce window; reverse include-graph invalidation;
  `didRenameFiles`/`didDeleteFiles` update graph/index; `willRenameFiles`
  rewrites `#include` filename portions (preserve keyword casing/whitespace/
  separator style/`.p8:N` suffix).
- **References/rename boundaries:** prefix `.`/`:` etc. per Phase 3–4; locals
  resolve exact lexical binding with shadowing; globals/functions per cart
  context across tabs/includes; static table members (dot, constant-string
  brackets, colon/dot methods); dynamic keys never guessed; LuaCATS
  `@class`/`@alias`/`@enum` type namespace separate from values; overloads are
  one function symbol; `@generic` params local to their declaration block;
  built-ins may be referenced but not renamed; new names validated as PICO-8
  identifiers (bytes >= 0x80 allowed, only lowercase keywords reserved) and
  checked for collisions; edits code-region-only, non-overlapping, returned as
  `WorkspaceEdit.changes` in descending byte order per document.
- **Shared `.lua` rename:** analyze every parent cart context; consistent
  resolution -> atomic edit across all true references in all parent carts
  (deduped physical locations); inconsistent resolution (e.g. shadowed
  differently per cart, or one context unresolved) -> refuse in
  `prepareRename` naming conflicting carts; never partial.
- **Workspace symbols:** user-defined globals/functions/members/classes/aliases
  from indexed carts, standalone `.lua`, shared includes, and meta files;
  statically declared enum member constants are included as `EnumMember`;
  exclude locals/params/generic params/built-ins/dynamic; dedupe physical
  definitions; kinds mapped (Function/Method/Variable/Field/Class/Enum/
  EnumMember/TypeParameter for aliases); query match exact > prefix >
  substring (case-sensitive per ID-001/ID-002), then relative path, start byte,
  symbol kind, name; cap **1000**.
- **Multi-root:** each folder independent effective config; deepest matching
  root owns files; `files.standaloneLuaGlobs` matches non-excluded files relative
  to owning folder; cart inclusion wins over standalone; config reload
  reindexes.
- **Progress/indexing:** one shared `$/progress` token `picolsp/index` for
  background indexing (`workDoneProgress` begin/report/end with processed/total
  units; `window/workDoneProgress/create` requested when supported); missing
  support indexes silently; open documents are prioritized by cancelling and
  rebuilding synchronously; indexing honors cancellation and restarts on newer
  snapshots; requests that need an unindexed snapshot await it (or build on
  demand after an explicit cancel). Token cancelled via
  `window/workDoneProgress/cancel` cancels the current pass.
- **File operations:** `workspace/willRenameFiles`, `workspace/didRenameFiles`,
  and `workspace/didDeleteFiles` advertised with filters
  `{scheme: "file", pattern: {glob: "**/*.{lua,p8}", matches: "file"}}`.
  `willRenameFiles` skips non-file schemes, directory targets, and invalid
  relative paths with a log warning; no destructive partial edits.
- **Performance/caching:** immutable snapshots; per-unit caches by content/
  config/meta hashes; changed shared includes invalidate only dependent units;
  unreferenced non-open cache entries evicted on snapshot refresh;
  persistent disk cache deferred.

## Normative rules

- **Symbol identity:** occurrence tables record declaration/reference/write
  roles in origin coordinates. Binding identities compare lexical kind and
  physical declaration locations for locals/parameters/generics and inline/
  meta types; globals normalize by global namespace within a cart context;
  members include owner identity; built-ins use `catalog:<name>`; meta type
  names use the owning folder's meta scope.
- **References:** `textDocument/references` returns origin `Location[]`,
  sorted and physically deduped; `includeDeclaration` controls declaration
  occurrences. Built-in queries return all indexed non-shadowed uses across
  the workspace. Unresolved/non-code positions return `null`/none.
- **Prepare rename refusals:** cursor not on a symbol occurrence returns
  `null`. Otherwise refusals use LSP `RequestFailed` (-32803) with fixed
  messages:
  - `cannot rename built-in PICO-8 API symbol '<name>'`
  - `cannot rename '<name>': it resolves differently across including carts: a.p8, b.p8`
  - `cannot rename '<name>': symbol is unresolved or dynamically accessed`
  - `cannot rename '<name>': symbol has no editable source location`
- **Rename validation/conflicts:** new name must be non-empty, match PICO-8
  identifier grammar, and not be a lowercase keyword. Refusal messages:
  - `invalid new name '': name must not be empty`
  - `invalid new name '<name>': PICO-8 keywords cannot be used as identifiers`
  - `invalid new name '<name>': not a valid PICO-8 identifier`
  - `cannot rename '<old>' to '<new>': built-in PICO-8 API name '<new>' is reserved`
  - `cannot rename '<old>' to '<new>': global '<new>' already exists`
  - `cannot rename '<old>' to '<new>': binding '<new>' already exists in the same scope`
  - `cannot rename '<old>' to '<new>': member '<new>' already exists on '<owner>'`
  - `cannot rename '<old>' to '<new>': type '<new>' already exists in this type scope`
  - `cannot rename '<old>' to '<new>': generic parameter '<new>' already exists`
  - Renaming to the same name returns no edit; conflicts/overlap abort the whole
  rename with no partial edits.
- **Include rewrites:** filename path portion only (quotes/whitespace/keyword
  and `.p8:N` suffix preserved); separator style follows the original path
  (`\` if it contained backslashes, else `/`); no leading `./`; edits sorted
  descending per document and verified non-overlapping.

## Examples

Golden fixtures live under `testdata/workspace/`:
- `shared-include/` — references, rename, workspace symbols across carts
  sharing an included `.lua`.
- `shared-conflict/` — shadowed multi-cart rename refusal message.
- `annotations/` — meta-file class/field/enum-member symbols and type rename.
- `multi-root/` — nested ownership and per-folder standalone globs.
- `file-rename/` — whitespace and `.p8:N` preserving include rewrites.

## Edge cases and quirks

PICO-8-specific edges are tracked in [quirks.md](quirks.md):
`ID-001`..`ID-004` pin case-sensitive identifiers and bytes >= 0x80 in
identifiers; `INC-001`..`INC-008` pin include path grammar, tab selectors, and
replacement bytes used by the rewrite planner.

## Oracle evidence and fixtures

Identification/include probe rows are verified in `docs/specs/quirks.md`.
Workspace golden fixtures are tested by `internal/refactor` fixture tests;
unit/integration tests cover index identity/dedupe, reference and rename
resolution, refusals/conflicts, multi-root/standalone globs, watcher debounce
with a fake clock, file lifecycle, caching/eviction, and LSP progress/cancel.

## Open unknowns / probe tasks

None blocking Phase 5. `ID-*` and `INC-*` probe results are recorded in
`quirks.md`; ranking ties, refusal wording, watcher debounce, progress token
strategy, enum-member inclusion, and file-operation edge behavior are fixed
above and locked by tests.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-22: Phase 5 completed: finalized normative rules, fixed refusal
  messages, single shared indexing progress token, enum members included in
  workspace symbols, workspace golden fixtures and benchmarks added.
