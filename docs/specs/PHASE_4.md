# Phase 4 — LuaCATS Annotations, Type System, and Type Checking

**Status:** Stable (Phase 4 implemented; META-* probes verified; see §10)
**Phase:** 4
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_1.md](PHASE_1.md), [PHASE_2.md](PHASE_2.md),
[PHASE_3.md](PHASE_3.md), [quirks.md](quirks.md), [types.md](types.md)

## 1. Purpose and scope

Phase 4 turns the Phase 3 documentation scanner into a full LuaCATS-aware
static type system:

- LuaCATS annotation parsing, comment attachment, malformed-annotation
  handling, and `---@diagnostic` directives for the documented initial subset;
- the structural type model, balanced inference, type checking, and
  stable-coded type diagnostics (on by default);
- type-aware hover, completion, and signature help using resolved/inferred
  types and annotations;
- user meta files (`metaFiles` config key) with ambient definitions,
  precedence, merging, and conflict diagnostics;
- correct aggregation/attribution of type diagnostics for shared `.lua` files
  included by multiple carts;
- fixtures, false-positive regression corpus, snapshots, and benchmarks.

**Boundaries:** Phase 3 catalog/symbol/completion/hover/signature/definition
behavior is extended with types, not replaced. Workspace index/rename/
workspace symbols (Phase 5), semantic tokens/formatting/inlay hints/code
actions (Phase 6), plugins (Phase 7), and release tooling (Phase 8) are out of
scope.

**Pinned reference:** LuaCATS is defined by LuaLS conventions, not a formal
versioned standard. `docs/specs/types.md` records a pinned LuaLS
annotation-docs snapshot (tag/commit + retrieval date) and any deliberate
deviations; this spec's grammar is normative for PicoLSP. Probe results
applied for typing: numeric literal forms (`NUM-001`..`NUM-004`),
PICO-8 metatable features/metamethods (`META-001`/`META-002`), and API
string-method/typing details (`API-001`..`API-005`, including
`api-print-coercion`) are recorded in [quirks.md](quirks.md).

## 2. Packages and architecture

| Package | Responsibility |
|---|---|
| `internal/luacats` | Full annotation parser/attacher for the supported subset, tag models, type-expression AST/parser, comment blocks, `---@diagnostic` directive scanner (extends Phase 3 scanner) |
| `internal/types` | Type model, canonical formatting, assignability/subtyping, union/optional/class/generic operations, overload resolution, inference/checker, diagnostic codes/catalog |
| `internal/analysis` | Per-unit type snapshot attachment: meta definitions merged with catalog + cart symbols, type info per expression/binding, type-aware queries, diagnostic aggregation for shared `.lua` |
| `internal/config` | Activates `metaFiles` (workspace-folder scoped); `diagnostics.severities` accepts all Phase 4 codes |
| `internal/workspace` | Loads configured meta files per folder, injects into unit contexts, recomputes meta environments/diagnostics on config/meta file changes |
| `internal/lsp` | No new LSP capabilities required; existing hover/completion/signature/publishDiagnostics/`picolsp check` responses become type-aware |

No LSP types in `luacats`/`types`/`analysis`. All analysis remains pure over
immutable unit snapshots; unit snapshots record origin content hashes and
rebuild affected contexts on config/meta/source changes.

## 3. Annotation syntax, attachment, and directives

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
LiteralType := number-literal | string-literal | 'true' | 'false'
Name        := identifier (per dialect identifier rules)
TypeList    := Type (',' Type)*
ParamList   := Param (',' Param)*
Param       := Name '?'? ':' Type | '...' (':' Type)?
ReturnList  := Type (',' Type)*
TableShape  := '{' (Field ((',' | ';') Field)* (',' | ';')?)? '}'
Field       := Name '?'? ':' Type | '[' Type ']' ':' Type
```

- Whitespace/newlines inside `---@` tag payloads are insignificant; parsing
  errors produce `malformed-annotation` for that tag only (treated as
  `any`/unknown, other tags still parsed).
- Numeric literal types reuse the PICO-8 numeric literal parser and the
  verified PICO-8 forms (`NUM-001`..`NUM-004` in [quirks.md](quirks.md);
  decimal/hex fractional/binary/negative per dialect spec); value-normalized
  (`1`, `1.0`, `0x1` identical literal type). No fixed-point range/precision
  checking.
- `unknown` and `any` both suppress diagnostics on use/assignment; `any` is
  the permissive escape hatch, `unknown` is an opaque unknown value; both
  display as written. `error` is an internal type only.
- Named aliases/classes resolve through lexical/type namespace lookup (cart
  + meta + catalog); unresolved type names become `unknown` + `malformed-
  annotation` (or `type-declaration-conflict` where applicable; exact rule in
  §3.4).

### 3.2 Supported tags and semantics

| Tag | Attachment / syntax | Semantics |
|---|---|---|
| `@class Name[<T[: Constraint], ...>][: Parent]` | comment block; declaration/anywhere class extension | Declares/extends a closed structural class. Repeated declarations merge additively (generic parameter lists reuse/merge by name); parent fields inherited. Conflicting field types/duplicate incompatible declarations → `type-declaration-conflict` (Warning). |
| `@field name? Type` / `@field [Key][:] Value` | within a `@class`/`@enum` doc block | Declares optional/required named field or indexer. Tags are order-independent: fields attach to the class/enum in the same contiguous doc block, whether they appear before or after it. Visibility keywords are tolerated/ignored (unknown tag forms → malformed). |
| `@type Type` | before variable/global declaration, assignment, or table field | Explicit type for the declared symbol(s)/field; overrides inference. For multiple-name declarations, applies the same type to each declared name (or positional variants unsupported). |
| `@alias Name Type` | comment block | Named alias expanded to Type; conflicting redefinitions → `type-declaration-conflict`. |
| `@enum Name [Type]` | before a table constructor/assignment with constant keys | Declares enum type whose values are literal union of the enum table's constant values (numbers/strings), or an explicit value type when `[Type]` is given; enum table/keys usable; members typed as literals. Duplicate/conflict as `type-declaration-conflict`. |
| `@param name? Type` / `@param [name] Type` | function comment block | Parameter type; optional marker per pinned syntax (including bracketed names); matched by parameter name (including `...`); unknown/duplicate/extra `@param` names → `malformed-annotation` (no positional fallback). |
| `@vararg Type` | function comment block | Type of `...` vararg elements. |
| `@return Type` / `@return ... Type` | function comment block, repeated | Positional return types in order; a leading `...` marks a variadic return slot; fewer annotations → unannotated positions inferred; explicit annotations override inference for all annotated positions. |
| `@overload fun(params): returns` | function comment block | Additional call signature; tried alongside the primary signature per §4.4. Parameter names/types use `fun` grammar. |
| `@generic T[: Constraint] [, U[: Constraint] ...]` | function/class/alias block | Declares one or more type parameters with optional upper-bound constraints (including multi-return function-type constraints); inferred at call/instantiation (§4.5). |
| `@cast name Type` | standalone directive line before a statement or at the end of a block | From this point to end of the variable's scope (including trailing directive comments at block end), treats `name` (in-scope local/param/global) as `Type` for checking/display. Incompatible with the current concrete type (neither direction assignable) → `cast-type-mismatch` (Warning). Unknown name → `malformed-annotation`. |
| `@deprecated [message]` | any declaration block | Marks symbol deprecated for hover/completion; optional message text; optional diagnostic category `deprecated` (Off by default) at use sites. |
| `@meta` | meta file marker | Marks a configured meta stub file; ignored as documentation in normal cart/inline files. |
| `@diagnostic ...` | standalone directive line/region | §3.3. |

Unknown tags (including deferred `@module`, `@package`, `@source`,
`@operator`, visibility tags, `@see`, `@nodiscard`, inline `--[[@as T]]`) are
preserved comments and silently ignored.

### 3.3 `---@diagnostic` directives

- Standalone `---@diagnostic` comment lines support:
  - `disable: code1, code2 | all` / `enable: code1, code2 | all` — from this
    source position to the matching `enable` (or EOF): file/region scoping
    (disable/enable stacks per code; later enable re-enables; unmatched
    enable is harmless);
  - `disable-next-line: code... | all` — suppresses matching diagnostics whose
    start offset lies on the next source line (immediately following line);
  - `disable-line: code... | all` — suppresses diagnostics on the directive's
    own line.
- Codes match our stable diagnostic codes (including
  `malformed-annotation`, `type-declaration-conflict`, all type codes);
  unknown codes are ignored; `all` matches every type/annotation code.
- Directives apply only to type/annotation diagnostics from Phase 4 (not
  syntax/budget/cart diagnostics; those follow config toggles). Directives are
  comments, cost characters, never tokens; they can be inserted as quick fixes
  in Phase 6.

### 3.4 Attachment and malformed recovery

- **Attachment:** the contiguous block of `---` line comments immediately
  preceding a declaration/statement line attaches to it (no blank line, no
  non-`---` comment between block and target). Plain `--- text` lines are
  prose; `---@tag` lines are tags; `@return` positions are ordered and
  `@param` annotations match by parameter name (no positional fallback);
  other tags are order-independent. `--` non-doc comments
  never attach and break a block. A standalone `---@diagnostic` or `@cast`
  line applies by position even when adjacent to a block (if inserted directly
  above a declaration it becomes the last line of its contiguous block and is
  still processed as a directive).
- **Targets:** local/global declarations and assignments, function
  declarations (`function f`, `local function f`, `f = function`), method
  declarations, class/alias/enum declarations, and table-constructor field
  entries (for `@type`/`@class`-style field docs per pinned rules). Attaching
  tags to unsupported targets → ignored or `malformed-annotation` only if the
  tag itself is malformed; prose attachment to expressions is display-only.
- **Malformed recognized annotations:** code `malformed-annotation`, default
  Warning (configurable/off via `diagnostics.severities`), span = the
  offending tag line/type-expression range; never Error. The malformed tag or
  type is skipped/best-effort as `unknown`/`any`; other tags and checking
  continue. Unknown tags produce no diagnostic. Meta files use the same rule
  when analyzed.

## 4. Type system and inference

### 4.1 Type model

- Types: `nil`, `boolean`, `number` (single 16:16 fixed-point type; no
  int/float split or range checks), `string`, `table` (untyped table/any
  table), `function`, `thread`; literal types (number by value, string,
  booleans); unions; optionals (`T?` = `T | nil`); arrays (`T[]` as ordered
  table shape with number indexer); structural table shapes (open inferred
  records, closed classes, optional fields, indexers); classes (name, parent,
  fields/indexers, methods, generic params); aliases/enums (named wrappers
  with expansion); function types (named/optional/vararg params, multiple
  returns, type params); type parameters; `any`, `unknown`, internal `error`.
- **Canonical display:** unions flattened/deduplicated/sorted by kind/name
  (literal values numeric/string order); optionals rendered `T?`; functions
  `fun(a: T, b?: U, ...): R1, R2`; classes by name; aliases/enums by name in
  hover/signature display (expansion available in documentation text where
  useful).
- No standard-Lua library types exist; ambient globals/types come only from
  the embedded catalog + configured meta files + cart declarations.

### 4.2 Scopes, declarations, and two-pass analysis

- Unit context = assembled cart (or standalone `.lua`) plus workspace-folder
  meta definitions plus embedded catalog. Type checking runs per cart context;
  shared `.lua` code is checked in each parent cart context (§6).
- Pass 1 collects ambient/class/alias/enum declarations, global/function
  declarations, annotations, and function signatures (cart + meta + catalog).
  Pass 2 checks bodies and expressions. Globals/forward calls resolve any
  order; locals resolve lexically (declaration visible after its declaration;
  `local function f` sees itself).
- Annotated functions are checked against their annotations; inferred return
  types from returned expressions (union per return position; missing position
  `nil`; vararg returns `any` unless catalog/meta metadata refines). A bounded
  isolated prepass iterates unannotated global return inference so transitive
  forward chains resolve. Recursive unannotated function: uses of its return
  while unresolved degrade to `any`; annotated recursion is fully checked.
- Unannotated parameters are `any`; no call-site parameter inference.
- Table literals infer open records (literal field types widened per §4.3);
  static field additions open the shape; dynamic key writes (`t[k]`, `rawset`)
  mark the table open with unknown indexer (`any`); `@class`-annotated values
  are closed to declared fields and ancestors' fields.

### 4.3 Literal widening, assignability, and "definite mismatch"

- **Literal widening:** expression literals have literal types; inference for
  mutable variables/fields/returns widens literals to their base type unless
  the expected type is a literal-union/enum (then literal values are kept and
  checked). Explicit literal-type annotations (`@type 5`) keep the literal.
- **Assignability (`S <: T`):**
  - if `S` or `T` contains `any`/`unknown`/`error` → compatible (silent), no
    diagnostic;
  - `S = nil` assignable iff `T` is a union containing `nil` or `any/unknown`;
  - literal `L <: base(L)`; literal-to-literal equal values only;
  - union source `A|B <: T` iff every member is assignable to `T`; union
    target `S <: A|B` iff assignable to at least one member (optionals are
    unions with `nil`);
  - named alias/enum expands to its underlying type for assignability;
  - table/class structural width subtyping: every required field of target
    exists in source with assignable type (optional target field may be
    absent); extra source fields allowed (width subtyping); indexers match
    key/value assignability; arrays match array/table shapes with numeric
    indexer; open inferred tables with unknown dynamic shape only fail on
    missing *declared* target fields? An open table may be missing fields →
    missing required field is reported; if source is `any/unknown` silent;
  - functions: parameter contravariance, return covariance; callable
    compatibility requires compatible arity (source accepts target call's
    required args; optional/vararg per rules); multiple returns position-wise
    (fewer vs more handled by return lists; extra target returns require
    source positions or `nil`/optional);
  - classes are structural for assignability (parent fields included);
    nominal-only behavior is not used.
- **Definite mismatch:** a diagnostic is emitted only when expected and actual
  types contain no `any`/`unknown`/`error` anywhere relevant and `actual` is
  not assignable to `expected` after union handling. Otherwise stay silent.
  On any reported error, bind the offending expression/symbol to internal
  `error` so dependent diagnostics (`not-callable`, cascades) are suppressed.

### 4.4 Expressions, operators, calls, and overloads

- **Operators:**
  - arithmetic `+ - * / \ % ^` (binary) and unary `-`: operands must be
    `number` (else `operator-type-mismatch`); result `number`;
  - concat `..`: operands `string | number`; result `string`;
  - comparison `== ~= != < <= > >=`: equality accepts any operands; ordering
    requires `number`/`string` (matching) else mismatch; result `boolean`;
  - logical `and`/`or`: `not` accepts anything → `boolean`; `and`/`or` roughly
    return union of truthy/falsy parts: `A and B` = (falsy part of A) | B;
    `A or B` = (truthy part of A) | B; unknown/any → `any`;
  - length `#`: `string | table | any` → `number` (other concrete → mismatch);
  - bitwise/rotation/shifts `& | ^^ ~ << >> >>> <<> >><`: `number` operands →
    `number`; unary `~` `number` → `number`;
  - unary memory reads `@ % $`: `number` operand → `number` (parser resolves
    unary vs binary `%`; `@`/`$` always unary);
  - indexing `a[b]`: table/class/array/indexer/`any`/`unknown`; indexing
    concrete primitives (`number`/`boolean`/`nil`/`function`/`thread`) →
    `not-indexable`; table field/array/dynamic index result per shape
    (indexers; missing key → `unknown-field` only for closed classes with
    named field access via `.`, dynamic index on closed class → `any` silent
    or indexer if declared);
  - calls: non-function concrete callee → `not-callable`; `any`/`unknown`
    callee → args unchecked, result `any`; calls on `table`/class with
    `__call` metatable handled per §4.6.
- **Calls and overload resolution:** for a resolved function/overload set
  (primary signature + `@overload`s in declaration order, or catalog
  overloads):
  1. a signature is **applicable** if argument count fits required/optional/
     vararg params (last expression expanding multiple returns treated as
     unknown arity tail → applies to vararg/extra params), and each supplied
     argument type is assignable to the corresponding parameter type
     (unknown/any args make that position compatible);
  2. choose the first applicable signature; its parameter/return types are
     used for the call expression and argument checking;
  3. if none applies, pick the **best candidate** for diagnostics: fewest
     mismatched argument positions, then fewest arity errors, then first
     signature. Emit `param-type-mismatch` for mismatched supplied args,
     `missing-parameter` for missing required params whose type excludes
     `nil` (unless vararg/unknown arity), `redundant-parameter` for extra
     supplied args when no signature/vararg accepts them. Return type of a
     failed call = chosen signature's return type (to limit cascades) or
     `error` where appropriate.
  4. Argument evaluation: ast last argument is a call returning multiple
     values → expand return tuple; parenthesized call truncates to one; vararg
     expression `...` uses enclosing function's vararg type.
- **Methods/`self`:** `function T:m(...)` in a known class/table context gives
  implicit `self: T`; colon calls check receiver type against `self` (mismatch
  → `param-type-mismatch` anchored at the method-name token, message
  `Argument 1 (self) ...`); PICO-8 strings have no methods (`API-001`); dot
  calls do not bind self. Methods declared via `@field m fun(self: T, ...): ...`
  supported.
- **Multiple assignment/returns:** positional matching; missing positions
  `nil`; extra values allowed/ignored for assignment targets (Lua semantics;
  no diagnostic for extra returns); return positions checked against
  annotated expected return list; missing return positions checked as `nil`
  assignable to expected type.
- **Generics:** `@generic T`/`T: Base` declared on function/class/alias.
  At call/instantiation, infer type arguments by unifying parameter types
  with actual argument types/expected type (simple equality unification,
  first binding wins; nested generics like `T[]`/`{x: T}` supported
  structurally; constraints checked after substitution, violation →
  `param-type-mismatch` on the argument). Unresolved type parameters fall back
  to their constraint or `any`. Generic classes/aliases instantiate
  structurally; variance is invariant except where structure implies
  covariance. No higher-kinded/type-level computation.
- **Flow narrowing (cheap local cases):** for local variables/params only:
  `if x then` excludes `nil`/`false` from `x` in the then-branch; `if not x
  then` excludes truthy parts in then-branch; explicit `x == nil`, `x ~= nil`,
  `x == literal`, `type(x) == "..."` narrow within the branch (equality to
  literal narrows to that literal/union part); after if/else, merge branch
  types (union); loops use pre-loop type widened with assignments inside
  (single conservative pass); no narrowing across closures/aliases/fields.
- **Metatables/dynamic escapes:** see §4.6.

### 4.5 Diagnostic catalog and configuration (Phase 4)

All Phase 4 diagnostics integrate with Phase 2 publication/`picolsp check` and
`diagnostics.severities`; codes are lowercase kebab-case; default severities:

| Code | Default | Meaning / "definite mismatch" trigger |
|---|---|---|
| `param-type-mismatch` | Error | Supplied arg (or colon receiver `self`) not assignable to chosen parameter type |
| `missing-parameter` | Error | Fewer args than required params (type excludes `nil`, no vararg) |
| `redundant-parameter` | Warning | Extra supplied args not accepted by any signature/vararg |
| `return-type-mismatch` | Error | Returned expression not assignable to annotated return type (or missing return position checked as `nil`) |
| `assign-type-mismatch` | Error | Assignment/initializer/expected construction incompatible, incl. missing required class fields |
| `operator-type-mismatch` | Error | Operator operand types invalid and no compatible metamethod known |
| `not-callable` | Error | Calling a concrete non-function/non-callable value |
| `not-indexable` | Error | Indexing a concrete non-table/non-string/non-indexable value |
| `unknown-field` | Warning | Named field access missing on a closed class/table type with no `__index` escape |
| `undefined-global` | Warning | Unknown global not defined in cart/meta/catalog |
| `cast-type-mismatch` | Warning | `@cast` incompatible with current concrete type |
| `deprecated` | Off | Reference to `@deprecated` symbol (enabled via config) |
| `type-declaration-conflict` | Warning | Conflicting class/field/alias/enum/meta declarations |
| `malformed-annotation` | Warning | Malformed recognized annotation tag/type expression |

- Message templates carry expected vs actual canonical type text and symbol
  names, e.g.: `Argument 1 to 'spr': expected number, got string`;
  `Cannot assign string to variable 'x' of type number`;
  `Unknown global 'pritn' (did you mean 'print'?)`? (typo suggestion text not
  required; Phase 6 quick fix adds guess); `Field 'foo' does not exist on
  class 'Player'`. Exact wording is fixed by snapshot tests; semantic fields
  (types, names, positions) are normative.
- `relatedInformation`: type diagnostics link to the declaration/annotation
  that established the expectation (e.g., parameter annotation location in
  meta/cart, variable `@type` annotation, class `@field`). Deduplicate
  identical diagnostics; suppress cascades via `error` types; do not report a
  diagnostic whose span is inside an error-node region from Phase 1.
- `undefined-global` never fires for names defined by catalog built-ins,
  callbacks, meta files, or user globals; dynamic/unknown escapes may still
  produce it (warning, configurable/off).
- `diagnostics.severities` accepts all Phase 4 codes (unknown codes/values
  warn as Phase 2); `---@diagnostic` directives suppress matching type/
  annotation codes as §3.3.
- Diagnostics in shared `.lua` files aggregate across parent cart contexts
  (§6); syntax diagnostics stay Phase 1's.

### 4.6 Metatables and dynamic escapes

- Recognize `setmetatable(t, mt)` when both types are statically known
  (propagate through simple locals/aliases); attach the metatable type to
  `t` from that point (flow-insensitive per variable/table binding for the
  function/unit; if unknown at some sites, dynamic).
- **`__index`:** metatable type's `__index` field:
  - table/class type → its fields/indexer participate in missing-field lookup
    (result includes its field type; nilability from optional/unknown keys);
  - function type `fun(self, key): V` → missing named field access returns `V`
    (key literal not necessarily tracked; `unknown-field` suppressed);
  - unannotated/unknown/dynamic `__index` → missing field access returns `any`
    and never emits `unknown-field`.
- **Operator metamethods:** known metatable type fields named per Lua
  5.2/PICO-8 metamethods (`__add`, `__sub`, `__mul`, `__div`, `__mod`,
  `__pow`, `__unm`, `__concat`, `__len`, `__eq`, `__lt`, `__le`; bitwise
  `__and`, `__or`, `__xor` and shifts/rotations `__shl`, `__shr`, `__lshr`,
  `__rotl`, `__rotr`, verified by `META-001`; unary `~` has no metamethod and
  z8lua-style names `__band`/`__bor`/`__bxor`/`__bnot` are not consulted per
  `META-002`, since bitwise operations only consult `__and`/`__or`/`__xor`)
  with annotated function signatures: operator allowed with result type =
  metamethod return; `__call` allows calling table values with call
  signatures; known metatable lacking required metamethod →
  `operator-type-mismatch`; unknown metatable → permissive (`any` result, no
  operator diagnostic).
- **Dynamic escapes:** passing a table to an unknown/untyped function does not
  open its type automatically (no interprocedural mutation); `rawset`,
  dynamic key writes, unknown `__index`/operator uses, load-like escapes, and
  memory tricks mark affected tables/types open/dynamic → member/operator
  operations yield `any`/unknown with no diagnostics. When in doubt, fall
  back to `any` rather than reporting.
- `@operator` remains deferred; future support lowers onto this mechanism.

## 5. Meta files and scoping

- Activate `metaFiles` config key (string globs relative to workspace folder,
  Phase 2 glob semantics). Explicit opt-in only, never auto-discovered; each
  workspace folder has its own set; applies to all carts and configured
  standalone `.lua` units in that folder; included `.lua` inherits the cart's
  meta context.
- Meta files must carry `---@meta` (files without it still parsed as
  LuaCATS definitions? Rule: configured meta files are treated as meta stubs;
  `@meta` recommended/documented, optional marker accepted, files treated as
  meta regardless once configured). Stub function bodies are not checked;
  syntax errors in a meta file are reported on that meta file document when
  opened/analyzed (never as cart/runtime diagnostics); annotation analysis
  still proceeds best-effort.
- Meta files never count toward any cart's token/character budgets.
- **Precedence/merging:** embedded catalog (lowest) < workspace meta files <
  inline cart declarations/annotations (highest). Class/alias/enum
  declarations merge additively across layers; identical/redundant
  declarations merge silently; conflicting field types, alias/enum
  redefinitions, or incompatible duplicates emit `type-declaration-conflict`
  (Warning) at the conflicting declaration (meta file span or cart annotation
  span). Inline declarations override/extend meta and built-ins predictably;
  overriding built-in global names is allowed.
- Meta definitions participate in completion (items with definition locations
  in meta files), hover, definition (Location in meta file line), signature
  help, and type checking. User meta symbols are indexed/used only in that
  workspace folder's contexts.
- Configured standalone `.lua` uses its folder's meta files; if included by a
  cart, cart context (with cart inline declarations) wins as already decided.

## 6. Shared `.lua` diagnostics and cart contexts

- A `.lua` file included by multiple carts is type checked separately in each
  parent cart context (with that cart's inline annotations/code and the
  folder's meta/catalog). Diagnostics published on the `.lua` document are the
  aggregated union across parent contexts:
  - deduplicate identical `(code, severity, span, message)` entries;
  - context-dependent diagnostics (present in only some parent carts, or
    differing severity/message) include `relatedInformation` entries naming/
    linking the applicable cart URI(s) (span `[0,0)` or cart anchor); severity
    = highest severity among contexts for that span/code (config overrides
    consistent per workspace folder);
  - context-independent syntax diagnostics (Phase 1) appear once without
    attribution.
- A `.lua` file not included by any discovered cart is analyzed as a
  standalone unit only when opted in (Phase 2 rules); if it is both included
  and opted-in, cart contexts win and no standalone diagnostics are emitted.
- Recompute when any parent cart, meta file, config, or the `.lua` buffer
  changes; unit snapshots record content hashes for future per-unit cache
  keying.
- Cart `.p8` document diagnostics remain cart-context diagnostics (cart inline
  + meta + catalog); included `.lua` diagnostics also surface on the cart's
  own diagnostic set? **Rule:** duplicate diagnostics are not copied onto the
  cart document; `.p8` shows its own code diagnostics + cart budget/structural
  diagnostics, `.lua` shows its own code diagnostics aggregated across
  contexts. (Include-directive diagnostics remain on the directive line in
  the file containing the directive.)

## 7. Type-aware tooling

- **Hover:** shows resolved types alongside Phase 3 docs:
  - variables/locals/params/globals/fields: `(<kind>) name: <Type>` code block
    with canonical type, definition location, docs/tags;
  - functions/methods: typed signature with optional/vararg params and
    returns, docs/@param/@return rendered with resolved types;
  - classes/aliases/enums: declaration kind, canonical type/fields summary
    (for class: fields list with types/optionality), docs;
  - API catalog entries are type-checked against the type model and display
    typed signatures/returns using pseudo-enum aliases (hovering an alias/param
    still shows code notes + manual link);
  - `deprecated` symbols noted; inline annotation expressions (if hover on
    annotation type name) resolve to type/class/alias docs/definition.
  - Budget hover precedence from Phase 2/3 remains unchanged.
- **Completion:** type-aware member completion:
  - receiver resolved via Phase 4 type inference for variables/expressions
    (annotations + inference + class fields/methods + metatable `__index`
    fields; indexer entries are not offered as named completion items);
  - member candidates: class declared fields/methods (and inherited/parent
    fields), open inferred table known fields, no string methods for string
    receivers (`API-001`), dynamic/open/any receivers yield no member suggestions
    (avoid noise); union receivers offer fields present in any known member
    (field type union/nil); names deduped; ranking Phase 3 rules; details
    include typed signatures/types;
  - value-position candidates remain Phase 3 plus meta-defined symbols;
    docs/details updated with resolved types; type-only names not offered in
    value position.
- **Signature help:** API + user functions/methods
  with parameter names/types from annotations/inference (unannotated params
  display their names with `any` type omitted or shown as `any`; use
  syntactic names); active signature chosen by overload applicability using
  supplied argument types when determinable, else arity match as Phase 3;
  `activeParameter` tracking unchanged; return/multiple returns shown in
  documentation; `@deprecated` noted.
- **Definition:** type names/aliases/classes fields/methods resolve to
  declarations in cart/meta files (updating Phase 3 basic type-name support);
  built-in aliases/classes return null (manual link in hover).
- **Inlay hints/formatting/semantic tokens** remain Phase 6; `picolsp check`
  output now includes Phase 4 diagnostics/totals unchanged.

## 8. Fixtures, tests, verification

- **Unit tests (`internal/luacats`, `internal/types`):** type-expression
  parser (all grammar forms, literal forms, malformed recovery), tag parser/
  attachment rules, `@diagnostic` directives (region/next-line/line/nesting/
  unknown codes), assignability table (literal/union/optional/class/function/
  generic/indexer/optional-field/width/any/unknown), overload selection,
  generic inference/constraints, operator typing, narrowing, metas,
  `@cast`/`@enum`/`@deprecated` semantics, cycle/recursion guards, error-type
  cascade suppression.
- **Fixtures:** `testdata/types/<slug>/` standalone `main.lua` fixtures with
  `diagnostics.golden.json`; `testdata/meta/<slug>/` workspace-folder fixtures
  with `.picolsp.json` activating `metaFiles`; hover/completion/signature/
  definition and shared-`.lua`/conflict behavior covered by inline
  `internal/analysis`/`internal/workspace` regression tests; PICO-8
  metatable/string-method probes (`META-*`/`API-*` in `quirks.md`).
- **False-positive regression corpus:** run the type checker over the valid
  committed `testdata/carts/` and `testdata/includes/` fixtures whose
  `diagnostics.golden.json` expects zero diagnostics, plus dynamic table,
  metatable, and eventual-typing patterns, to keep balanced behavior honest;
  fixtures with intentional diagnostics remain covered by their own golden
  tests.
- **Diagnostics aggregation tests:** shared `.lua` included by multiple carts
  with agreeing/disagreeing contexts, relatedInformation attribution,
  recomputation on contributor/meta/config change, cart vs `.lua` diagnostic
  placement, standalone precedence.
- **LSP integration tests:** type-aware completion/hover/signature/definition
  over in-memory/stdio; `publishDiagnostics` updates on edits/config/meta
  changes; config severity overrides and `---@diagnostic` suppression;
  performance benchmarks for max-size carts and meta-heavy contexts.
- **Catalog suite:** every catalog example snippet type-checks per expectations;
  catalog definitions parse/type-check with pinned catalog types.
- **Exit verification:** matches ROADMAP Phase 4 exit criteria: suites pass,
  meta load/scope/conflict correct, diagnostics default-on/configurable/
  suppressible with no unexpected errors on valid corpus, type-aware tooling
  responds to inferred/annotated types, malformed annotations degrade
  gracefully, performance acceptable.

## 9. Out of scope for Phase 4

- Workspace-wide index/references/rename/workspace symbols (Phase 5);
  semantic tokens/formatting/inlay hints/folding/code actions (Phase 6); plugin
  work (Phase 7); release tooling (Phase 8).
- `@operator`, module/package tags, visibility tags, inline `--[[@as]]`
  casts, higher-order/generic type-level computation, interprocedural
  inference beyond function return types, call-site parameter inference,
  fixed-point range/precision checking, flow analysis across closures/loops
  beyond §4.4, declared multi-variable positional `@type` variants.

## 10. Implementation record (2026-12-21)

- **Packages:** `internal/luacats` (extended annotation parser: generic
  parameters/constraints, `@cast`, `@diagnostic` directives, `@vararg`,
  `@overload`, indexer `@field [Key] Type`, `@enum` optional value type,
  type-name Unicode/glyph continuation, tag spans); `internal/types` (type
  model/formatting, value-normalized literal parsing/string decoding,
  assignability/subtyping, overload/generic instantiation and constraint
  checking, operator/metatable typing, flow narrowing, annotation/comment
  attachment and `---@diagnostic` suppression with origin-document scoping,
  meta/catalog environment building and declaration conflict merging, unit
  checker with expression/binding/token/receiver/call-resolution snapshots,
  max-cart and meta-heavy benchmarks); `internal/analysis` (unit type snapshot
  integration, diagnostic severity/directive filtering, type-aware
  hover/completion/signature/definition, source-order-preserving Phase 3
  member/hover behavior, meta globals/members completion and tooling,
  catalog-example type-check suite, false-positive fixtures/corpus);
  `internal/workspace` (per-folder meta-file discovery/loading, TypeEnv
  injection into carts/standalone units, meta-file overlays/invalidation,
  meta diagnostics publication including unopened meta files, shared-`.lua`
  context aggregation/dedup/severity/relatedInformation attribution);
  `internal/config` (`metaFiles` glob validation activation and all 14 Phase 4
  diagnostic codes accepted by `diagnostics.severities`); `internal/lsp`
  (existing handlers become type-aware; meta diagnostics targets; config
  severity/deprecation/directive behavior); `cmd/picolsp` (type diagnostics in
  `check`, workspace-root `.picolsp.json` metaFiles/severity loading resolved
  as the outermost ancestor config up to the nearest `.git` boundary from the
  checked file, and configured meta stub validation).
- **Open decisions resolved/recorded:**
  - Pinned LuaLS snapshot reused: `lua-language-server` commit
    `1d3993bad0b0e5831096621b87e236711401713f` (2026-12-13; retrieved
    2026-12-20) with deviations/limits recorded in
    [types.md](types.md) §2 (incl. deferred tags, named `@param` matching,
    catalog `print`/`printh` `str: any` coercion to avoid false positives).
  - Numeric literal probe results recorded: `NUM-001`..`NUM-004` (decimal,
    hex fractional, binary, negative/complement forms; no exponent literals).
  - Probe results recorded: `META-001` supported metamethods (`__add`..`__pow`,
    `__unm`, `__concat`, `__len`, `__eq`/`__lt`/`__le`, `__call`, `__index`
    table/function, `__newindex`, `__and`/`__or`/`__xor`,
    `__shl`/`__shr`/`__lshr`/`__rotl`/`__rotr`) and `META-002` unsupported
    z8lua-style bitwise names (`__band`, `__bor`, `__bxor`, and `__bnot` all
    directly probed) plus no unary-bnot metamethod; backed by
    `testdata/probes/{meta-metamethods,meta-bitwise-unsupported,
    meta-bor-unsupported,meta-bxor-unsupported,meta-bnot-unsupported}/`.
  - Diagnostic spellings/default severities/message templates (§4.5),
    overload best-candidate ordering, generic unification/constraint
    behavior, structural assignability/variance, and class method-field
    construction rules fixed in [types.md](types.md).
  - Hover presentation decision: keep Phase 3 declaration/kind/docs output and
    append resolved canonical type or typed function signature in a fenced
    block; class/alias/enum hovers include fields/target/members and meta
    locations. Completion/member details include typed signatures/types;
    colon method signature help hides implicit self; active signature uses
    checker overload resolution when available (arity fallback otherwise).
  - Meta diagnostics surfacing decision: configured meta files are LSP publish
    targets even when unopened; malformed-annotation,
    type-declaration-conflict, and meta syntax errors publish on the meta URI
    (severity/directive filtered) and are never copied onto carts; meta
    definitions merge catalog < meta files < inline cart declarations.
- **Fixtures/tests/verification:** `testdata/types/{classes-generics,
  metatables,annotations-directives,varargs-returns}/` golden diagnostics;
  `testdata/meta/{user-stubs,conflict}/` workspace-folder fixtures;
  `internal/types` unit suites (assignability, literals, operators,
  metatables, generics, overloads, narrowing, enums, casts, directives, meta
  merging/conflicts, dynamic escapes) and benchmarks; `internal/analysis`
  meta-aware tooling, catalog-example type-check suite, false-positive valid
  fixture corpus and dynamic pattern test; `internal/workspace` meta
  loading/overlay/conflict publication and shared-`.lua` aggregation tests;
  `internal/lsp` meta diagnostics/tooling/config severity/deprecation/
  directive integration tests; `cmd/picolsp` CLI type diagnostic/meta config
  tests. Existing Phase 2/3 suites pass (Phase 3 tests asserting user
  signature help was null and the exact single-tab hover snapshot were
  updated for Phase 4 behavior).
- **Benchmarks recorded locally (Go 1.27.5, linux/amd64, AMD Ryzen 7 7840U):**
  `BenchmarkTypeCheckMaxCart` ~8.4 ms/op (220 annotated functions/classes +
  ~50k-char cart); `BenchmarkTypeCheckMetaHeavy` ~0.64 ms/op (30 meta files ×
  20 classes/functions).
