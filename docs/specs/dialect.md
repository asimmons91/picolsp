# PICO-8 Lua Dialect Specification

**Status:** Draft (Phase 0 foundational draft; probe-gated rules linked to
[quirks.md](quirks.md))
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_1.md](PHASE_1.md),
[counting.md](counting.md), [quirks.md](quirks.md)

## Scope

Defines the source language accepted by the Phase 1 lexer/parser for a flat
PICO-8 code buffer (target PICO-8 0.2.7 only). It does not cover `.p8`
sections, `#include` expansion, or tab assembly (see
[cart-format.md](cart-format.md)); those happen before lexing. Normative
completion happens in Phase 1; this draft records known rules, sources, and
open probes.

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
  and `llex.c` token list)
- pico8parse version notes (community cross-check only):
  <https://github.com/naclsn/pico8parse>
- PICO-8 wiki pages for Lua/operators (community cross-check only)

## Normative rules (known / provisional)

### Basis and preprocessing

- PICO-8 0.2.7 is built on Lua 5.2 with the z8lua fork (manual credits).
  Since PICO-8 0.2.6 there is **no regex preprocessor**: code runs through
  z8lua's modified Lua 5.2 parser directly, including shorthand forms
  (0.2.6 release notes).
- The Phase 1 front end models z8lua's grammar natively; there is no
  preprocessor rewrite pass and no desugaring in the lossless CST.
- `#include` lines and `-->8` tab boundaries are handled by Phase 2 source
  assembly, not by this grammar. After assembly, `-->8` marker lines are
  ordinary Lua line comments (`--`).

### Lexical elements

- **Comments:** `--` line comments, long comments `--[[...]]` /
  `--[=[...]=]` (Lua long-bracket levels), and C++-style `//` line comments
  (z8lua README/lexer). Doc comments are line comments beginning with `---`.
  `//` is a comment, not floor division (floor division is `\`).
- **Identifiers:** raw source spelling is preserved by lexer/CST. Manual
  notes PICO-8 displays uppercase glyphs and recommends lowercase names in
  external `.p8`/`.lua` files; uppercase input is lowercased when PICO-8
  saves a `.p8`. Exact identifier normalization, case sensitivity, glyph
  identifier characters, and keyword case are open probes
  (`ID-001`..`ID-004`). Provisional lexer class follows z8lua's character
  classes; do not assume ASCII-only or case-insensitive until verified.
- **Keywords (Lua 5.2):** `and break do else elseif end false for function
  goto if in local nil not or repeat return then true until while`.
- **Numeric literals:** decimal integers/fractions; hexadecimal literals with
  optional fractional part (`0x11.4000`, manual); binary literals with
  optional fractional part (`0b1001001.10010`, z8lua README). Exponent
  literals (e.g. `1e-1`) are treated as unsupported provisionally
  (pico8parse `noExponentLiteral`) but conflict with a community wiki example
  (`~1e4`); open probe `NUM-002`. Number immediately followed by identifier
  (`a=1b=2`) is allowed per 0.2.6 changelog; verify `NUM-003`. Signs are
  separate unary tokens in the lexer (counting folds them; see counting.md).
- **String literals:** short single/double-quoted strings, long strings
  `[[...]]`/`[=[...]=]` (Lua 5.2). PICO-8 adds P8SCII escape sequences for
  glyph/control codes (`\*`, `\+`, `\-`, `\|`, `\#`, `\^`, `\a`, `\v`, `\f`,
  etc.; manual Appendix A / pico8parse cross-check). String contents are
  preserved verbatim in the lexer; escape validity rules are finalized in
  Phase 1.

### Operators and punctuation

- Arithmetic/misc: `+ - * / ^ % \` (`\` floor division per z8lua/community
  operator table), `#` length, `..` concat.
- Unary memory reads (manual API Memory section): `@addr` = `peek(addr)`,
  `%addr` = `peek2(addr)`, `$addr` = `peek4(addr)`. `%` is also binary modulo;
  `~` is unary bitwise not and binary xor (with `^^` alternative xor; z8lua
  lexer lists both). `@`/`$` are unary-only.
- Bitwise/rotation: `&`, `|`, `^^`, `~`, `<<`, `>>`, `>>>`, `<<>`, `>><`
  (z8lua `llex.c` token list; PICO-8 manual/operator reference). Unary `~`.
- Comparison: `== ~= != < <= > >=` (`!=` C-style alias per manual; z8lua).
- Assignment: `=` and compound assignments (`+= -= *= /= %= \= ^= ..= &=
  |= ^^= <<= >>= >>>= <<>= >><=`; z8lua token list; manual says append `=` to
  any binary operator). No `~=` compound assignment (that spelling is
  inequality).
- Punctuation: `( ) [ ] { } , ; : :: . ...`.
- Print shorthand: `?` (token; semantics below).
- Provisional precedence (lowest to highest) from the PICO-8 Lua reference:
  `or`; `and`; comparisons; `|`; `~`/`^^`; `&`; shifts/rotates; `..`
  (right-assoc); `+ -`; `* / % \`; unary `not # - ~ @ % $`; `^` (right-assoc);
  postfix call/index/member. Verify against z8lua `lparser.c`/manual in
  Phase 1 and encode precedence tests.

### PICO-8 shorthand syntax

- **Single-line `if` / `while`** (manual PICO-8 Shorthand; pico8parse notes):
  `if (cond) stmt...` and `while (cond) stmt...` without `then`/`end` or
  `do`/`end`; parentheses around the condition are required. Constructs are
  line-bounded; a later-line `else` belongs to an enclosing standard `if`
  (community tool description; verify `SYN-001`). Since 0.2.6, `do` is
  allowed in place of `then` in `if` statements (`SYN-002`).
- **Compound assignments** are statement shorthand on one logical line
  (`a += 2`; manual); no newline inside the statement shorthand.
- **`?` print shorthand:** `? expr` at statement/line position (manual
  examples `?0x11`, `?"hello"`). Since 0.2.3 `?` may follow a shorthand
  statement on the same line when last on the line; multiple/other placements
  are probes (`SYN-003`).
- **Empty shorthand bodies:** pico8parse notes allow empty shorthand
  `if`/`while` forms (0.2.3), exact separator rule to verify (`SYN-004`).
- `goto`/labels, table-call syntax (`f"x"`, `f{...}`) follow Lua 5.2
  provisionally (`SYN-005`, `SYN-006`).

## Examples

```lua
-- comments: -- line, // line, --[[ long ]]
local total = add(1, 2)      -- locals/variables are one token each
if (total != 4) total += 1   -- single-line if + compound assignment
? "total="..total            -- print shorthand
x = @0x4300                  -- unary peek operator
y = 0b1010.1                 -- binary literal with fractional part
```

## Edge cases and quirks

- Identifier/case/glyph behavior: `ID-001`..`ID-004`.
- Numeric literal forms/exponents/adjacent identifiers: `NUM-001`..`NUM-004`.
- Shorthand line boundaries, `do`/`then`, `?` placement, empty bodies,
  labels/goto, call sugar, operator roles: `SYN-001`..`SYN-007`.
- P8SCII escapes and string termination details are finalized with Phase 1
  fixtures; `#include` and `-->8` semantics live in
  [cart-format.md](cart-format.md) (`INC-*`, `CART-*`).

## Oracle evidence and fixtures

- Phase 0 oracle fixture:
  [`testdata/counting/basic/`](../../testdata/counting/basic/) (comments,
  tab marker, include, shorthand `if`, `!=`, compound assignment, `?`;
  captured from PICO-8 0.2.7 — see its `meta.json`).
- Probe fixtures for open rows are added as investigations proceed under
  `testdata/parser/`, `testdata/counting/`, `testdata/carts/`, or
  `testdata/includes/`.

## Open unknowns / probe tasks

See [quirks.md](quirks.md) rows `ID-001`..`ID-004`, `NUM-001`..`NUM-004`,
`SYN-001`..`SYN-007` (plus `INC-*`/`CART-*` for boundary rules owned by
cart-format.md). Phase 1 must resolve every row needed for its exit criteria.

## Change log

- 2026-12-18: Initial Phase 0 draft from manual, 0.2.6 release notes, z8lua
  references, and pico8parse cross-checks.
