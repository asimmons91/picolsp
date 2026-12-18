# LuaCATS and Type System Specification

**Status:** Draft (Phase 0 outline; normative completion in Phase 4)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_4.md](PHASE_4.md),
[PHASE_3.md](PHASE_3.md), [quirks.md](quirks.md)

## Scope

LuaCATS annotation subset, type model, inference/checking, diagnostics, user
meta files, and type-aware tooling. Detailed normative rules are completed in
Phase 4; this outline captures recorded decisions.

## Decisions recorded

- **Pinned reference:** LuaCATS follows LuaLS conventions; Phase 4 records a
  pinned LuaLS docs snapshot (tag/commit + retrieval date) and deliberate
  deviations. Unknown tags remain comments and are ignored silently.
- **Initial tag subset:** `@class` (optional parent), `@field`, `@type`,
  `@alias`, `@enum`, `@param` (optional/vararg), `@return` (repeated,
  positional), `@overload`, `@generic` (simple constraints), `@vararg`,
  `@deprecated`, `@meta`, `@cast`, `@diagnostic`. Deferred: `@module`,
  `@package`, `@source`, `@operator`, visibility tags, `@see`, `@nodiscard`,
  inline `--[[@as T]]` casts.
- **Types:** `nil`, `boolean`, single 16:16 fixed-point `number` (no int/float
  split or range/precision checks), `string`, `table`, `function`, `thread`;
  literal types (PICO-8 numeric forms value-normalized), unions, optionals,
  aliases/enums, structural classes/fields, table shapes, function types with
  optional/vararg params and multiple returns, overloads, generics,
  `any`/`unknown`, internal `error`. No standard-Lua library types.
- **Inference:** assembled-cart unit per cart context + workspace meta files +
  embedded catalog; two-pass top-level collection; bottom-up expression typing
  with top-down expected types; unannotated params are `any`; return
  inference with unannotated-recursion fallback to `any`; literal widening;
  cheap local truthiness/`nil` narrowing only; permissive metatable
  (`setmetatable`, `__index`, operator metamethods) and dynamic escapes to
  `any`.
- **Diagnostics (on by default, configurable/suppressible):** codes
  `param-type-mismatch`, `missing-parameter`, `redundant-parameter`,
  `return-type-mismatch`, `assign-type-mismatch`, `operator-type-mismatch`,
  `not-callable`, `not-indexable`, `unknown-field`, `undefined-global`,
  `cast-type-mismatch`, `deprecated` (off default), `type-declaration-conflict`,
  `malformed-annotation`; definite mismatches are Errors, lower-confidence
  categories Warnings, unknown/`any` silent; error types suppress cascades.
- **Meta files:** explicit `metaFiles` config, workspace-folder scoped,
  outside cart budgets, stub bodies unchecked; precedence built-ins < meta
  files < inline cart declarations; additive class/alias merging with
  conflict warnings.
- **Shared `.lua` diagnostics:** aggregated/deduplicated on the `.lua` document
  across parent cart contexts; context-dependent entries carry
  `relatedInformation` naming carts.
- **Annotation rules:** contiguous `---` block attachment, standalone
  `@diagnostic` directives (`disable`, `enable`, `disable-next-line`,
  `disable-line`, `all`, codes), malformed recognized annotations default
  Warning (`malformed-annotation`) and are skipped without cascade.

## Normative rules

Outline only: the decisions above summarize the recorded type-system model;
the full grammar, tag semantics, inference/assignability rules, and diagnostic
templates are finalized in Phase 4 ([PHASE_4.md](PHASE_4.md)).

## Examples

To be added in Phase 4 (annotated LuaCATS snippets for classes, generics,
overloads, `@cast`, `@diagnostic`, and meta files).

## Edge cases and quirks

PICO-8-specific edges are tracked in [quirks.md](quirks.md): numeric literal
forms (`NUM-*`), metatable support (`META-*`), and catalog/string-method
typing (`API-*`); malformed annotations and shared-`.lua` context aggregation
are finalized in Phase 4.

## Oracle evidence and fixtures

Type fixtures (`testdata/types/`, `testdata/meta/`) and oracle probe evidence
for `NUM-*`/`META-*`/`API-*` rows are added in Phase 4; Phase 0 has no type
fixtures yet.

## Open unknowns / probe tasks

- Pinned LuaLS/LuaCATS reference snapshot and final grammar details.
- Numeric literal forms (`NUM-*`), metatable support/metamethods (`META-*`),
  string-method typing/catalog typing (`API-*`).
- Final code-name/message wording, overload/generic/variance edge rules,
  performance caching, false-positive regression corpus.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
