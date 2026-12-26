# PICO-8 Lua Dialect Specification

**Status:** Stable (Phase 1 verified against PICO-8 0.2.7 probes and fixtures)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_1.md](PHASE_1.md),
[counting.md](counting.md), [quirks.md](quirks.md)

## Scope

Defines the source language accepted by the Phase 1 lexer/parser for a flat
PICO-8 code buffer (target PICO-8 0.2.7 only). It does not cover `.p8`
sections, `#include` expansion, or tab assembly (see
[cart-format.md](cart-format.md)); those happen before lexing. Normative rules
below are pinned by the Phase 1 probe results in [quirks.md](quirks.md),
`testdata/parser/`, and `testdata/counting/`.

## Sources

- PICO-8 0.2.7 manual — Lua Syntax Primer, PICO-8 Program Structure,
  Additional Lua Features, API Reference (memory operators):
  <https://www.lexaloffle.com/dl/docs/pico-8_manual.html>
- PICO-8 0.2.6 release notes — "Preprocessor Removal" (no regex preprocessor
  since 0.2.6; code runs through modified Lua 5.2 via z8lua; `do` allowed in
  place of `then`; `?` and number parsing moved into the language):
  <https://www.lexaloffle.com/bbs?tid=140421>
- z8lua (Lua fork implementing the PICO-8 dialect; credited in the manual's
  build credits): <https://github.com/samhocevar/z8lua> (README features list
  and `llex.c` token list).
- PICO-8 0.2.7 desktop oracle probes recorded in [quirks.md](quirks.md)
  (headless `pico8 -x` accept/reject/value tests and GUI `INFO` captures).
- pico8parse version notes (community cross-check only):
  <https://github.com/naclsn/pico8parse>.
- PICO-8 wiki pages for Lua/operators (community cross-check only).

## Normative rules (verified against 0.2.7)

### Basis and preprocessing

- PICO-8 0.2.7 is built on Lua 5.2 with the z8lua fork (manual credits).
  Since PICO-8 0.2.6 there is **no regex preprocessor**: code runs through
  z8lua's modified Lua 5.2 parser directly, including shorthand forms
  (0.2.6 release notes).
- The Phase 1 front end models z8lua's grammar natively; there is no
  preprocessor rewrite pass and no desugaring in the lossless CST. Helpers may
  expose expanded semantics later.
- `#include` lines and `-->8` tab boundaries are handled by Phase 2 source
  assembly, not by this grammar. After assembly, `-->8` marker lines are
  ordinary Lua line comments (`--`); raw `#include` text in a flat unit is
  `#` + identifier.

### Lexical elements

- **Comments:** `--` line comments; `//` C++-style line comments; long
  comments `--[[...]]` / `--[=[...]=]` through arbitrary long-bracket levels.
  `//` is a comment, never floor division (floor division is `\`). A `--` line
  comment whose text starts with `---` (but not `----`) is marked `Doc`;
  all comments remain verbatim trivia.
- **Identifiers:** raw source spelling is preserved; identifiers are
  case-sensitive and mixed/uppercase names are accepted unchanged (`Foo=7`,
  `a=1 A=2` are distinct; `ID-001`/`ID-002`). Bytes `>= 0x80` are accepted in
  identifiers (UTF-8/P8SCII glyphs such as `é`, `π`, `♥` and raw byte `0xFF`
  work; `ID-003`). ASCII `_`, letters, and digits after the first character
  follow standard identifier rules; ASCII symbols such as `$` are not
  identifier characters. The 26 Shift+A..Z P8SCII glyphs are accepted as code
  tokens and are predefined numeric constants in PICO-8 0.2.7 (`ID-005`/
  `ID-006`); the six button glyphs map to button ids 0–5 and other Shift glyph
  values are fixed-point numbers (for example `♥`=20927.5). User assignment
  overrides these globals; PicoLSP's lexer/parser grammar is unchanged.
- **Keywords:** the Lua 5.2 set `and break do else elseif end false for
  function goto if in local nil not or repeat return then true until while`,
  recognized only in lowercase; uppercase/mixed spellings are identifiers or
  syntax errors (`ID-004`).
- **Numeric literals:** decimal integers/fractions, leading/trailing dot
  (`.5`, `1.`), hexadecimal and binary literals with optional fractional part
  and uppercase/lowercase prefixes (`0x11.4000`, `0x.8`, `0b1001.1`, `0b.1`,
  `0X11`, `0B1`). Exponent literals are **not** accepted (`1e-1`, `1e2`,
  `1E2`, `~1e4` fail; `NUM-002`); `1e2` tokenizes as number `1` + identifier
  `e2`. A decimal number immediately followed by an identifier splits
  (`a=1b=2` -> `a=1` then `b=2`); hex consumes valid hex letters
  (`0x11b=2` fails at `=`, `0x11g=2` splits before `g`; `NUM-003`). Malformed
  prefixes/tokens (`0x`, `0x.`, `0b`, `0b2`, `1..2`) are lexical errors with
  byte-preserving error tokens. Unary `-`/`~` are always separate lexer tokens
  (`NUM-001`, `NUM-004`).
- **String literals:** short single/double-quoted strings and long strings
  `[[...]]`/`[=[...]=]` at arbitrary levels. Backslash escapes preserve raw
  bytes and accept Lua 5.2 escapes (`\a \b \f \n \r \t \v \\ \" \' \xXX
  \ddd \z` and escaped newlines) plus P8SCII escapes (`\* \+ \- \| \# \^`,
  including decimal control codes such as `\014`/`\015`). Invalid escapes
  (for example `\q`, `\u{...}`, malformed `\x` without two hex digits, and
  decimal escapes above 255) are syntax errors and mark the string token
  invalid. Unterminated short strings stop at a raw newline/CR and long
  strings run to EOF, producing a lexical diagnostic and an error token; a
  backslash immediately before EOF is also an unfinished string.
- **Long brackets:** `[=*[`/`]=*]` levels are recognized for both long
  strings and long comments; mismatched/unterminated forms are lexical
  errors.

### Operators, punctuation, and precedence

- Arithmetic/misc: `+ - * / ^ % \` (`\` floor division), `#` length, `..`
  concat.
- Unary memory reads: `@addr`, `%addr`, `$addr`; `%` is also binary modulo,
  `~` is unary bitwise not and binary xor, `^^` is alternative xor;
  `@`/`$` are unary-only (`1@2`, `1$2` fail; `SYN-007`).
- Bitwise/rotation: `&`, `|`, `^^`, `~`, `<<`, `>>`, `>>>`, `<<>`, `>><`.
- Comparison: `== ~= != < <= > >=`.
- Assignment: `=` (validated variable targets) and single-token compound
  assignments `+= -= *= /= %= \= ^= ..= &= |= ^^= <<= >>= >>>= <<>= >><=`;
  compound operators may span newlines like ordinary Lua whitespace (literal
  sequences `a +=\n2` and `a\n+=2` both set `a=3`, `SYN-008`). There is no
  `~=` compound assignment (that spelling is inequality).
- Punctuation: `( ) [ ] { } , ; : :: . ...`.
- Print shorthand: `?` (dedicated `Question` token; see below).
- Precedence (lowest to highest, verified by probes for power/right-assoc
  cases): `or`; `and`; comparisons; `|`; `~`/`^^`; `&`; shifts/rotates; `..`
  (right-assoc); `+ -`; `* / % \`; unary `not # - ~ @ % $`; `^`
  (right-assoc); postfix call/index/member. `-2^2` evaluates to `-4` and
  `2^3^2` to `512`.

### PICO-8 shorthand syntax

- **Single-line `if` / `while`:** the condition must start with `(`. With no
  `then`/`do` (`if`) or `do` (`while`) on the same logical line, the shorthand
  body is the sequence of statements before the next logical newline token and
  ends there (`SYN-001`). Initial shorthand classification requires the
  condition and first body token to stay on the same physical source line as
  the `if`/`while` keyword: newlines inside long comments or strings in the
  condition or before the first body token invalidate shorthand
  (`if (true --[[c\n]]) a=1`, `if (true) --[[c\n]] a=1`, `if ([[x\ny]]) a=1`,
  `if ("a\\\nb") a=1`, `if --[[c\n]] (true) a=1`, and
  `while (false --[[c\n]]) a=1` are rejected with missing `then`/`do`). Once
  the body has started, its boundary is the next logical newline token
  (`TokenNewline`); newlines inside long comments/strings then do not end the
  body (for example `if (false) a=1 --[[c\n]] printh("INSIDE")\nprinth("AFTER")`
  keeps `printh("INSIDE")` in the body, while `?1 --[[c\n]] ?2` is rejected as
  an unclosed `?`). Nested compound constructs started in a shorthand body,
  closing delimiters, member/header names, and expression continuations must
  stay on that logical line; multiline nested `do`/`if`/`while`/`for`/
  `repeat`/`function` constructs and next-line `)`, `]`, `}`, `.name`, `:name`,
  local/goto/label/function names are rejected. Shorthand classification also
  requires a same-line token after the condition and no further `(` token
  after the initial balanced parenthesized condition group:
  `if (true) and false a=1`, `if ((true) and false) a=1`,
  `if (true) and t[1] a=1`, and `if (true) and f"x" a=1` are accepted
  shorthand, whereas `if (true) and (false) a=1`,
  `while (false) and (true) a=1`, `if (1) + (1) a=1`,
  `if (true) and f() ...`, `if (true) and (1)+1 a=1`, and
  `if (true) and function() end ...` require `then`/`do` and are rejected
  without them. A `(` token immediately after the parsed condition is not a
  shorthand body start (`if (true) and {} (f)()` is rejected). Shorthand `if`
  supports same-line `elseif condition then/do body` clauses (repeated) and a
  trailing same-line `else body`; `elseif` requires `then` or `do` (no
  shorthand parenthesized-condition form and no trailing `end` for the chain).
  A next-line `elseif`/`else` does not attach to a shorthand `if` (it attaches
  to an enclosing standard `if` or is an error at top level); a same-line
  `else` attaches to the shorthand `if`. `do` is accepted in place of `then`
  in standard `if`, and `do`/`end` remain standard forms for `if`/`while`
  (`SYN-002`). A shorthand body ending in `return` ends at the logical line
  (`if (true) return 1\nb=2` is accepted); a trailing comma in `return 1,` is
  rejected without consuming the next line.
- **Empty shorthand bodies:** `if (cond);` and `while (cond);` (optional
  spaces before `;`) are accepted, as are empty bodies before a same-line
  `elseif`/`else` clause or enclosing block delimiter (`if (false) else a=1`,
  `if (false) else`, `if (false) elseif true then a=2`, `do if (true) end`,
  `do while (false) end`). Colon `:` separators (`if (true):`), a bare
  newline/EOF immediately after the condition (`if (true)` at EOF or
  `if (true)\na=1`), and a top-level unmatched `if (true) end` are rejected
  (`SYN-004`).
- **Compound assignments:** statement shorthand `a op= expr` with a single
  operator token; whitespace/newlines around the operator are accepted.
- **`?` print shorthand:** at statement or expression position, `?` consumes
  the remainder of its line as an optional comma-separated expression list
  (`?` alone is accepted) and must be the last construct on the line
  (`SYN-003`). It may follow statements or a shorthand `if` on the same line
  (`if (true) a=1 ?2`), may appear after `=` (`x=?1`, `x=?1,2`,
  `local x=?1`), and nested `?` is accepted where an expression is expected
  (`??1`, `? ?1`, `?1,?2`, `?1 + ?2`, `x=??1`, `if (true) ??1`). `f(?1)`,
  `t={?1}`, `function f() return ?1 end` with a same-line terminator,
  `?1 ?2`, `?1;?2`, `?1 a=1`, `?1 x=2`, `do ?1 end`, a trailing comma (`?1,`,
  `?1,2,`, `x=?1,`), and `?` continuing across a long-comment logical line
  (`?1 --[[c\n]] ?2`) are syntax errors.
- **Labels and `goto`:** `::name::` and `goto name` are accepted (forward and
  backward jumps), including inside function bodies; undefined labels, duplicate
  labels in one block, and jumps into the scope of a local declaration are
  syntax errors (`SYN-005`). The Lua 5.2 end-of-block label exception applies
  to non-chunk `do`/function/loop blocks, but not to a `repeat` body's trailing
  label before `until`, because repeat-body locals remain in scope through the
  `until` expression. A trailing label in a shorthand `if`/`while` body nested
  directly in a `repeat` body is likewise not exempt when `until` follows on
  the same logical line; a newline before `until` leaves it as an ordinary
  shorthand-body end-of-block label.
- **Call sugar:** string-call, table-call, and method-call sugar (`f"x"`,
  `f{...}`, `t:m"x"`) follow Lua 5.2 conventions (`SYN-006`).

### Standard Lua 5.2 constructs

Chunks/blocks; local/global assignments with validated lvalue targets
(multiple targets/values); function declarations/expressions, `local function`,
methods (`function t:m()`), varargs and parameters; calls including method
calls and string/table call sugar on prefix expressions only; table
constructors (list/record/mixed and trailing separators); indexing/dot access;
standard `if`/`elseif`/`else`/`end`; `while`/`do`/`end`; numeric and generic
`for`; `repeat`/`until`; `do` blocks; `return` (must be last statement of its
block with optional single `;`; direct chunk-level `return` is rejected by
PICO-8 0.2.7); `break` (only inside loops; loop context does not cross nested
functions); `goto`/labels (rules above); parenthesized expressions; literals;
unary/binary expressions.

Postfix call/index/member suffixes apply only to prefix expressions
(`Name`, `(expr)`, calls, index/field). A non-prefix expression such as a
number, string, table, or function literal ends before a suffix token, so
`a=1 (f)()` and `a=1\n(f)()` parse as an assignment followed by a parenthesized
call statement, and `x={}\n(f)()` is likewise two statements; when the token
cannot start a valid statement or expression (`a=1(2)`, `a={}.x`, etc.) it is
rejected. `(1)[1]` and `(function() end)()` remain valid via parentheses.
`...` is accepted at chunk top level and inside a function whose parameter
list includes `...`; a nested non-vararg function rejects `...`. PICO-8 0.2.7
accepts a bare `local` or trailing comma (`local a,`, optionally followed by a
comment) at top-level EOF without a syntax error (the quirk does not apply
inside shorthand bodies such as `if (true) local` or `if (true) local a,`);
other missing local names (for example `local a, = 1` or `do local a, end`)
are rejected. At top-level EOF PICO-8 also accepts truncated field access
ending in `.` in standalone statement expressions and assignment target lists
(`a.`, `a.b.`, `a[1].`, `f().`, `(a).`, `a,b.`, `a,b.c.`, `a[1],b.`, `a,b().`,
`a,(b).`) and assignment target lists ending in a trailing comma (`a,`,
`a,b,`, `a.b,c,`, `a[1],b,`) without syntax diagnostics; the parser preserves
these as recovery nodes without diagnostics. The EOF-dot quirk does not apply
inside larger expressions (`x=a.`, `local x=a.`, `a+=b.`, `x=1+a.`,
`local a,b=a.`, `repeat a=1 until a.` are rejected).
The CST preserves original tokens and syntax with no desugaring; shorthand
nodes (`ShorthandIfStmt`, `ShorthandWhileStmt`, `PrintShorthandStmt`,
`CompoundAssignStmt`) record their original tokens.

## Examples

```lua
-- comments: -- line, // line, --[[ long ]]
local total = add(1, 2)      -- locals/variables are one token each
if (total != 4) total += 1   -- single-line if + compound assignment
? "total="..total            -- print shorthand (last on line)
x = @0x4300                  -- unary peek operator
y = 0b1010.1                 -- binary literal with fractional part
if (true) a = 1 else a = 2   -- same-line shorthand else
while (false);               -- empty shorthand body
::again::                    -- labels/goto accepted (no jump into local)
```

## Edge cases and quirks

- Identifier/case/glyph behavior: `ID-001`..`ID-006` (verified; see
  [quirks.md](quirks.md)).
- Numeric literal forms/exponents/adjacent identifiers: `NUM-001`..`NUM-004`
  (verified).
- Shorthand line boundaries/condition classification, `do`/`then`, `?`
  placement/arguments/trailing comma, empty bodies before same-line
  else/delimiters, labels/goto (including repeat-body exception), call sugar,
  operator roles, compound newlines: `SYN-001`..`SYN-008` (verified).
- Vararg context, top-level EOF quirks (`local`, trailing field dot, trailing
  target comma), postfix/non-prefix statement boundaries, shorthand `elseif`
  chains, nested `?` expressions, long-comment logical lines, deep-nesting
  safety, and missing-terminator recovery are additionally pinned by parser
  fixtures (`declarations`, `rejected`, `local-eof`, `eof-field-dot`,
  `eof-target-comma`, `eof-target-field`, `shorthand`) and parser tests.
- P8SCII escapes and string termination are verified by lexer/parser tests and
  `testdata/parser/operators/`. `#include` and `-->8` semantics remain Phase 2
  concerns ([cart-format.md](cart-format.md), `INC-*`, `CART-*`).
- PICO-8 `.p8` loader/editor quirks (CRLF normalization, final newline,
  NUL truncation) are recorded under `CHAR-*` in [quirks.md](quirks.md); the
  Phase 1 lexer preserves raw bytes exactly.

## Oracle evidence and fixtures

- Phase 0 oracle fixture:
  [`testdata/includes/basic/`](../../testdata/includes/basic/) (comments, tab
  marker, include, shorthand `if`, `!=`, compound assignment, `?`; captured
  from PICO-8 0.2.7 — see its `meta.json`).
- Phase 1 parser acceptance fixtures:
  [`testdata/parser/shorthand/`](../../testdata/parser/shorthand/),
  [`testdata/parser/operators/`](../../testdata/parser/operators/),
  [`testdata/parser/declarations/`](../../testdata/parser/declarations/),
  [`testdata/parser/lexical/`](../../testdata/parser/lexical/),
  [`testdata/parser/local-eof/`](../../testdata/parser/local-eof/),
  [`testdata/parser/eof-field-dot/`](../../testdata/parser/eof-field-dot/),
  [`testdata/parser/eof-target-comma/`](../../testdata/parser/eof-target-comma/),
  and [`testdata/parser/eof-target-field/`](../../testdata/parser/eof-target-field/)
  (`expected.syntaxErrors: 0`).
- Recovery/rejection golden fixtures:
  [`testdata/parser/recovery/`](../../testdata/parser/recovery/),
  [`testdata/parser/rejected/`](../../testdata/parser/rejected/), and
  [`testdata/parser/rejected-colon/`](../../testdata/parser/rejected-colon/)
  (`diagnostics.golden.json`).
- Raw probe fixtures:
  [`testdata/quirks/loader-crlf/`](../../testdata/quirks/loader-crlf/),
  [`testdata/quirks/loader-bare-cr/`](../../testdata/quirks/loader-bare-cr/),
  [`testdata/quirks/loader-trailing-newline/`](../../testdata/quirks/loader-trailing-newline/),
  [`testdata/quirks/loader-nul/`](../../testdata/quirks/loader-nul/), and
  [`testdata/quirks/id-case/`](../../testdata/quirks/id-case/).
- Counting fixtures with real PICO-8 `INFO` captures:
  [`testdata/counting/operators/`](../../testdata/counting/operators/),
  [`testdata/counting/unicode/`](../../testdata/counting/unicode/),
  [`testdata/counting/whitespace/`](../../testdata/counting/whitespace/),
  [`testdata/counting/trailing-whitespace/`](../../testdata/counting/trailing-whitespace/),
  [`testdata/counting/invalid-bytes/`](../../testdata/counting/invalid-bytes/),
  [`testdata/counting/incomplete/`](../../testdata/counting/incomplete/),
  [`testdata/counting/incomplete-long-string/`](../../testdata/counting/incomplete-long-string/),
  [`testdata/counting/incomplete-long-comment/`](../../testdata/counting/incomplete-long-comment/),
  [`testdata/counting/malformed-numbers/`](../../testdata/counting/malformed-numbers/),
  [`testdata/counting/unicode-glyphs/`](../../testdata/counting/unicode-glyphs/).

## Open unknowns / probe tasks

Phase 1 rows `CHAR-002`..`CHAR-008`, `TOK-001`..`TOK-010`, `ID-001`..`ID-004`,
`NUM-001`..`NUM-004`, `SYN-001`..`SYN-008` are verified; `CHAR-006` and the
`INC-*`/`CART-*` rows were verified in Phase 2 (see
[quirks.md](quirks.md)).

## Change log

- 2026-12-18: Initial Phase 0 draft from manual, 0.2.6 release notes, z8lua
  references, and pico8parse cross-checks.
- 2026-12-19: Phase 1 normative verification against PICO-8 0.2.7 probes;
  recorded identifier/numeric/shorthand/goto/operator results and fixtures;
  `CHAR-006` and `INC-*`/`CART-*` were resolved in Phase 2.
- 2026-12-19: Review-driven probe refinements recorded for shorthand condition
  classification, empty shorthand bodies before same-line delimiters/else,
  trailing-comma `?`, repeat-body goto labels, local EOF trailing comma,
  vararg function contexts, postfix statement boundaries, malformed numeric
  counting, binary sign contexts, shorthand `elseif`/logical-line/EOF quirks,
  full P8SCII glyph oracle coverage, and unterminated long strings; fixture
  paths normalized to kebab-case.
