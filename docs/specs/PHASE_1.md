# Phase 1 — PICO-8 Language Front End

**Status:** Stable (Phase 1 implemented and verified against PICO-8 0.2.7
probes/fixtures; see §11)
**Phase:** 1
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_0.md](PHASE_0.md), [quirks.md](quirks.md), [dialect.md](dialect.md),
[counting.md](counting.md), [cart-format.md](cart-format.md)

## 1. Purpose and scope

Phase 1 delivers the pure-Go PICO-8 language front end:

- a lexer that turns flat source bytes into a lossless token/trivia stream;
- a lossless concrete syntax tree (CST) and error-tolerant parser for the
  PICO-8 0.2.7 dialect (native z8lua-modeled grammar, no preprocessor
  emulation, no desugaring in the tree);
- exact token and character counting APIs driven by the counting rules and
  oracle fixtures;
- the Phase 1 `picolsp tokens` CLI over flat code text;
- conformance fixtures, unit tests, fuzz targets, and benchmarks.

**Boundary with Phase 2:** the front end consumes a flat source buffer
(`[]byte`) and produces flat byte offsets only. It has no filesystem, cart,
`#include`, tab-assembly, or LSP knowledge. Phase 2 builds the assembled buffer
(concatenating tabs, replacing `#include` lines), owns the source map back to
real files/tabs, and maps LSP positions. `-->8` lines are ordinary line-comment
trivia here; `#include` directives are not handled by the front end (the
assembler removes/replaces them before lexing; raw `#include` text in a flat
unit is just code tokens `#` + `include`).

**Probe status:** Phase 1 rules are probe-verified against PICO-8 0.2.7 and
recorded in [quirks.md](quirks.md) (`CHAR-002`..`CHAR-008`, `TOK-001`..
`TOK-010`, `ID-001`..`ID-004`, `NUM-001`..`NUM-004`, `SYN-001`..`SYN-008`)
with fixture data in `testdata/counting/` and `testdata/parser/` (see §11).
`CHAR-006` include-line replacement accounting and the `INC-*`/`CART-*` rows
were resolved in Phase 2 (see [quirks.md](quirks.md) and
[PHASE_2.md](PHASE_2.md) §12). Implementation keeps contextual/probe-sensitive rules in
fixture-tested tables so future oracle findings update spec, quirks, fixtures,
and code together (§9).

## 2. Package layout and API contract

### 2.1 Packages

Flat packages under `internal/` (no public library stability promise beyond
the binary; no third-party dependencies):

- `internal/source` — `Span{Start, End int}` (flat byte offsets, half-open
  `[Start, End)`), small helpers for line/column or slicing if needed.
- `internal/lexer` — token kinds, `Token`, trivia handling, `Lex(src []byte)`.
- `internal/parser` — CST node kinds, `Parse(src []byte) *Tree`, diagnostics,
  recovery, helper accessors.
- `internal/counting` — token and character counting APIs and rule tables.
- `cmd/picolsp` — CLI wiring (`tokens` implemented here; `version` updated;
  `check` remains reserved).

### 2.2 Core API guarantees

- **Lossless:** the token stream (including trivia) covers every byte of the
  input exactly once, in order: concatenating token texts reproduces `src`
  byte-for-byte. Empty input yields an empty/zero-length stream and valid tree.
- **Byte-faithful:** tokens store raw source bytes (or exact substring spans);
  no case folding, newline normalization, or unicode decoding mutates text.
  Invalid UTF-8 and NUL bytes are preserved and never panic.
- **Stateless and concurrent:** `Lex`, `Parse`, and counting functions do not
  mutate package globals and are safe for concurrent use. No panics on any
  input (fuzz invariant).
- **CST:** `Tree` contains the token stream (or indexes into it), the root
  node covering the full source span `[0, len(src))`, typed node kinds,
  diagnostics, and helpers for traversing children/tokens, finding the
  narrowest node at a byte offset, and testing whether a position is inside an
  error region.
- **Counting is separate from parsing:** token/character counting APIs accept
  the token stream or raw bytes directly and work on incomplete/ill-formed
  input independently of parse success. Token counting returns per-token
  contributions with spans (for Phase 2 attribution).
- **Stateless front end:** no LSP types, no config, no file I/O. Positions are
  flat byte offsets; LSP line/UTF-16/UTF-8 position conversion belongs to
  Phase 2.

## 3. Lexical specification

### 3.1 Token/trivia stream

- The stream contains **significant tokens** and **trivia tokens** in source
  order. Trivia kinds: horizontal whitespace, newline (raw line-ending bytes
  preserved), line comments, long comments, doc-line-comment flag.
- Newlines are distinct trivia tokens (not merged with horizontal whitespace)
  so the parser can enforce line-bounded shorthand rules and statement
  boundaries; raw `\n`, `\r\n`, `\r` bytes are preserved exactly.
- Comments: `-- ...` line comments, `// ...` line comments (PICO-8/C++ style),
  and long comments `--[[ ... ]]` / `--[=[ ... ]=]` (Lua long-bracket levels).
  A line comment whose text begins with `---` (three dashes, not
  `----`/long comment) is marked `Doc` (used by Phase 3/4 LuaCATS scanning);
  all comments stay trivia and are preserved verbatim.
- `-->8` tab markers are ordinary line-comment trivia (no special token kind).
- No comment/trivia token contributes tokens; character counting counts them
  per `counting.md`.

### 3.2 Significant token kinds

- **Keywords (Lua 5.2 set):** `and break do else elseif end false for function
  goto if in local nil not or repeat return then true until while`. Keyword
  recognition is lowercase-only (`ID-004` verified: uppercase/mixed spellings
  are identifiers or syntax errors); raw token text is always preserved.
- **Identifiers:** raw name tokens; case-sensitive and not normalized
  (`ID-001`/`ID-002`). Bytes `>= 0x80` are accepted in identifiers including
  UTF-8/P8SCII glyphs; raw bytes are preserved (`ID-003`).
- **Literals:** `nil`, `true`, `false` (keywords/literals), numeric literals
  (see §3.3), short strings (`'...'`, `"..."`), long strings
  (`[[...]]`/`[=[...]=]`). String escape handling/validation follows the
  dialect spec (`dialect.md`); P8SCII escapes (`\*`, `\+`, `\-`, `\|`, `\#`,
  `\^`, `\a`, `\v`, `\f`, etc.) are preserved inside raw string tokens.
  Unterminated strings/long strings produce lexical error diagnostics and an
  error token spanning to EOF/line end without panicking.
- **Operators and punctuation** (maximal-munch; compound operators are single
  tokens):
  - arithmetic/misc: `+ - * / % \ ^ # ..`
  - unary/binary memory and bitwise: `@ % $ ~ ^^ & | << >> >>> <<> >><`
  - comparison: `== ~= != < <= > >=`
  - assignment: `=` and compound assignments `+= -= *= /= %= \= ^= ..= &=
    |= ^^= <<= >>= >>>= <<>= >><=`
  - brackets/delimiters: `( ) [ ] { }`
  - punctuation: `, ; : :: . ...`
  - print shorthand: `?` (dedicated token `Question`/`PrintShorthand`)
  - `%` is one token used as both unary peek2 and binary modulo; `~` is one
    token used as unary bnot and binary xor; resolution is in the parser.
- **Unknown bytes:** any byte sequence not forming a valid token becomes an
  error token consuming at least one byte (exact byte extent deterministic;
  never infinite-loop), with a lexical diagnostic.
- **`#include`:** not recognized lexically; `#` is the length operator token.
- The complete operator/precedence/keyword table is mirrored in
  `dialect.md`; changes there must update lexer tables and fixtures.

### 3.3 Numeric literals

Verified forms (`NUM-001`..`NUM-004`):

- decimal integers and fractions, leading/trailing dot (`.5`, `1.`);
- hexadecimal literals `0x...`/`0X...` with optional fractional part
  (`0x11.4000`, `0x.8`);
- binary literals `0b...`/`0B...` with optional fractional part
  (`0b1001.1`, `0b.1`);
- exponent literals (`1e-1`, `1e2`, `~1e4`) are **not accepted**; `1e2`
  tokenizes as number `1` followed by identifier `e2`;
- unary `-`/`~` are separate operator tokens (never folded in the lexer);
  counting folding requires adjacency in unary context (§5.1);
- number followed immediately by an identifier (`a=1b=2`) tokenizes as number
  `1`, identifier `b`, operator `=`, number `2`; hex consumes valid hex
  letters (`0x11b=2` fails at `=`; `0x11g=2` splits before `g`);
- malformed forms (`0x`, `0x.`, `0b`, `0b2`, `1..2`) produce invalid number
  error tokens/diagnostics while preserving bytes.

The dialect spec owns exact literal syntax; lexer tests and fixtures cover
every form.

## 4. Grammar, CST, and diagnostics

### 4.1 Grammar

Normative reference: PICO-8 0.2.7's z8lua grammar (PICO-8 0.2.6+ has no regex
preprocessor) plus Lua 5.2 constructs. `dialect.md` holds the verified grammar
and accept/reject rules; probe results are recorded as `SYN-*` rows in
`quirks.md`.

Constructs that must be represented with original tokens in the CST (no
desugaring):

- Standard Lua 5.2: chunks/blocks; local/global assignments (including
  multiple targets/values); function declarations/expressions, `local
  function`, methods (`function t:m()`), varargs, parameters; calls including
  method calls, call-string/call-table syntax (`f"x"`, `f{...}`); table
  constructors (list/record/mixed); indexing/dot access; `if`/`elseif`/
  `else`/`end`; `while`/`do`/`end`; numeric and generic `for`; `repeat`/
  `until`; `do` blocks; `return`; `break`; `goto`/labels `::name::`;
  parenthesized expressions; literals; unary/binary expressions.
- PICO-8 extensions: `!=` (not equal), compound assignments, bitwise/
  rotation/logical-shift/floor-division operators, unary `@`/`%`/`$` memory
  operators, binary/hex fractional literals, `//` comments, single-line
  `if (cond) ...` and `while (cond) ...` shorthands (line-bounded, optional
  `do` in place of `then` since 0.2.6), `?` print shorthand statement
  (placement/line rules per probes), compound assignments (newline placement
  per `SYN-008`), etc.
- **Shorthand AST/CST nodes preserve original syntax**:
  - `ShorthandIfStmt` / `ShorthandWhileStmt`: the initial condition and first
    body token must be on the same physical source line as the `if`/`while`
    keyword (newlines inside long comments/strings in the condition or before
    the first body token invalidate shorthand: `if (true --[[c\n]]) a=1`,
    `if (true) --[[c\n]] a=1`, `if ([[x\ny]]) a=1`, and
    `if --[[c\n]] (true) a=1` are rejected); once the body starts, statements
    are bounded by the next logical newline token (`TokenNewline`), so long
    comments/strings after the first body statement do not end the body while
    nested compound constructs, closing delimiters, and header names must stay
    on that logical line; same-line `else` attaches to shorthand `if`, while
    shorthand `if` also supports same-line `elseif condition then/do body` chains
    and a trailing `else body`; next-line `elseif`/`else` only attach to an
    enclosing standard `if` (`SYN-001` verified); standard `if` accepts `do`
    in place of `then` (`SYN-002`). Shorthand classification requires a
    same-line token after the condition and no `(` token after the initial
    balanced parenthesized condition group; e.g. `if (true) and false a=1`,
    `if ((true) and false) a=1`, and `if (true) and t[1] a=1` are shorthand,
    while `if (true) and (false) a=1`, `if (true) and f() ...`, and
    `if (true) and function() end ...` are standard-if syntax and rejected
    without `then`/`do`. Empty bodies are allowed with `;` or before a
    same-line `else`/`elseif`/enclosing delimiter (`if (false) else a=1`,
    `do if (true) end`, `do while (false) end`); colon separators, bare
    newline/EOF bodies after the condition, and top-level unmatched
    `if (true) end` are rejected (`SYN-004`).
  - `PrintShorthandStmt` for `? expr` (desugars semantically to a print call
    in the dialect spec/helpers only). Nested `?` is accepted where an
    expression is expected (`??1`, `?1,?2`, `?1 + ?2`, `x=??1`), while a `?`
    followed by another statement/invalid token (`?1 ?2`, `?1;?2`, `?1 a=1`)
    and a trailing comma (`?1,`, `?1,2,`, `x=?1,`) are syntax errors.
  - Compound assignment nodes record the operator token; helpers may expose
    equivalent expanded semantics; the tree itself keeps original tokens.
- **Verified contextual rules:** Postfix call/index/member suffixes apply only
  to prefix expressions; a non-prefix expression ends before a suffix token,
  so `a=1 (f)()` and `a=1\n(f)()` parse as an assignment followed by a
  parenthesized call statement, while `a=1(2)` is rejected because `(2)` is
  not a statement. `return` must be the last statement in its block with an
  optional single `;`; direct chunk-level `return` is rejected; `break` is
  valid only inside loops and loop context resets across nested functions.
  `...` is valid at chunk top level and only inside functions whose parameter
  list includes `...`; nested non-vararg functions reject it. `goto`/labels
  reject undefined/duplicate labels and jumps into local scope; the
  end-of-block label exception applies to non-chunk `do`/function/loop blocks
  but not `repeat` bodies (locals remain in scope through `until`). PICO-8
  0.2.7 accepts a bare `local` or trailing comma (`local a,`) at top-level EOF
  without a syntax error (not inside a shorthand body); it also accepts
  EOF-truncated field access ending in `.` in standalone statement expressions
  and assignment target lists (`a.`, `a.b.`, `a[1].`, `f().`, `(a).`, `a,b.`,
  `a,b.c.`, `a[1],b.`, `a,b().`, `a,(b).`) and assignment target lists ending
  in a trailing comma (`a,`, `a,b,`, `a.b,c,`, `a[1],b,`) at top-level EOF.
  The EOF-dot quirk does not apply inside larger expressions (`x=a.`,
  `local x=a.`, `a+=b.`, `x=1+a.`, `repeat a=1 until a.` are rejected). Other
  missing local/field/expression names are rejected. Return inside a shorthand
  body ends at the
  shorthand logical line (`if (true) return 1\nb=2` is valid; a trailing comma
  `if (true) return 1,\nb=2` is rejected without consuming the next line).
- **Precedence/associativity** mirror PICO-8's Lua-derived table (from lowest
  to highest): `or`; `and`; comparisons (`== ~= != < <= > >=`); bitwise or
  `|`; bitwise xor `~`/`^^`; bitwise and `&`; shifts/rotates (`<< >> >>> <<>
  >><`); concat `..` (right-assoc); add/sub `+ -`; mul/div/mod/floor-div
  `* / % \`; unary `not # - ~ @ % $`; power `^` (right-assoc); postfix
  call/index/member. Verify against manual/z8lua and encode parser table; table
  changes require precedence tests.
- **`#include` / tabs:** not grammar productions here; see §1 boundary.

### 4.2 CST shape

- Typed node kinds covering blocks, statements, expressions, names/literals,
  table fields, function params, error nodes; every node has a `Span` covering
  its tokens/children; nodes expose child nodes and token access.
- Error nodes (`ErrorNode`) wrap skipped/expected tokens for recovery; virtual
  missing tokens (inserted expectations) are represented without inventing
  source bytes (zero-length markers). No source bytes are added/removed.
- Tree invariants: root span equals `[0, len(src))`; child spans are ordered
  and within parent; token ranges partition input; traversal helpers never
  panic.
- Implementation is a plain slice-based tree in pure Go (no persistent
  red-green/rowan runtime, no incremental reparsing). Phase 2+ analyses consume
  the CST/tokens; full reparse per change is expected.

### 4.3 Error recovery and diagnostics

- **Recovery:** recursive-descent/Pratt parser with explicit synchronization
  sets:
  - statement-level recovery syncs at statement boundaries (`;`, newlines
    before statement-starting keywords, block delimiters `end`/`else`/
    `elseif`/`until`, next top-level statement starter); missing delimiters
    and shorthand line-boundary errors leave the next line's tokens for
    separate statements instead of swallowing them (e.g. `if (true) a=\nb=2`
    keeps `b=2` as an `AssignStmt`, and `function f() return 1\na=2 end`
    keeps `a=2`);
  - block-level recovery inserts zero-length missing `end` markers when
    needed to close constructs at EOF/outer block boundaries; when a missing
    delimiter/name is caused by a shorthand line boundary or next logical
    line, the diagnostic and missing marker are anchored at the end of the
    previous line, leaving the next line's tokens intact for recovery (so
    `f(1\nb=2` keeps `b=2` outside the missing-`)` error region);
  - recursive descent enforces a nesting-depth limit (512), emitting a
    `nesting too deep` diagnostic instead of overflowing the Go stack on
    deeply nested malformed input;
  - expression-level recovery syncs at `,`, `;`, `)`, `]`, `}`, newline/block
    boundaries, or next binary operator where safe;
  - every recovery step consumes at least one token or closes a construct
    (guaranteed progress, no infinite loops); EOF wraps remaining constructs
    and stops.
- **Diagnostics:**
  - Severity **Error**; stable diagnostic code `syntax-error` (message text
    describes expected/found token; exact wording finalized in implementation
    tests, not oracle-dependent). Lexical errors (unterminated string/long
    comment, invalid character, malformed number) also use code
    `syntax-error` with clear messages.
  - Emit diagnostics only from explicit rejection points that are **verified
    PICO-8 0.2.7 rejections** (encoded as parser rejection rules tied to
    accept/reject fixtures/quirk IDs). The parser accepts a tolerant superset
    for recovery; recovery nodes/missing tokens never themselves emit
    diagnostics; uncertain shorthand/syntax edges are accepted until probes
    settle them.
  - `syntax-error` is on by default (per Phase 1/6 decisions); budget warnings
    and other diagnostics arrive in Phase 2+.
  - **Cascade control:** at most one diagnostic per recovered statement unless
    the next error is clearly independent; suppress diagnostics within/at the
    boundary of an error node region; expose `InErrorRegion(offset)` for later
    phases so analyses/type checking can suppress dependent diagnostics. A
    block/body entered after a header error inherits suppression for its first
    token/statement, preventing duplicate diagnostics at the same token
    (`for i=1,2,3,4 do end` and `if (true)\n}` each yield one diagnostic),
    malformed label/goto forms keep one diagnostic per recovered statement,
    and shorthand bodies propagate their error state so enclosing missing-end
    markers do not cascade.
  - Spans: point at the offending token (start..end); for missing-token errors
    use a zero-width span at the insertion point. All spans are flat byte
    offsets within `[0, len(src)]`.
  - Incomplete input is normal editor input: produce a valid prefix + minimal
    useful diagnostics, always defined counts, never panic.

## 5. Token and character counting

Counting rules are owned by `counting.md` and verified against oracle fixtures;
this section defines the Phase 1 API and contract.

### 5.1 Token counting

- Input: lexer token stream (trivia included or filtered consistently) and
  source bytes as needed for spans. Works on incomplete/error-containing token
  streams; independent of parser diagnostics.
- Output: total token count plus per-significant-token contributions
  (`TokenContribution{Span, TokenIndex, Count int}`; trivia contributes zero
  and may be excluded from contributions) so Phase 2 can attribute totals to
  tabs/included files. Counts are non-negative integers.
- Rules are table-driven by token kind/context per `counting.md` and pinned by
  the oracle fixtures and `TOK-*` probe results:
  - count identifiers, literals, operators (weights per table), opening
    brackets `( [ {`, keywords except `local` and `end`;
  - strings of any length = 1; `local`/`end` = 0; commas, semicolons, periods,
    colons, `::`, closing brackets `) ] }` = 0; comments/whitespace = 0;
  - unary `-`/`~` applied to an immediately adjacent numeric literal in unary
    context folds into the literal token cost (contextual rule in the
    counting pass, not the lexer); whitespace breaks folding; binary `-`/`~`
    after expression-ending tokens (identifiers, strings, keywords including
    function-expression `end`, closers, `...`) counts 1;
  - compound assignments, `?` shorthand, bitwise/rotation/floor-division
    operators, and incomplete/unterminated tokens have verified weights in
    `counting.md`/fixtures (`TOK-001`..`TOK-010`).
- Counting pass never consults parse trees or diagnostics.

### 5.2 Character counting

- Input: raw flat source bytes; independent of lexing/parsing. Returns an
  integer total (and a helper for per-range aggregation used by Phase 2).
- Rules live in `counting.md`, pinned by fixtures and verified `CHAR-*`
  results in `quirks.md`: comments/whitespace included; effective limit
  `65,535` (`CHAR-001`); P8SCII glyph UTF-8 sequences count 1 while other
  UTF-8 bytes count per byte (`CHAR-007`); invalid bytes/NUL raw-byte
  preservation (`CHAR-008`); `-->8` markers count as comment characters
  (`CHAR-005`). PICO-8 `.p8` loader CRLF normalization, final-newline
  exclusion, and NUL line truncation are recorded for Phase 2 assembly
  (`CHAR-003`/`CHAR-004`/`CHAR-008`); Phase 1 applies no normalization.
  `#include` replacement/newlines (`CHAR-006`) are Phase 2 assembly concerns.
- Char counting operates on the exact flat bytes Phase 2 feeds in; no
  normalization.

## 6. `picolsp tokens` CLI (Phase 1 flat baseline)

- **Phase 1 baseline:** flat PICO-8 code text only. `.p8`, `.p8.png`,
  `.p8.rom` arguments were rejected with a clear error until cart-aware
  counting arrived in Phase 2. **Phase 2 extension (implemented):** per
  [PHASE_2.md](PHASE_2.md) §8.2, text `.p8` carts are accepted (assembled
  totals/breakdown plus include/structural diagnostics), binary carts are
  still rejected, flat entries keep this Phase 1 schema unchanged, cart JSON
  entries add optional `breakdown`/`diagnostics`, and exit code 1 also covers
  included Error-severity diagnostics. `picolsp check` is implemented per
  PHASE_2 §8.3 (replacing the Phase 1 placeholder).
- Usage: `picolsp tokens [--json] <path...>`; `-` reads a single flat code
  stream from stdin (human output labels it `-`). Multiple paths allowed;
  Phase 1 flat files are independent flat units (Phase 2 adds cart/include
  aggregation for `.p8` roots).
- Human output (one line per input file):
  `<path>: <tokens> tokens, <chars> chars`
  followed by a final `total: <tokens> tokens, <chars> chars` line only when
  more than one path is given.
- `--json` output (schema v1):
  ```json
  {
    "schemaVersion": 1,
    "files": [
      {"path": "a.lua", "tokens": 123, "chars": 456}
    ],
    "total": {"tokens": 123, "chars": 456}
  }
  ```
  On per-file read failure in JSON mode: include `"error": "message"` for that
  entry and exit non-zero after processing others.
- Exit codes (Phase 1 flat baseline): 0 when all inputs processed; 1 on
  I/O/usage errors. Phase 2 adds exit 1 for included Error-severity
  diagnostics on cart entries; limit warnings/errors remain diagnostics.
- `picolsp check` was a reserved placeholder in Phase 1 and is implemented
  in Phase 2 (§8.3).

## 7. Fixtures, tests, fuzzing, benchmarks

### 7.1 Flat-code fixtures (Phase 1)

- `testdata/counting/<slug>/` and `testdata/parser/<slug>/` use flat code entry
  `main.lua` plus Phase 0 `meta.json`. (Cart fixtures with `main.p8` tabs/
  includes belong to Phase 2; Phase 1 raw quirks probes under
  `testdata/quirks/` use minimal `main.p8` carts for loader/identifier
  behavior with captured `INFO`.)
- **Oracle counts:** expected `tokens`/`chars` in `meta.json` are recorded from
  real PICO-8 0.2.7 `INFO` by placing the identical `main.lua` text into a
  capture cart (e.g. a `.p8` whose `__lua__` contains the exact text, or
  `#include main.lua` if newline semantics are verified) and capturing `INFO`
  verbatim. Document the capture method in `notes`; store the capture cart as
  `capture.p8` in the fixture directory. `TestCountingFixtures` requires
  `capture.p8` and verifies its bytes match the fixed header plus the exact
  `main.lua` text and one final newline.
- **Parser acceptance fixtures:** `expected.syntaxErrors: 0` in `meta.json`
  (new optional integer field added to the Phase 0 manifest schema, alongside
  other category-specific expectations). Invalid/recovery cases live in
  table-driven Go tests and optional golden files
  `diagnostics.golden.json` containing an array of
  `{code, severity, spanStart, spanEnd}` (byte offsets; messages not golden to
  avoid brittle wording).
- **Synthetic fixtures** are original MIT-licensed work; third-party flat code
  requires permissive license + provenance per Phase 0 rules. PICO-8 bundled
  demos/unlicensed carts are never committed.
- **Corpus selection:** cover each counting rule, numeric/operator form,
  shorthand boundary, recovery pattern, and error case. A small curated set of
  permissively licensed real flat `.lua` PICO-8 sources may be added when
  available.
- **Optional external corpus runner:** env-var-gated test
  (`PICOLSP_EXTERNAL_CORPUS=/path/to/dir`) that scans flat `.lua` files
  recursively; runs lexer/parser/counters, reports panics/parse failures with
  file/offset; never runs in CI by default. `.p8` external cart support is
  added in Phase 2 with the cart model.

### 7.2 Tests, fuzzing, benchmarks

- **Unit tests:** lexer tokenization/trivia coverage for every construct and
  invalid bytes; lossless invariant (tokens cover source exactly); parser
  precedence/associativity, shorthand line rules, CST shapes/accessors,
  recovery progress/diagnostic cascade rules; counting rule-table cases;
  CLI output/exit codes.
- **Golden tests:** all `testdata/counting` counts match manifests; all
  `testdata/parser` fixtures parse with expected diagnostics; fixture slugs
  are validated as lowercase kebab-case; raw quirk cart bytes and metadata are
  validated against exact expected bytes; counting `capture.p8` carts must
  match `main.lua` plus one final newline; the lexical fixture's raw 0xFF byte
  is asserted; quirk probe fixture answers feed the rule tables. Parser tests
  also assert every significant token appears exactly once in CST node parts,
  cover goto function scopes, deferred shorthand `elseif`/line-boundary rules,
  deep-nesting safety, and concurrent front-end calls. Lexer tests cover
  unfinished strings at newline/CR/EOF, escaped newlines, malformed `\x`, and
  invalid escapes.
- **Fuzz targets:** `FuzzLexer`, `FuzzParser`, `FuzzCountTokens`,
  `FuzzCountChars` seeded from fixtures; invariants: no panics/timeouts, lossless
  token coverage, parser covers full span, always progresses, counts defined
  and non-negative for arbitrary bytes; `FuzzCountChars` compares against a
  reference glyph decoder and ASCII length identity (including truncated
  P8SCII prefixes). CI smoke runs are Phase 8.
- **Benchmarks:** synthetically generated max-size flat inputs (≥65k chars /
  ~8k tokens) for lex, parse, token count, char count; baseline numbers
  recorded via `go test -bench` and compared manually/Phase 8 CI.

## 8. Exit criteria (Phase 1 verification)

Phase 1 is complete when:

1. `lexer`, `parser`, `counting` APIs satisfy §2 invariants with unit tests;
   `Picolsp tokens` CLI matches §6.
2. All committed `counting/` fixtures match expected `tokens`/`chars` from
   real PICO-8 `INFO` (with provenance and raw info), including probe-verified
   cases for every counting rule required by the exit criteria.
3. Valid `parser/` fixtures parse with zero `syntax-error` diagnostics; invalid
   fixtures/recovery tests match diagnostics golden and show no panics,
   progress, and cascade control.
4. Fuzz targets run clean in local/fuzz smoke runs; benchmarks recorded.
5. Rules marked `[PROBE: ...]` that affect Phase 1 exit criteria have recorded
   results in `quirks.md` and updated `dialect.md`/`counting.md`; other
   unresolved probes are listed as not blocking exit and tracked for later.

## 9. Probe updates and spec maintenance

- Quirk IDs map to implementation data tables:
  - `ID-*` → identifier/keyword case normalization & character classes
  - `NUM-*` → numeric literal forms and adjacency
  - `SYN-*` → grammar productions, shorthand rules, accept/reject diagnostics
  - `TOK-*` → token-counting weight/folding table
  - `CHAR-*` → character counting rules
  - `INC-*`, `CART-*` → Phase 2 (outside front end; raw `#include` text is not
    special here)
- A probe PR/commit updates together: `quirks.md` row, relevant spec
  (`dialect.md` / `counting.md`), fixture `meta.json`, rule table, and tests.
- Provisional defaults are allowed in code only when represented as explicit
  data/constants tagged with the probe ID and backed by a fixture; they must
  not be baked into parser control flow in a way that makes a probe outcome
  require a rewrite.

## 10. Out of scope for Phase 1

- `.p8` cart model, `__lua__`/`-->8` tab assembly, `#include` resolution,
  source maps, LSP position conversion (Phase 2).
- LSP server/foundation, diagnostics publication, budget UX (Phase 2).
- API catalog, completion/hover/signature/definition/document symbols
  (Phase 3).
- LuaCATS parsing/type checking/meta files (Phase 4).
- Workspace index/refactoring (Phase 5), semantic tokens/formatting/inlay
  hints/folding/code actions (Phase 6), plugins (Phase 7), release tooling
  (Phase 8).
- Compressed-size calculation, `.p8.png`/`.p8.rom` decoding, runtime/emulation.

## 11. Implementation record (2026-12-19)

- **Packages:** `internal/source` (flat `Span`, line index, diagnostic
  types), `internal/lexer` (`Lex([]byte) Result` with full lossless token
  stream and diagnostics), `internal/parser` (`Parse([]byte) *Tree` with
  `Source`, `Tokens`, `Root`, `Diagnostics`, `Lines`, CST traversal/offset
  helpers, error recovery, goto/label scope validation), `internal/counting`
  (`CountTokens([]lexer.Token) TokenCount` with `.Total`/`.Contributions`,
  `CountChars([]byte) int`, `CountCharsRange`, limits), and
  `cmd/picolsp tokens [--json] <path...>` (Phase 1 baseline: flat
  files/stdin; `.p8`/binary carts rejected with the Phase 2 message;
  `.p8`/`.p8.rom`/`.p8.png` suffix detection; per-file errors in JSON mode;
  totals line for >1 path; exit codes 0/1 — additively extended in Phase 2
  per §6/PHASE_2 §8.2).
- **Probe results:** Phase 1 rows `CHAR-002`..`CHAR-008`, `TOK-001`..
  `TOK-010`, `ID-001`..`ID-004`, `NUM-001`..`NUM-004`, `SYN-001`..`SYN-008`
  recorded in [quirks.md](quirks.md) and reflected in
  [dialect.md](dialect.md)/[counting.md](counting.md). Additional headless
  probes pinned shorthand `elseif` chains, logical-line behavior across long
  comments/strings, nested `?` expressions, strict shorthand line limits,
  top-level EOF truncation (`local`, trailing `.`, trailing target comma), and
  nesting-depth recovery. `CHAR-006` and the `INC-*`/`CART-*` rows were
  later resolved in Phase 2 include assembly.
- **Fixtures:** counting oracle captures under `testdata/counting/`
  (`operators` 413 tokens/1161 chars, `unicode` 5/82, `unicode-glyphs` 0/163,
  `whitespace` 8/116, `trailing-whitespace` 6/18, `invalid-bytes` 3/21,
  `incomplete` 3/6, `incomplete-long-string` 3/7, `incomplete-long-comment`
  0/7, `malformed-numbers` 14/23, `token-edge` 230/506); parser acceptance
  fixtures under `testdata/parser/` (`shorthand`, `operators`, `declarations`,
  `lexical`, `local-eof`, `eof-field-dot`, `eof-target-comma`,
  `eof-target-field` with `expected.syntaxErrors: 0`); rejection/recovery
  golden fixtures `testdata/parser/recovery/`, `testdata/parser/rejected/`
  (96 diagnostics), and `testdata/parser/rejected-colon/` with
  `diagnostics.golden.json`; raw loader/identifier probe fixtures under
  `testdata/quirks/` (`loader-crlf`,
  `loader-bare-cr`, `loader-trailing-newline`, `loader-nul`, `id-case`) with
  exact-byte checks and `testdata/** -text -whitespace` protection.
- **Verification:** `mise run check` and `mise run cross` pass; fuzz targets
  (seeded from committed fixtures plus snippets) completed 3s local smoke runs
  cleanly for `FuzzLexer`, `FuzzParser`, `FuzzCountTokens`, and
  `FuzzCountChars`; `TestConcurrentFrontEndCalls` exercises concurrent
  Lex/Parse/Count calls under `-race`; `TestParseDeepNestingDoesNotPanic`
  exercises 100k nested parens; optional external corpus runner is
  `PICOLSP_EXTERNAL_CORPUS=/path go test ./internal/parser -run
  TestExternalCorpus` (runs lexer/parser/counters with panic reporting and
  fails on an empty corpus).
- **Benchmarks recorded locally (Go 1.27.5, linux/amd64, AMD Ryzen 7 7840U;
  max-size synthetic input ~69.6k chars, 8000 tokens):**
  - lexer: `BenchmarkLexMaxSize-16` ~1.06 ms/op, ~66 MB/s
  - counting: `BenchmarkCountMaxSize/Tokens-16` ~74 µs/op, ~947 MB/s (source
    bytes); `Chars-16` ~31 µs/op, ~2218 MB/s
  - parser: `BenchmarkParseMaxSize-16` ~2.11 ms/op, ~33 MB/s
  - Compare manually or in Phase 8 CI; no CI benchmark gate in Phase 1.
