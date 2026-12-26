# PICO-8 API Catalog and LuaCATS Authoring Workflow

**Status:** Stable for Phase 3 (PICO-8 0.2.7 catalog embedded and validated)
**Target PICO-8 version:** 0.2.7
**Related docs:** [PHASE_3.md](PHASE_3.md), [quirks.md](quirks.md),
[types.md](types.md), [PHASE_4.md](PHASE_4.md), [../ROADMAP.md](../ROADMAP.md)

## 1. Sources of truth

- The official PICO-8 0.2.7 manual is the coverage and documentation source
  for the API surface and manual links:
  <https://www.lexaloffle.com/dl/docs/pico-8_manual.html>.
- Real PICO-8 0.2.7 behavior is the oracle for probe-gated semantics
  (optional-argument forms, defaults, return arity/types, callback names,
  string methods, and accepted argument shapes). Results live in
  [`quirks.md`](quirks.md) under `API-*`, backed by probe assets under
  `testdata/probes/`.
- Community implementations may be cross-checks only, never authorities. Doc
  summaries are original concise prose (1–3 sentences), not copied manual text.

## 2. Embedded catalog layout

`internal/catalog/data/` contains hand-curated LuaCATS meta-definition files
and a validated JSON manifest:

- Definition files: `system.lua`, `graphics.lua`, `tables.lua`, `input.lua`,
  `audio.lua`, `map.lua`, `memory.lua`, `math.lua`, `menu.lua`, `strings.lua`,
  `cartdata.lua`, `gpio.lua`, `lua.lua`, `callbacks.lua`, `types.lua`. Each
  starts with `---@meta` and declares documented API globals/callbacks as
  `function name(params) end` stubs with attached LuaCATS doc blocks;
  `types.lua` declares pseudo-enum `@alias` definitions and the non-runtime
  `string` type class.
- `manifest.json` (`schemaVersion: 1`, `pico8Version: "0.2.7"`) has an
  `entries` map keyed by canonical symbol name (case-sensitive; original
  lowercase names canonical; string-method entries use the method name, with
  `Class:method` accepted for `function Class:method` declarations). Each entry
  has required `category` and `manualURL` (absolute manual URL with section
  anchor such as `#SPR`), plus optional `callback`, `variadicReturns`,
  `stringMethod`, `deprecated`, `notes`, and `examples` (array of Phase 1-valid
  Lua source snippets).

Every catalog definition has exactly one manifest entry and every manifest
entry has a matching definition (string-method manifests must carry
`stringMethod: true` and correspond to a `string`-class field or method
declaration). Categories are `system`, `graphics`, `tables`,
`input`, `audio`, `map`, `memory`, `math`, `menu`, `strings`, `cartdata`,
`gpio`, `lua`, `callbacks`, and `types`.

Entry kinds: global `Function`; `Method` (string methods; none in 0.2.7 per
`API-001`); `Callback` (`_init`, `_update`, `_update60`, `_draw`); `Alias`/
`Class`/`Enum` type-only entries (never runtime completion items). Pseudo-enums
are `@alias` literal unions namespaced with `pico8.` (`pico8.color`,
`pico8.button`, `pico8.stat`, `pico8.extcmd`); code meanings live in manifest
`notes` and alias docs. Callbacks are fixed to the four probe/manual-confirmed
names and may be defined/overridden by users without diagnostics.
Probe-confirmed built-in P8SCII glyph constants (`ID-005`/`ID-006`, Phase 12)
are runtime language glyph metadata in `internal/p8scii`, not API catalog
entries or manifest records; `pico8.button` remains the catalog alias used by
the six button glyph constants.

`testdata/catalog-coverage.txt` is the hand-maintained golden checklist derived
from the manual's API sections and sub-lists (stat codes, `extcmd` commands,
button ids, palette colours). Catalog tests fail if the embedded symbols differ
from the checklist or if an alias misses a listed code.

## 3. Pinned LuaCATS subset for Phase 3

The shared parser in `internal/luacats` is pinned to LuaLS / LuaCATS
conventions at lua-language-server commit
`1d3993bad0b0e5831096621b87e236711401713f` (2026-12-13; retrieved 2026-12-20)
with the following deliberate Phase 3 scope and deviations:

- Doc comments are contiguous `---` line-comment blocks; one optional space
  after `---` is stripped. `---` tags use `---@name args`; unknown tags are
  preserved as raw text/comments and ignored without diagnostics.
- Recognized initial tags: `@meta`, `@class Name[: Parent]`,
  `@field [visibility] name[?] Type [description]`, `@alias Name Type`,
  `@enum Name`, `@param name[?] Type [description]` (also `[name]`),
  `@return [...] Type [description]`, `@overload fun(...)`, `@type Type`,
  `@generic`, `@vararg`, `@cast`, `@diagnostic`, `@deprecated [message]`.
  Visibility words on `@field` are tolerated but otherwise ignored.
- Optional parameters use a trailing `?` on the name (`name?`) or optional
  bracket syntax (`[name]`); `@overload` function types accept `b?: T` and
  `b: T?` as optional. Variadic parameters use name `...` / `...: T`. Fixed
  multiple returns use repeated `@return` lines in positional order; variable
  return arity is manifest-backed (`variadicReturns`).
- Type expressions support primitives (`nil`, `boolean`, `number`, `string`,
  `table`, `function`, `thread`, `any`, `unknown`), named classes/aliases
  (dotted names allowed), PICO-8 numeric literals (decimal/hex/binary, optional
  fractional part, optional leading `-`; no exponent literals), string and
  boolean literal types, unions `|`, optionals `?`, arrays `T[]`, table/record
  shapes `{field: T, field?: T, [Key]: T}`, function types
  `fun(a: T, b?: U, ...: V): R1, R2`, and generic applications `Name<T, ...>`.
  Catalog loading validates all non-primitive named type references resolve to
  catalog aliases/classes or primitives.
- Phase 3 uses this parser for catalog loading and display-only doc-comment
  scanning; full annotation attachment/type checking semantics are completed in
  Phase 4 ([`types.md`](types.md)).

## 4. Validation and review workflow

Automated tests in `internal/catalog` verify: embedded files parse; manifest ↔
definitions bijection and required metadata; valid category and manual URL with
anchor; unique lowercase canonical names; every declaration parameter has a
`@param` annotation and no extras; callback set fixed and marked in manifest;
no duplicate overloads with identical parameter shapes; type references resolve;
aliases contain the checklist literals; example snippets parse with zero
syntax errors; and stock Lua globals are absent from runtime entries.

Per-entry review checklist (apply when adding or editing an entry):

1. Summary is original, concise (1–3 sentences), and accurate for 0.2.7.
2. Category and absolute manual URL/anchor match the manual section.
3. Signature (params, optionals, varargs, returns) agrees with the manual and
   probe evidence; add/update `API-*` notes and manifest notes for quirks.
4. Required metadata (`callback`, `variadicReturns`, `stringMethod`,
   `deprecated`, `notes`) is intentional and validated.
5. Examples parse and use canonical lowercase API names.
6. Coverage checklist, golden tests, and docs are updated together when the
   documented surface changes.

Per-PICO-8-release update checklist (implemented when Phase 8 starts supporting
a new release):

1. Update target version constants/docs and `manifest.pico8Version` together.
2. Diff the official manual API sections and regenerate `catalog-coverage.txt`.
3. Run and record `API-*` probes against the new release; update `quirks.md`.
4. Update LuaCATS definitions, manifest metadata, aliases/callbacks, examples,
   docs, and tests in one change.
5. Recheck dialect/counting/cart specs and fixtures that mention the old
   version; keep the catalog single-version (no historical profiles).

## 5. Probe records

Probe fixtures live under `testdata/probes/` with conventional
`main.lua`/`main.p8` entry points and `expected.rawOutput` captures:
`api-semantics/` (string metatable/methods, stock Lua globals, optional
forms/defaults, and return arity/types), `api-callbacks/` and
`api-callbacks-60/` (callback invocation names),
`api-string-method-error/` (colon string-method runtime failure),
`api-print-coercion/` (`print`/`printh` accepting non-string values and
coercing via `tostr`; catalog `str` parameter type `any`),
`meta-metamethods/` (supported Lua 5.2/PICO-8 metamethods),
`meta-bitwise-unsupported/`, `meta-bor-unsupported/`,
`meta-bxor-unsupported/`, and `meta-bnot-unsupported/` (unsupported z8lua
bitwise metamethod names and no unary bnot metamethod). Probe changes update
`quirks.md`, manifest notes, catalog tests, and any affected catalog
definition in the same change.
