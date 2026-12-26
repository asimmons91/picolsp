# PICO-8 Token and Character Counting Specification

**Status:** Stable (Phase 1 verified against PICO-8 0.2.7 probes and fixtures)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_1.md](PHASE_1.md),
[PHASE_2.md](PHASE_2.md), [dialect.md](dialect.md), [quirks.md](quirks.md)

## Scope

Exact token and character counting for the assembled flat PICO-8 program (all
tabs concatenated and `#include`s expanded). Counts must match PICO-8 `INFO`
output for PICO-8 0.2.7. Counting works on incomplete code and is independent
of parse success. Phase 1 rules below are verified by probe results in
[quirks.md](quirks.md) and oracle fixtures under `testdata/counting/`.

## Sources

- PICO-8 0.2.7 manual — Code Editor / Code Limits: token display/max 8192;
  "Each token is a word (e.g. variable name) or operator. Pairs of brackets,
  and strings each count as 1 token. commas, periods, LOCALs, semi-colons,
  ENDs, and comments are not counted." Right-click toggles character count
  and compressed size.
- PICO-8 manual — `INFO()`: prints code size, tokens, compressed size; save
  restrictions for `.p8.png`/`.rom` mention compressed size < 15360 bytes.
- PICO-8 0.2.1b / 0.2.0 changelogs: negative numbers with `-` count as a
  single token; fix for inconsistent token counting of negative/bnot'ed
  numbers; locals and semicolons not counted; pairs of brackets/block
  delimiters count as one token.
- PICO-8 wiki "Tokens" (community cross-check): literal values, variables,
  operators, opening brackets, keywords except `end`/`local`; free `, ; . : ::`,
  closing brackets, `local`, `end`, unary `-`/`~` on numeric literal.
- PICO-8 wiki "Info" example (community cross-check): `tokens: N / 8192`,
  `chars: N / 65535`, `compressed: N / 15616` (format reference only).
- z8lua lexer/parser (reference for syntax tokens; not the counting oracle).
- PICO-8 0.2.7 desktop oracle captures of `testdata/counting/*` fixtures and
  the Phase 1 probe results recorded in [quirks.md](quirks.md).

## Normative rules (verified against 0.2.7)

### Token counting

Count over the lexer token stream of the flat program (not AST nodes):

- **Count 1 each:** identifiers; numeric/string literals (short or long,
  any length, = 1); keywords except `local`/`end`; operators and delimiters
  except the free items below; opening brackets `( [ {` (a bracket pair
  counts as one token, the opening bracket); `?` print shorthand; `...`;
  error tokens (including unterminated string/number tokens).
- **Count 0:** comments (`--`, `//`, long comments), whitespace/newlines,
  `local`, `end`, commas `,`, semicolons `;`, periods `.`, colons `:` / `::`,
  closing brackets `) ] }`. `local` and `end` are contextual: immediately
  after `.` or `:` they count 1 (`a.local` = 2, `a:end` = 2, `a:local()` = 3,
  `:local` = 1).
- **Compound assignments:** every compound-assignment operator (`+=`, `-=`,
  `*=`, `/=`, `%=`, `\=`, `^=`, `..=`, `&=`, `|=`, `^^=`, `<<=`, `>>=`,
  `>>>=`, `<<>=`, `>><=`) is one lexer token and counts as **one** token
  (`TOK-006`).
- **Unary sign folding (`TOK-001`/`TOK-002`):** unary `-` and `~` applied to
  a numeric literal fold into the literal token (total 1 token) only when the
  sign is in unary context and is immediately adjacent to the numeric literal
  (no whitespace/comment between sign and number). `a=-3`, `a=~1`, `a=~0x11`,
  `a=~0b1`, `a=-0b11`, `a=2^-2`, `a=1+-2`, `a=~-2`, and `a=-~2` fold;
  `a=- 3`, `a=~ 1`, `a=1+- 2`, and `a=- -2` do not fold the separated sign.
  Folding is contextual in the counting pass, not in the lexer: binary `-`/`~`
  after expression-ending tokens (identifiers, strings, `true`/`false`/`nil`,
  closers `)`/`]`/`}`, `...`, and function-expression `end`) counts 1, so
  `a=x-2`, `a=f()-2`, `a="x"-2`, `a={1}-2`, `a=...-2`, and
  `a=function() end-2` all keep the sign as one token (`TOK-001`, `TOK-002`,
  `TOK-009`). Folding also does not happen at the start of the buffer or after
  `#`, `@`, `$`, `..`, or `in` (`-1` = 2 tokens, `a=#-1` = 5, `a=@-1` = 5,
  `a=$-1` = 5, `a="x"..-2` = 6, `for k in -1 do end` = 6), while signs after
  `%`, `not`, `and`, `or`, `return`, commas, and ordinary operators fold
  (`a=%-1` = 4, `a=not -2` = 4, `a=1 and -2` = 5, `do return -1 end` = 3).
  The `operators` and `token-edge` oracle fixtures cover these folding and
  binary minus/tilde contexts, including binary `~` after identifiers,
  strings, literals, closers, varargs, and function-expression `end` (`413`
  tokens / `1161` chars for `operators`).
- **Bitwise/rotation/floor-division operators (`TOK-009`):** each operator
  counts 1; `\` is floor division, `//` is a comment (0 tokens). For malformed
  directly adjacent sequences where `<<`/`>>` is followed by a two-character
  operator ending in `=` (other than `<=`/`>=`/`==`; e.g. `a>>-=1`, `a>>~=`,
  `a<<+=1`), PICO counts one extra token (`a>>-=1` = 5); whitespace removes
  the extra token (`a>> -=1` = 4), and adjacent `^^=`/`..=`/`<=` forms keep
  their normal counts (`a>>^^=1` = 4, `a<<<=1` = 4; `token-edge` fixture).
- **Strings (`TOK-003`), brackets (`TOK-004`), free punctuation
  (`TOK-005`), `//` comments (`TOK-008`):** as verified by the fixture and
  probe table.
- **Incomplete/unterminated tokens (`TOK-010`):** unterminated short and long
  strings count as 1 token (`incomplete` `a="abc` = 3 tokens/6 chars;
  `incomplete-long-string` `a=[[abc` = 3 tokens/7 chars). An unmatched
  long-comment opener is treated as a line comment for token counting and
  following lines count normally (`--[[c\na=1` = 3 tokens, `--[[c\nx]=]` = 2;
  single-line `incomplete-long-comment` `--[[abc` = 0 tokens/7 chars), while
  parsing still reports an unfinished long comment. An invalid long-bracket
  delimiter (`[=...`) counts as one error token and disables further token
  counting (`a=[=x\nb=1` = 3 tokens, `[=x y` = 1, `token-edge` fixture).
  Malformed numeric tokens count 1 (with any following separate token counted
  normally, e.g. `malformed-numbers` fixture INFO = 14 tokens/23 chars for
  `a=0b2`, `b=0x`, `c=1e2`, `d=1..2`: malformed `0b` + `2`, invalid `0x`,
  `1` + identifier `e2`, and invalid `1..2` as one number token).
- **Limits:** token limit is **8192** for PICO-8 0.2.7 (manual).
- `CountTokens` returns per-significant-token contributions with spans
  (`TokenContribution{Span, TokenIndex, Count}`) so Phase 2 can attribute
  totals to tabs and included files; trivia contributes zero and is omitted.

### Character counting

Count characters of the flat source independently of tokens:

- **Comments and whitespace:** every byte of comments, horizontal whitespace,
  blank lines, and trailing horizontal whitespace counts; newline bytes count
  as supplied (`CHAR-002`). `trailing-whitespace` fixture INFO = 6 tokens/18
  chars for trailing spaces/tabs before newline and around a comment; the
  whitespace fixture is 116 chars.
- **Effective limit:** **65,535** characters for PICO-8 0.2.7 (verified from
  `INFO` in `testdata/includes/basic`; `CHAR-001`).
- **P8SCII/Unicode glyphs (`CHAR-007`):** PICO-8 represents its 256 P8SCII
  characters as canonical UTF-8 sequences (obtained from
  `printh(chr(0..255))`). Each recognized P8SCII glyph UTF-8 sequence counts
  as **1 character** (for example `♥` U+2665, `█`, and emoji-with-VS16
  sequences); every other byte, including non-P8SCII UTF-8 bytes, counts as
  **1 byte/character** (`é` and `π` count 2 bytes each). Fixtures:
  `testdata/counting/unicode/` (82 chars) and `unicode-glyphs/` (all 157
  multibyte glyph sequences in a long comment, INFO = 163 chars: 6 comment
  delimiter chars + 157 glyphs). The named glyph metadata in
  `internal/p8scii` is cross-checked against this canonical table; inserting
  a glyph via a Phase 12 completion alias still counts as one character
  (`PHASE_12.md`).
- **Invalid/NUL bytes (`CHAR-008`):** Phase 1 counts every byte of invalid
  UTF-8 (for example `0xFF`) as one character (`testdata/counting/invalid-bytes/`)
  and preserves/counts raw NUL bytes without panic (covered by counting unit
  tests; the raw loader probe `testdata/quirks/loader-nul/` records the separate
  loader quirk). PICO-8's `.p8` loader truncates each code line at the first NUL
  byte (dropping NUL and the rest of that line); Phase 2 assembly owns loader
  compatibility.
- **Line endings/trailing newline (`CHAR-003`/`CHAR-004`):** PICO-8's `.p8`
  loader normalizes CRLF to LF and excludes one final line terminator from
  `INFO`/editor character counts (saved copies are LF; `a=1\r\nb=2\r\n` gives
  `INFO` chars 7; `a=1\n` and `a=1` both give 3). Bare CR is not a clean line
  ending in the `.p8` loader: an interior bare CR acts as a line break and
  consumes the next byte, and a trailing bare CR at EOF drops the CR plus the
  preceding byte (raw `a=1\rb=2\r` becomes `a=1\n=` and `loader-bare-cr`
  INFO = 4 tokens/5 chars).
  The Phase 1 counter performs **no normalization**: it counts exactly the
  bytes supplied; flat counting fixtures omit a trailing newline and Phase 2
  assembly owns loader-compatible normalization. Raw loader probe fixtures
  retain exact CR/CRLF/NUL/trailing-newline bytes via `.gitattributes`
  (`testdata/** -text -whitespace`), `TestQuirksFixtures` exact-byte checks,
  and `TestCountingFixtures` capture-cart parity checks (each `capture.p8` must
  contain the exact `main.lua` text plus one final newline).
- **Include/tab markers (`CHAR-005`/`CHAR-006`):** `-->8` marker lines and
  tab-name comments are ordinary counted comment characters. Phase 2 assembly
  accounts for include replacement bytes (probe-pinned in
  [cart-format.md](cart-format.md)): a plaintext include replaces the
  directive line with `\n` + normalized content + `\n\n` (synthetic newlines
  count as characters), `.p8` includes insert no wrapper newlines and remove
  recognized marker lines plus their preceding newline for all-tabs includes;
  root code strips one final newline while plaintext include content keeps its
  own trailing newlines. Phase 1 flat counters still perform no normalization.
- **Limits:** character limit is **65,535**; `CountChars` returns a
  non-negative `int`.

## Examples

Verified examples from the fixture/probe results:

- `a=1` -> 3 tokens, 3 chars.
- `print("hi")` -> 3 tokens, 11 chars.
- `a=-3` -> 3 tokens; `a=- 3` -> 4 tokens; `a=-0b11`, `a=~0b1`, `a=~-2`,
  and `a=-~2` -> 3, 3, 4, and 4 tokens respectively.
- `a=x-2` -> 5 tokens and `a=function() end-2` -> 6 tokens (binary signs
  count 1).
- `a+=1` -> 3 tokens (`+=` is one token); `a=a+1` -> 5 tokens.
- `?1` -> 2 tokens; `?1+2` -> 4 tokens.
- `a=f(1,2)` -> 6 tokens (`(` counts, `,` and `)` free); `a=t[1]` -> 5.
- `a="hello world"` -> 3 tokens, 15 chars; `a=[[hello world]]` -> 3 tokens.
- `-- comment` and `// comment` cost 0 tokens but all their characters count.
- `a="♥"` -> 3 tokens, 5 chars (P8SCII heart sequence = 1 character).
- `a=1\n-->8\nb=2` -> 6 tokens, 12 chars.

## Edge cases and quirks

- All `CHAR-*` and `TOK-*` rows in [quirks.md](quirks.md) are verified. Flat
  counting fixtures (`testdata/counting/`) cover
  comments/whitespace (including trailing whitespace), operators/shorthands
  and sign-folding contexts, Unicode/P8SCII, invalid bytes, incomplete tokens,
  and malformed numeric runs; the Phase 1 counter never consults parse trees
  or diagnostics and works on incomplete input. Fixture slugs are checked as
  lowercase kebab-case.
- Include/tab accounting rules interact with [cart-format.md](cart-format.md)
  (`INC-*`, `CART-*`), all verified in Phase 2.
- PICO-8 `.p8` loader normalization/truncation observations are recorded in
  [quirks.md](quirks.md) (`CHAR-003`, `CHAR-004`, `CHAR-008`); Phase 2
  assembly applies them while the Phase 1 raw-byte counter contract stays
  unchanged.

## Oracle evidence and fixtures

- Phase 0 oracle fixture:
  [`testdata/includes/basic/`](../../testdata/includes/basic/) — comments,
  tabs (`-->8`), included `lib.lua`, shorthand `if`, `!=`, compound
  assignment, `?` print shorthand. Expected tokens/characters and verbatim
  `INFO` output are in `meta.json` (43 tokens, 282 chars, 206 compressed).
- Phase 2 include oracle fixtures (captured `INFO` counts underpin
  `CHAR-006` replacement accounting):
  [`testdata/includes/plaintext-newline/`](../../testdata/includes/plaintext-newline/)
  (6/9), [`testdata/includes/plaintext-crlf/`](../../testdata/includes/plaintext-crlf/)
  (6/10), [`testdata/includes/p8-tab-all/`](../../testdata/includes/p8-tab-all/)
  (6/7), and [`testdata/includes/p8-tab-selected/`](../../testdata/includes/p8-tab-selected/)
  (3/4).
- Phase 1 counting fixtures (real PICO-8 0.2.7 `INFO` captures with
  `capture.p8` and verbatim `rawInfo`):
  [`testdata/counting/operators/`](../../testdata/counting/operators/),
  [`testdata/counting/unicode/`](../../testdata/counting/unicode/),
  [`testdata/counting/whitespace/`](../../testdata/counting/whitespace/),
  [`testdata/counting/trailing-whitespace/`](../../testdata/counting/trailing-whitespace/),
  [`testdata/counting/invalid-bytes/`](../../testdata/counting/invalid-bytes/),
  [`testdata/counting/incomplete/`](../../testdata/counting/incomplete/),
  [`testdata/counting/incomplete-long-string/`](../../testdata/counting/incomplete-long-string/),
  [`testdata/counting/incomplete-long-comment/`](../../testdata/counting/incomplete-long-comment/),
  [`testdata/counting/malformed-numbers/`](../../testdata/counting/malformed-numbers/),
  [`testdata/counting/unicode-glyphs/`](../../testdata/counting/unicode-glyphs/),
  [`testdata/counting/token-edge/`](../../testdata/counting/token-edge/).
- Loader-quirk and identifier probe carts with captured `INFO` evidence:
  [`testdata/quirks/loader-crlf/`](../../testdata/quirks/loader-crlf/),
  [`testdata/quirks/loader-bare-cr/`](../../testdata/quirks/loader-bare-cr/),
  [`testdata/quirks/loader-trailing-newline/`](../../testdata/quirks/loader-trailing-newline/),
  [`testdata/quirks/loader-nul/`](../../testdata/quirks/loader-nul/),
  [`testdata/quirks/id-case/`](../../testdata/quirks/id-case/).

## Open unknowns / probe tasks

All Phase 1 `CHAR-*`/`TOK-*` rows and Phase 2 `INC-*`/`CART-*` rows are
verified in [quirks.md](quirks.md). Remaining counting edges outside Phase 2
(such as exact compressed-size reproduction, out of scope) are not required
for `INFO` token/character parity.

## Change log

- 2026-12-18: Initial Phase 0 draft from PICO-8 0.2.7 manual, changelogs,
  wiki cross-checks, and fixture `includes/basic`.
- 2026-12-19: Phase 1 verification of token/character rules against PICO-8
  0.2.7 probes and new counting fixtures; recorded P8SCII glyph table, sign
  folding rules, incomplete-token rules, and loader quirks. Review
  refinements added trailing-whitespace, malformed-numbers, unterminated
  long-string, and full 157-glyph oracle fixtures, binary minus/tilde
  sign-context coverage in `operators`, capture-cart parity checks, exact
  raw-byte validation for quirks fixtures, and the `token-edge` oracle fixture
  for folding exclusions, contextual weights, adjacent malformed operators,
  unmatched long comments, and invalid long-bracket cutoff.
- 2026-12-19: Phase 2 include/loader accounting verified (`CHAR-003`,
  `CHAR-006`, `INC-*`, `CART-*`) against PICO-8 0.2.7 INFO probes and
  fixtures.
