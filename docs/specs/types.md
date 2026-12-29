# LuaCATS and Type System Specification

**Status:** Stable (Phase 4 implemented)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_4.md](PHASE_4.md),
[PHASE_3.md](PHASE_3.md), [catalog-workflow.md](catalog-workflow.md),
[quirks.md](quirks.md)

## 1. Scope

This spec defines PicoLSP's LuaCATS annotation subset, type model, inference
and checking rules, diagnostic catalog, user meta files, shared-`.lua`
aggregation, and type-aware hover/completion/signature/definition behavior.

## 2. Pinned reference and deviations

- **Pinned LuaLS snapshot:** lua-language-server commit
  `1d3993bad0b0e5831096621b87e236711401713f` (2026-12-13; retrieved
  2026-12-20), pinned in Phase 3 and reused unchanged in Phase 4.
- **Deliberate deviations/limits:**
  - PICO-8's single `number` type has no integer/float split and no
    fixed-point range or precision checks; numeric literal types use the
    Phase 1 PICO-8 literal parser and are normalized by value
    (`1`/`1.0`/`0x1` are the same literal type; no exponent literals).
  - No standard-Lua library types exist; ambient globals/types come only from
    the embedded catalog, probe-confirmed built-in P8SCII glyph constants
    (`internal/p8scii`), configured meta files, and cart declarations.
  - Deferred tags remain preserved comments and are silently ignored:
    `@module`, `@package`, `@source`, `@operator`, visibility tags, `@see`,
    `@nodiscard`, inline `--[[@as T]]`.
  - `@param` annotations are matched by parameter name (including `...`);
    unknown/duplicate parameter names are `malformed-annotation`.
  - `@enum` follows LuaLS's enum-table model; catalog pseudo-enums remain
    literal-union aliases (`pico8.*`).
- **Catalog coercion note:** PICO-8's `print` and `printh` accept any value
  and coerce via `tostr` (probe `api-print-coercion`); their catalog `str`
  parameter is `any` to avoid false-positive diagnostics on valid cart
  patterns such as `print(score)`.
- **P8SCII glyph constants:** the 26 Shift+A..Z glyphs from `internal/p8scii`
  are built-in catalog-layer globals typed as exact numeric literals (six
  button glyphs `⬅️`=0, `➡️`=1, `⬆️`=2, `⬇️`=3, `🅾️`=4, `❎`=5 plus the
  probe-confirmed other Shift glyph values; `ID-005`/`ID-006`). They resolve
  without `undefined-global`, are assignable to `number`/`pico8.button` as
  appropriate, allow user shadowing/assignment, and are not API catalog
  entries. Hover shows a built-in constant block and P8SCII code/value/button
  documentation; definitions return no target. Other named glyphs are
  insertion aliases only and remain ordinary identifiers in code.

## 3. Annotation syntax and attachment

### 3.1 Type-expression grammar (normative)

```text
Type        := Union
Union       := Postfix ('|' Postfix)*
Postfix     := Primary ('?')* ('[]')*
Primary     := 'nil' | 'boolean' | 'number' | 'string' | 'table' | 'function'
             | 'thread' | 'any' | 'unknown'
             | LiteralType | '(' Type ')' | Name ('.' Name)* ('<' TypeList '>')?
             | 'fun' '(' ParamList? ')' (':' ReturnList)?
             | TableShape
LiteralType := PICO-8-number | string-literal | 'true' | 'false'
Name        := identifier (ASCII or bytes >= 0x80 per dialect identifier rules)
TypeList    := Type (',' Type)*
ParamList   := Param (',' Param)*
Param       := Name '?'? ':' Type | '...' (':' Type)?
ReturnList  := Type (',' Type)*
TableShape  := '{' (Field ((',' | ';') Field)* (',' | ';')?)? '}'
Field       := Name '?'? ':' Type | '[' Type ']' ':' Type
```

- Whitespace/newlines inside `---@` payloads are insignificant.
- Malformed recognized annotations produce one `malformed-annotation` (default
  Warning, never Error) on the offending tag line; the malformed tag/type is
  skipped or best-effort as `any`/`unknown` without breaking other tags.
- Unresolved named types become `unknown` plus `malformed-annotation`.
- Unknown tags stay silent for forward compatibility.
- `any` is the permissive escape hatch; `unknown` is an opaque unknown value;
  both display as written and suppress definite-mismatch diagnostics. `error`
  is internal only and suppresses cascades.

### 3.2 Supported tags

| Tag | Attachment / syntax | Semantics |
|---|---|---|
| `@class Name[<T[: Constraint], ...>][: Parent]` | comment block; declaration/extension anywhere | Declares/extends a closed structural class; repeated declarations merge additively (generic parameter lists merge by name); parent fields inherited. |
| `@field name? Type` / `@field [Key][:] Value` | class/enum doc block (visibility words tolerated/ignored) | Required/optional named field or indexer attached to the class/enum in the same block regardless of tag order (fields may precede the class/enum tag). Identity conflicts on same field emit `type-declaration-conflict`; later declarations win on conflict. |
| `@type Type` | before variable/global declaration, assignment, or table field | Explicit type overriding inference; same type applied to each declared name (positional variants unsupported). |
| `@alias Name Type` | comment block | Named alias expanded for assignability, displayed by name; conflicting redefinitions emit `type-declaration-conflict`. |
| `@enum Name [Type]` | before table constructor/assignment with constant keys | Enum type = explicit value type when `[Type]` is given, otherwise literal union of constant values; enum table/keys usable; members typed as literals; conflicting redefinitions emit `type-declaration-conflict`. |
| `@param name? Type` / `@param [name] Type` | function comment block | Parameter type; name `...` annotates vararg; `name?`/`[name]` marks optional. |
| `@vararg Type` | function comment block | Vararg element type for `...`. |
| `@return Type` / `@return ... Type` | function comment block, repeated | Positional return types; fewer annotations than returned positions infers the rest; explicit annotations override inference. Leading `...` marks a variadic return slot. |
| `@overload fun(params): returns` | function comment block | Additional call signature tried alongside primary in declaration order. |
| `@generic T[: Constraint][, U[: Constraint] ...]` | function/class/alias block | Type parameters with optional upper-bound constraints (including multi-return function-type constraints); inferred at call/instantiation. |
| `@cast name Type` | standalone directive line before a statement or at block end | From that point to end of the variable's scope (including trailing block-end directives), treats `name` as `Type` for checking/display. Incompatible concrete types emit `cast-type-mismatch`; unknown names emit `malformed-annotation`. |
| `@deprecated [message]` | any declaration block | Marks symbol deprecated for hover/completion; `deprecated` use-site diagnostic exists but defaults Off. |
| `@meta` | meta file marker | Marks meta stub documentation; ignored in normal cart/inline files. |
| `@diagnostic ...` | standalone directive line | `disable`, `enable`, `disable-next-line`, `disable-line` with comma-separated codes or `all`; see §3.3. |

### 3.3 `---@diagnostic` directives

- `disable: code1, code2 | all` / `enable: ...` apply from the directive's
  source position until the matching enable (or EOF) within the same origin
  document. Later enable re-enables; unmatched enable is harmless.
- `disable-next-line: ...` suppresses matching diagnostics whose start offset
  lies on the immediately following source line; `disable-line` suppresses
  diagnostics on the directive's own line.
- Codes match stable Phase 4 codes (including `malformed-annotation`,
  `type-declaration-conflict`, and all type codes); unknown codes are ignored;
  `all` matches every type/annotation code.
- Directives only affect Phase 4 type/annotation diagnostics, never
  syntax/budget/cart diagnostics (those follow config toggles). Directives are
  comments and count toward characters, never tokens.

### 3.4 Attachment and recovery

- A contiguous block of `---` doc lines immediately preceding a
  declaration/statement line attaches to it (no blank line and no non-doc
  `--` comment between). Plain `---` lines are prose; `---@tag` lines are
  tags; tags are order-independent except positional `@return`s.
- Targets: local/global declarations and assignments, function declarations
  (`function f`, `local function f`, `f = function`), method declarations,
  class/alias/enum declarations, and table-constructor field entries.
- Standalone `---@diagnostic` and `@cast` lines apply by position even when
  adjacent to a declaration block.
- Malformed recognized annotations are skipped/best-effort without cascading;
  unknown tags are ignored.

## 4. Type model, inference, and checking

### 4.1 Type model and canonical display

- Types: `nil`, `boolean`, `number`, `string`, `table`, `function`, `thread`;
  literal types (normalized number, decoded string, boolean); unions;
  optionals (`T?` = `T | nil`); arrays (`T[]`); structural table shapes (open
  inferred records, closed shapes, optional fields, indexers); closed
  structural classes (name, parent, fields/indexers/methods, generics);
  aliases/enums; function types (named/optional/vararg params, multiple
  returns, overloads, generics); type parameters; `any`, `unknown`, `error`.
- Canonical display: unions flattened/deduplicated/sorted by kind/name;
  optionals rendered `T?`; arrays `T[]`; functions
  `fun(a: T, b?: U, ...): R1, R2`; classes/aliases/enums by name (with
  `<TypeArgs>` when applied); table shapes `{a: T, b?: U, [K]: V}`.

### 4.2 Scopes, declarations, and two-pass analysis

- Unit context = assembled cart (or standalone `.lua`) + workspace-folder
  meta definitions + embedded catalog. Shared `.lua` files are checked in each
  parent cart context (§6).
- Pass 1 collects ambient/class/alias/enum declarations, global/function
  declarations, annotations, and function signatures; globals and forward
  calls resolve regardless of textual order; locals resolve lexically
  (`local function f` sees itself; a local is visible after its declaration
  statement, not inside its own initializer).
- Annotated functions are checked against annotations; unannotated return
  positions are inferred from returned expressions, unioned per position,
  with missing positions becoming `nil` and literals widened to base types.
  Partial `@return` annotations override annotated positions and allow extra
  positions to be inferred. A bounded isolated prepass iterates unannotated
  global return inference to support forward chains (transitive callees);
  recursive unannotated calls degrade to `any` while unresolved; annotated
  recursion is checked directly.
- Unannotated parameters are `any`; no call-site parameter inference.
- Table literals infer open records with known fields; field literals widen
  unless the expected type is a literal union/enum; static field assignments
  open the shape; dynamic key writes (`t[k]`, `rawset`) mark the table dynamic
  with unknown indexer `any`. `@class`-annotated values are closed to declared
  fields and ancestors' fields (methods are not required fields during
  construction).
- Uninitialized locals (`local x`) infer on first assignment; incompatible
  assignments report `assign-type-mismatch` and keep the declared/established
  type (function symbols may be replaced by later definitions for source-order
  tooling).

### 4.3 Literal widening and assignability

- Expression literals have literal types; mutable variable/field/return
  inference widens to the base type unless the expected type is a literal
  union/enum; explicit literal annotations keep the literal.
- Assignability rules:
  - if source or target contains `any`/`unknown`/`error` → compatible/silent;
  - `nil` assignable iff target contains `nil` (optional/union) or any-like;
  - literal `L <: base(L)`; literal-to-literal only equal values;
  - union source must be assignable member-wise; union target matches any
    member; optionals are unions with `nil`;
  - alias/enum/type-parameter expand to their underlying/constraint (cycles
    are permissive);
  - table/class structural width subtyping: every required target field must
    exist in source with assignable type (optional target field may be
    absent; source optional field is nilable; method fields not required);
    extra source fields allowed; indexers/arrays compare key/value
    assignability; open table field tables can satisfy compatible indexers;
  - functions: parameter contravariance, return covariance, compatible arity
    (optional/vararg rules); overloaded source must cover target signatures;
  - classes are structural (parents included).
- **Definite mismatch:** a diagnostic is emitted only when expected and actual
  contain no `any`/`unknown`/`error`/dynamic escape and actual is not
  assignable; on reported errors the expression binds to internal `error` to
  suppress cascades.

### 4.4 Expressions, operators, calls, and overloads

- Arithmetic (`+ - * / \ % ^`) and unary `-` require `number` → `number`;
  concat `..` accepts `string|number` → `string`; comparisons return
  `boolean` (equality accepts anything; ordering requires matching
  number/string); logical `and`/`or` use falsy/truthy parts and return `any`
  on any/unknown; `not` accepts anything → `boolean`; `#` accepts
  `string|table|class` (plus `__len`) → `number`; bitwise/shift/rotate
  operators require `number` → `number`; unary `~` requires `number`; memory
  reads `@ % $` require `number` → `number`.
- Indexing: table/class/array/indexer/any/unknown; string byte indexing
  returns `string` (strings are indexable in PICO-8); indexing concrete
  primitives (`number`/`boolean`/`nil`/`function`/`thread`) emits
  `not-indexable`. Missing named fields on closed classes/table shapes emit
  `unknown-field` (Warning); open tables/dynamic/indexer/`__index` fallbacks
  stay silent and yield the fallback type/`any`.
- Calls: concrete non-callable callees emit `not-callable`; `any`/`unknown`
  callees leave args unchecked and return `any`; tables/classes with a known
  `__call` metamethod are callable with the receiver prepended as the first
  argument.
- **Overload resolution:** signatures = primary followed by `@overload`s in
  declaration order. For generic signatures, type arguments are inferred by
  structural unification from supplied argument types (first binding wins;
  literals widen; unresolved parameters fall back to constraint or `any`) and
  constraints are checked after substitution (violation →
  `param-type-mismatch` on the argument). A signature is **applicable** when
  argument count fits required/optional/vararg parameters (a final call/
  vararg expanding multiple returns is an unknown-arity tail) and every
  supplied argument is assignable to its parameter type. First applicable
  signature wins. If none applies, the best candidate is chosen by fewest
  mismatched positions, then fewest arity errors, then declaration order;
  emit `param-type-mismatch` for mismatches, `missing-parameter` for missing
  required params whose type excludes `nil` (unless vararg/unknown arity), and
  `redundant-parameter` for extra args when no signature/vararg accepts them.
  Failed calls use the best candidate's return type to limit cascades.
- Calls expand a final call/method-call argument to its full return tuple;
  parenthesized calls truncate to one value; `...` uses the enclosing
  function's vararg type.
- **Methods/`self`:** `function T:m(...)` in a known class/table context gets
  an implicit `self: T` first parameter; colon calls check the receiver
  against `self` (mismatch reported as `param-type-mismatch` identifying
  `self`); dot calls do not bind self. Functions assigned to table/class
  fields (`t = { m = function(self) ... end }`, `t.m = function(self) ... end`,
  and `function t.m(self) ... end`) infer an unannotated first `self`
  parameter from the containing table/class type (or a declared field
  function's `fun(self: T, ...)` type); explicit `@param self` annotations
  take precedence, and `__*` metamethod fields are excluded from owner
  inference. Methods declared via `@field m fun(self: T, ...)` are supported;
  implicit self is hidden from colon signature-help parameters.
- **Multiple assignment/returns:** positional; missing positions become `nil`;
  extra values at assignment/return positions are allowed/ignored. Annotated
  returns check each position and missing positions as `nil`.
- **Generics:** `@generic T[: Constraint]` on functions/classes/aliases;
  generic class field types substitute explicit `<TypeArgs>`; unresolved type
  parameters fall back to constraints/`any`; no higher-kinded computation.
- **Flow narrowing (cheap local cases only):** truthiness (`if x` removes
  `nil`/`false`; `if not x` keeps falsy), `== nil`/`~= nil`, equality to a
  literal, and `type(x) == "..."` narrow local/parameter types inside the
  branch; types restore/merge after branches; loops are single conservative
  passes; no closure/field/alias flow analysis.
- **Metatables/dynamic escapes:** direct `setmetatable(t, mt)` attaches `mt`
  when both types are statically known (propagated through simple
  locals/assignments); `getmetatable(t)` returns the known attached type or
  `nil` for tables/classes without one. `__index` table/class contributes
  fields/indexers to missing-field lookup; `__index` function uses its return
  type; unknown/dynamic `__index` yields `any` and never emits
  `unknown-field`. Known metamethods: `__add`, `__sub`, `__mul`, `__div`,
  `__mod`, `__pow`, `__unm`, `__concat`, `__len`, `__eq`, `__lt`, `__le`,
  `__call`, `__newindex`, `__and`, `__or`, `__xor`, `__shl`, `__shr`,
  `__lshr`, `__rotl`, `__rotr` (verified by `META-001`); unary `~` has no
  metamethod and the z8lua-style absent names `__band`/`__bor`/`__bxor`/
  `__bnot` are not consulted (`META-002`). Operators on a known
  metatable lacking the required metamethod emit `operator-type-mismatch`;
  unknown metatable is permissive.
  Dynamic key writes, `rawset`, and unknown metatable/`__index`/operator
  escapes mark the affected table dynamic and yield `any` silently. Passing a
  table to an unknown/untyped function does not open its type. `@operator`
  remains deferred.

### 4.5 Diagnostic catalog and configuration

Codes are stable lowercase kebab-case; default severities:

| Code | Default | Trigger |
|---|---|---|
| `param-type-mismatch` | Error | Supplied arg (or colon `self`, or generic constraint) not assignable to parameter/constraint |
| `missing-parameter` | Error | Fewer args than required params whose type excludes `nil`, no vararg/unknown arity |
| `redundant-parameter` | Warning | Extra supplied args not accepted by any signature/vararg |
| `return-type-mismatch` | Error | Return expression/missing position not assignable to annotated return type |
| `assign-type-mismatch` | Error | Assignment/initializer/field/index/expected construction incompatible, including missing required class fields |
| `operator-type-mismatch` | Error | Invalid operator operands without a compatible known metamethod |
| `not-callable` | Error | Calling a concrete non-callable value |
| `not-indexable` | Error | Indexing a concrete non-indexable value |
| `unknown-field` | Warning | Named field missing on closed class/table shape with no `__index`/indexer escape |
| `undefined-global` | Warning | Unknown global not defined in cart/meta/catalog or probe-confirmed built-in P8SCII glyph constants |
| `cast-type-mismatch` | Warning | `@cast` incompatible with current concrete type |
| `deprecated` | Off | Reference to `@deprecated` symbol when enabled via config |
| `type-declaration-conflict` | Warning | Conflicting class/field/alias/enum/meta/inline declarations |
| `malformed-annotation` | Warning | Malformed recognized annotation/tag/type expression |

- Message templates carry expected/actual canonical type text and symbol
  names, e.g. `Argument 1 to 'spr': expected number, got string`;
  `Cannot assign string to variable 'x' of type number`;
  `Field 'foo' does not exist on class 'Player'`;
  `Return value expected number, got string`.
- `relatedInformation` links type diagnostics to the declaration/annotation
  establishing the expectation; identical diagnostics dedupe; error types and
  `any`/`unknown` suppress cascades; units with Phase 1 syntax errors skip
  type diagnostics (so nothing inside error-node regions is reported;
  suppressed nested-include directive spans are not syntax errors).
- Every code is configurable through `diagnostics.severities` (unknown
  codes/values warn and are ignored as in Phase 2) and suppressible with
  `---@diagnostic` per §3.3.

## 5. Meta files and scoping

- Activated via `metaFiles` string globs relative to each workspace folder
  (Phase 2 POSIX glob semantics; explicit opt-in, no auto-discovery; invalid
  globs warn and are ignored). Meta files never count toward cart token/
  character budgets and are never merged into assembled cart code.
- Each workspace folder loads its own meta set and injects it into all carts
  and configured standalone `.lua` units in that folder; included `.lua`
  inherits the cart's meta context. Open-buffer overlays apply to meta files;
  snapshot rebuilds recompute meta environments and diagnostics.
- Configured meta files are treated as meta stubs even without an explicit
  `@meta` marker. Stub bodies are not checked; meta files are parsed for
  classes/aliases/enums/fields, function signatures, and annotated global
  declarations. Malformed annotations/conflicts produce diagnostics on the
  meta file URI (published even when the meta file is unopened); meta files do
  not emit runtime diagnostics for carts. Syntax errors in meta files are
  reported on the meta file document, while annotation analysis proceeds
  best-effort.
- Precedence: embedded catalog (lowest) < workspace meta files (in folder
  path order) < inline cart declarations/annotations (highest). Classes/
  aliases/enums merge additively; identical/redundant declarations merge
  silently keeping the earliest declaration location; conflicting fields,
  parent mismatch, alias/enum redefinitions, or incompatible duplicates emit
  `type-declaration-conflict` (Warning) at the later/conflicting declaration
  with related information to the previous declaration; later/higher-layer
  declarations win on conflict. Inline cart declarations override/extend meta
  and built-ins predictably; global/built-in name override is allowed.
- Meta definitions participate in completion (items with meta definition
  locations), hover, definition (locations in meta files), signature help,
  and type checking.
- **Surfacing unopened meta diagnostics:** each configured meta file is an LSP
  publication target even when not open; malformed-annotation and
  type-declaration-conflict (plus meta syntax-error) diagnostics are published
  on that meta URI (with config severity overrides/directives applied) and
  cleared from previously published meta targets when resolved/removed.
  Diagnostics are never copied onto cart documents.

## 6. Shared `.lua` diagnostics and cart contexts

- A `.lua` file included by multiple carts is checked separately in each
  parent cart context (parent inline annotations/code + folder meta/catalog).
- Diagnostics published on the `.lua` document are the aggregated union across
  parent contexts:
  - deduplicate identical `(code, severity, span, message)` entries;
  - context-dependent diagnostics (present in only some parents, differing
    severity/message across contexts) carry `relatedInformation` entries
    naming/linking the applicable parent cart URI(s) at the cart anchor;
    severity is the highest severity among contexts; include-directive errors
    inside `.lua` are always attributed to parent carts; context-independent
    syntax diagnostics appear once without attribution;
  - cart `.p8` documents show only their own code diagnostics plus budget/
    structural diagnostics; included `.lua` diagnostics are not copied onto
    cart documents. Include-directive diagnostics remain on the directive line
    in the file containing the directive.
- A configured standalone `.lua` included by any discovered cart is analyzed
  only in those cart contexts; otherwise it is its own standalone context.
  `---@diagnostic` applies within the origin file; budget diagnostics remain
  cart-document-only.
- Recompute when any parent cart, meta file, config, or buffer changes; type
  results are per-snapshot and unit content hashes are recorded for cache
  keying.

## 7. Type-aware tooling

- **Hover:** retains Phase 3 declaration snippet/kind/definition/docs and adds
  resolved canonical types in a fenced block: variables/locals/params/
  globals/fields show `(<kind>) name: <Type>`; functions/methods show typed
  signatures with optional/vararg params and multiple returns. Classes/
  aliases/enums show declaration kind plus class fields (types/optionality),
  alias target, or enum members; meta/cart docs and deprecation are noted.
  Inline annotation type names (including meta types) resolve to type/class/
  alias docs and definitions. Budget hover precedence on cart anchor lines is
  unchanged.
- **Completion:** typed member completion uses inferred/annotated receiver
  types for classes (inherited fields/methods), closed/inferred tables,
  unions (fields present in any arm; missing arms nilable), `__index`
  fallbacks, and strings (no string methods in PICO-8 0.2.7, so empty known
  receiver); dynamic/`any`/unknown receivers yield no member suggestions;
  member items carry kind, typed signature/type detail, docs, deprecation,
  definition location, and Phase 3 ranking (`2:` receiver members). Open
  inferred table receivers keep Phase 3's source-order-aware member
  snapshots. Value-position candidates remain Phase 3 plus meta-defined
  globals (meta overrides same-named builtins); details include resolved
  types/typed signatures; type-only names are never offered as values.
  Annotation completion inside `---` doc comments (tags, subject names, type
  values, and `@diagnostic` values) is specified in
  [annotation-completion.md](annotation-completion.md) (draft).
- **Signature help:** API catalog + user/meta
  functions and methods with parameter names/types from annotations or
  inference (unannotated `any`); active signature uses checker overload
  resolution when available, otherwise arity matching as Phase 3; allows
  typed overload selection; `activeParameter` tracking unchanged; return
  types/optional/vararg/deprecation shown in documentation; colon methods
  hide implicit self from displayed parameters; unknown/declaration-only
  targets return null.
- **Definition:** type names/aliases/classes/enum/fields/methods resolve to
  declarations in cart/meta files (including inline annotation type refs and
  meta class field accesses); built-in catalog types return null (manual link
  in hover); dynamic/unknown targets return null.
- Inlay hints/formatting/semantic tokens remain Phase 6; `picolsp check`
  gains Phase 4 diagnostics/severities and walks upward from the checked
  file's directory to the nearest `.git` boundary (or filesystem root),
  resolving the outermost `.picolsp.json` in that range as the workspace root
  (nested configs below it are ignored); configured meta files checked
  directly are validated as meta stubs, with meta diagnostics but without stub
  body checks, while preserving its output schema.

## 8. Examples

```lua
---@class Player
---@field x number
---@field y number
---@field name? string

---@param p Player
---@param speed number
---@return Player
local function move(p, speed)
  p.x += speed
  return p
end

---@type Player
local p = { x = 0, y = 0 }
local moved = move(p, 2)
print(moved.x, moved.y)

---@enum State
local State = { idle = 1, run = 2 }
---@type State
local s = State.run -- literal 2 accepted

---@generic T: number
---@param v T
---@return T
local function identity(v) return v end
local n = identity(5) -- number
```

```lua
---@diagnostic disable-next-line: assign-type-mismatch
value = "suppressed"
---@cast value string
local joined = value .. "!"
```

## 9. Edge cases and quirks

- PICO-8 arrays/strings: `s[1]` byte indexing returns a one-character string;
  strings have no metatable/methods (`API-001`), so `s.foo` yields nil/unknown
  without `unknown-field`.
- Metamethod names follow `META-001`/`META-002` (bitwise `__and/__or/__xor`,
  shifts/rotations `__shl/__shr/__lshr/__rotl/__rotr`; no
  `__band`/`__bor`/`__bxor`/`__bnot` or unary bnot metamethod).
- Literal numeric types normalize value across decimal/hex/binary/fractional
  forms; unrepresentable/out-of-range values are not diagnosed.
- `@class` table definitions may be empty without requiring declared fields
  at initialization; method fields are not required for instance-width
  subtyping; `@type Class` constructors report missing required fields.
- `@diagnostic` scoping is per origin document; directives never suppress
  syntax/budget diagnostics.
- Malformed annotations in meta files are surfaced on the meta URI even when
  unopened, subject to directive/config suppression.

## 10. Oracle evidence and fixtures

- **Probes (`quirks.md`):** `NUM-001`..`NUM-004` (numeric literal forms),
  `API-001`..`API-005` (no string methods, optional forms, returns, globals),
  `META-001`..`META-002` backed by `testdata/probes/{meta-metamethods,
  meta-bitwise-unsupported,meta-bor-unsupported,meta-bxor-unsupported,
  meta-bnot-unsupported}/`.
- **Phase 4 fixtures:** `testdata/types/{classes-generics,metatables,
  annotations-directives,varargs-returns}/` with `diagnostics.golden.json`;
  workspace-folder meta fixtures `testdata/meta/{user-stubs,conflict}/` with
  `.picolsp.json` activating `metaFiles`.
- **Suite coverage:** `internal/luacats` annotation/type parser tests;
  `internal/types` type/assignability/operator/generic/meta/directive/unit
  tests and max-cart/meta-heavy benchmarks; `internal/analysis` fixture,
  false-positive corpus, meta tooling, catalog-example type-check tests;
  `internal/workspace` meta loading/precedence/conflict-publish, shared-`.lua`
  aggregation, overlay invalidation tests; `internal/lsp` integration tests
  for meta diagnostics, type-aware completion/hover/signature/definition,
  config severity overrides, deprecated diagnostics, and directive
  suppression; `cmd/picolsp` CLI type-diagnostic/meta-config tests.

## 11. Open unknowns / deferred work

- Deferred tags/features per §2 (`@operator`, module/package/visibility tags,
  inline `--[[@as T]]`, higher-order/type-level computation, interprocedural
  inference beyond return types, call-site parameter inference, fixed-point
  range/precision checks, flow analysis beyond cheap local narrowing).
- Full workspace-index persistence and background invalidation (Phase 5);
  formatting/semantic tokens/inlay hints/code actions and quick fixes for
  `---@diagnostic`/tags (Phase 6); editor plugins/custom budget protocol
  (Phase 7); release/update automation (Phase 8).

## 12. Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
- 2026-12-20: Phase 3 LuaCATS foundation pinned (LuaLS commit
  `1d3993ba`, tag/subset/type-expression grammar), catalog loading and
  display-only annotation indexing implemented.
- 2026-12-21: Phase 4 full annotation/type system, inference/checking,
  diagnostics/config, meta files/precedence/conflicts, shared-`.lua`
  aggregation, type-aware tooling, META probes, fixtures, and benchmarks
  implemented and documented.
