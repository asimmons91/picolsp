# Workspace and Refactoring Specification

**Status:** Draft (Phase 0 outline; normative completion in Phase 5)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[PHASE_5.md](PHASE_5.md), [quirks.md](quirks.md)

## Scope

Workspace-wide index, include graph, references, rename, workspace symbols,
file operations (`#include` rewrites), multi-root configuration, and
performance/caching. Detailed normative rules are completed in Phase 5; this
outline captures recorded decisions.

## Decisions recorded

- **Index membership:** all `.p8` carts under workspace folders (hidden dirs +
  `workspace.exclude` skipped; directory symlinks inside the tree not
  traversed, an explicitly configured root symlink resolved) plus opened
  `.p8` docs; configured standalone `.lua` units; configured `metaFiles`.
  Explicit `#include` targets are followed even outside roots/excludes
  (read-only). Shared `.lua` remains one physical file analyzed per parent
  cart context; `.p8.png`/`.p8.rom` never indexed; untitled docs session-only.
- **Lifecycle:** open buffers overlay disk; content-hash caches; dynamic
  watchers for `**/*.p8`, `**/*.lua`, `**/.picolsp.json` per folder;
  reverse include-graph invalidation; `didRenameFiles`/`didDeleteFiles` update
  graph/index; `willRenameFiles` rewrites `#include` filename portions
  (preserve keyword casing/whitespace/separator style/`.p8:N` suffix).
- **References/rename boundaries:** prefix `.`/`:` etc. per Phase 3–4; locals
  resolve exact lexical binding with shadowing; globals/functions per cart
  context across tabs/includes; static table members (dot, constant-string
  brackets, colon/dot methods); dynamic keys never guessed; LuaCATS
  `@class`/`@alias`/`@enum` type namespace separate from values; overloads are
  one function symbol; `@generic` params local; built-ins may be referenced
  but not renamed; new names validated as PICO-8 identifiers and checked for
  collisions; edits code-region-only, non-overlapping, returned as
  `WorkspaceEdit.changes`.
- **Shared `.lua` rename:** analyze every parent cart context; consistent
  resolution -> atomic edit across all true references in all parent carts
  (deduped physical locations); inconsistent resolution (e.g. shadowed
  differently per cart) -> refuse in `prepareRename` naming conflicting carts;
  never partial.
- **Workspace symbols:** user-defined globals/functions/members/classes/aliases
  from indexed carts, standalone `.lua`, shared includes, and meta files;
  exclude locals/params/generic params/built-ins/dynamic; dedupe physical
  definitions; kinds mapped (Function/Method/Variable/Field/Class/Enum/
  EnumMember/TypeParameter for aliases); query match exact > prefix >
  substring by case rules, then deterministic path/position/kind ordering;
  cap **1000**.
- **Multi-root:** each folder independent effective config; deepest matching
  root owns files; `files.standaloneLuaGlobs` matches non-excluded files relative
  to owning folder; cart inclusion wins over standalone; config reload
  reindexes.
- **Performance/caching:** immutable snapshots; per-unit caches by content/
  config/meta hashes; background indexing with `$/progress`; open-doc
  priority; cancellable; 150 ms watcher debounce; persistent disk cache
  deferred.

## Normative rules

Outline only: the decisions above summarize the recorded workspace model;
detailed normative rules (index keys, reference/rename algorithms, file
operation edit rules, workspace-symbol ranking, caching) are finalized in
Phase 5 ([PHASE_5.md](PHASE_5.md)).

## Examples

To be added in Phase 5 (multi-cart/shared-include scenarios, rename conflict
and include-path rewrite examples, workspace-symbol queries).

## Edge cases and quirks

PICO-8-specific edges are tracked in [quirks.md](quirks.md): identifier
case/validity rules for matching and new names (`ID-*`) and include path forms
for file-rename edits (`INC-*`). Shared-`.lua` context conflicts and refusal
cases are finalized in Phase 5.

## Oracle evidence and fixtures

Workspace fixtures (`testdata/workspace/`) and golden reference/rename/
workspace-symbol/file-rename outputs are added in Phase 5; no oracle counts
apply beyond the standard counting fixtures.

## Open unknowns / probe tasks

- Identifier case/validity rules for matching and new names (`ID-*`); include
  path forms for file-rename edits (`INC-*`).
- Final ranking weights and tie-break details beyond path/position/kind,
  refusal message wording, file-operation edge cases, workflow/cancellation
  details, large-workspace benchmarks.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
