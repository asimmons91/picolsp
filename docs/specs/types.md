# LuaCATS and Type System Specification

**Status:** Provisional (Phase 3 LuaCATS subset implemented; full type-system rules in Phase 4)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_4.md](PHASE_4.md),
[PHASE_3.md](PHASE_3.md), [quirks.md](quirks.md)

## Scope

LuaCATS annotation subset, type model, inference/checking, diagnostics, user
meta files, and type-aware tooling. Detailed normative rules are completed in
Phase 4; this outline captures recorded decisions.

## Decisions recorded

- **Pinned reference:** LuaCATS follows LuaLS conventions, pinned for the
  Phase 3/4 foundation to lua-language-server commit
  `1d3993bad0b0e5831096621b87e236711401713f` (2026-12-13; retrieved
  2026-12-20) with deliberate deviations documented in
  [catalog-workflow.md](catalog-workflow.md) §3 and below. Unknown tags remain
  comments and are ignored silently.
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

## Phase 3 LuaCATS foundation (implemented)

`internal/luacats` implements the shared parser foundation used by the Phase 3
API catalog and display-only doc-comment scanner:

- **Doc blocks:** contiguous `---` line-comment blocks; one optional space after
  `---` is stripped; `---@tag args` lines become tags and other lines are
  prose. Unknown tags are preserved raw and never diagnosed.
- **Recognized tags:** `@meta`, `@class Name[: Parent]`,
  `@field [visibility] name[?] Type [description]`, `@alias Name Type`,
  `@enum Name`, `@param name[?] Type [description]` (also `[name]`),
  `@return Type [description]` (optionally prefixed with `...`),
  `@overload fun(...)`, `@type Type`, `@generic`, `@vararg`, `@cast`,
  `@diagnostic`, `@deprecated [message]`. Visibility words on `@field` are
  tolerated and ignored in Phase 3.
- **Signatures:** optional parameters use `name?` (or `[name]`); varargs use
  `...`; fixed multiple returns are repeated `@return` lines in positional
  order; overloads are `@overload fun(...)` function types; variable return
  arity is catalog-manifest metadata (`variadicReturns`). Primary signature
  comes from the declaration parameter list plus `@param`/`@return` tags.
- **Type expressions:** primitives (`nil`, `boolean`, `number`, `string`,
  `table`, `function`, `thread`, `any`, `unknown`), named aliases/classes
  (dotted names), PICO-8 numeric literal forms (decimal/hex/binary with
  optional fractional part and leading `-`; no exponent literals), string and
  boolean literals, unions `|`, optionals `?`, arrays `T[]`, table/record
  shapes `{field: T, field?: T, [Key]: T}`, function types
  `fun(a: T, b?: U, ...: V): R1, R2`, and generic applications `Name<T, ...>`.
- **Phase 3 display only:** attached doc comments and recognized tags are shown
  in hover/completion/docs and `@class`/`@alias`/`@enum`/`@field` declarations
  plus type-name references are indexed for document symbols and go-to-
  definition. No type checking, inference, or annotation diagnostics occur in
  Phase 3; catalog loading validates type references resolve to primitives or
  catalog aliases/classes.

## Normative rules

Outline only for the full type system: the decisions above summarize the
recorded type-system model; the full grammar, tag semantics,
inference/assignability rules, and diagnostic templates are finalized in
Phase 4 ([PHASE_4.md](PHASE_4.md)). The Phase 3 subset and catalog authoring
conventions are normative in
[catalog-workflow.md](catalog-workflow.md) §3.

## Examples

To be added in Phase 4 (annotated LuaCATS snippets for classes, generics,
overloads, `@cast`, `@diagnostic`, and meta files).

## Edge cases and quirks

PICO-8-specific edges are tracked in [quirks.md](quirks.md): numeric literal
forms (`NUM-*`), metatable support (`META-*`), and catalog typing (`API-*`;
`API-001` established that 0.2.7 has no string methods); malformed annotations
and shared-`.lua` context aggregation are finalized in Phase 4.

## Oracle evidence and fixtures

The Phase 3 LuaCATS foundation and catalog are backed by the embedded catalog
tests, `testdata/symbols/` golden fixtures, and `testdata/probes/` API probe
fixtures (`API-001`..`API-005` in [quirks.md](quirks.md)); numeric literal
forms are covered by `NUM-001`..`NUM-004` and counting/parser fixtures. Phase 4
adds type fixtures under `testdata/types/` and `testdata/meta/`, metatable
probes (`META-*`), and the full false-positive regression corpus.

## Open unknowns / probe tasks

- Final Phase 4 grammar/semantics for the expanded LuaCATS tags and type
  system; the Phase 3 reference pin is recorded above and in
  [catalog-workflow.md](catalog-workflow.md).
- Metatable support/metamethods (`META-*`), coroutine typing and any future
  string-method catalog details for Phase 4, and the full false-positive
  regression corpus.
- Final code-name/message wording, overload/generic/variance edge rules, and
  performance caching approach.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-20: Phase 3 LuaCATS foundation pinned (LuaLS commit
  `1d3993ba`, tag/subset/type-expression grammar), catalog loading and
  display-only annotation indexing implemented.
