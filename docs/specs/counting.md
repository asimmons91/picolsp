# PICO-8 Token and Character Counting Specification

**Status:** Draft (Phase 0 foundational draft; probe-gated rules linked to
[quirks.md](quirks.md))
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_1.md](PHASE_1.md),
[PHASE_2.md](PHASE_2.md), [dialect.md](dialect.md), [quirks.md](quirks.md)

## Scope

Exact token and character counting for the assembled flat PICO-8 program
(all tabs concatenated and `#include`s expanded). Counts must match PICO-8
`INFO` output for PICO-8 0.2.7. Counting works on incomplete code and is
independent of parse success. Normative completion happens in Phase 1/2;
this draft records known rules and probes.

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
- PICO-8 wiki "Tokens" (community cross-check): literal values (incl. `-3`,
  `~1e4`, any string), variables, operators, opening brackets, keywords
  except `end`/`local`; free: `, ; . : ::`, closing brackets, `local`, `end`,
  unary `-`/`~` on numeric literal.
- PICO-8 wiki "Info" example (community cross-check): `tokens: N / 8192`,
  `chars: N / 65535`, `compressed: N / 15616` (format reference only).
- z8lua lexer/parser (reference for syntax tokens; not the counting oracle).

## Normative rules (known / provisional)

### Token counting

Count over the lexer token stream of the flat program (not AST nodes):

- **Count 1 each:** identifiers; numeric/string literals (any string length =
  1); operators/keywords except the free items below; opening brackets
  `( [ {` (a bracket pair counts as one token, the opening bracket).
- **Count 0:** comments, whitespace/newlines, `local`, `end`, commas `,`,
  semicolons `;`, periods `.`, colons `:` / `::`, closing brackets `) ] }`.
- **Unary sign folding:** unary `-` and `~` immediately applied to a numeric
  literal fold into that literal token (single token); the counting pass
  handles this contextually, not the lexer.
- **Limits:** token limit is **8192** for PICO-8 0.2.7 (manual).
- **Probe-gated details (`TOK-*`):**
  - `TOK-006` compound-assignment weight (one operator token vs operator +
  assignment = two); community sources conflict — must be settled by fixture.
  - `TOK-007` `?` print shorthand weight; `TOK-002` complemented literal
  forms; `TOK-008` `//` comments; `TOK-009` bitwise/rotation/floor-division
  operators; `TOK-010` incomplete/unterminated tokens; `TOK-001` negative
  literal folding including whitespace/forms.
- Counting returns per-token contributions with spans so Phase 2 can attribute
  totals to tabs and included files.

### Character counting

Count characters of the flat assembled program independently of tokens:

- Comments and whitespace count as characters (community docs; verify
  `CHAR-002`).
- Effective character limit is 65,535 (verified from PICO-8 0.2.7 `INFO`
  output in fixture `includes/basic`; `CHAR-001` verified — third-party tools
  using 65,536 do not match this oracle).
- `#include`d content counts toward normal character limits (manual #INCLUDE
  section); exact replacement newline accounting is `CHAR-006`/`INC-008`.
- Open details: newline/CRLF/bare CR handling (`CHAR-003`), trailing newline
  (`CHAR-004`), `-->8` markers/tab-name comments (`CHAR-005`), UTF-8 bytes vs
  decoded characters for Unicode/P8SCII glyphs (`CHAR-007`), NUL/invalid
  bytes (`CHAR-008`).
- Character counting operates on the exact flat bytes produced by Phase 2
  assembly; no normalization is applied by the counter.

## Examples

From manual/community references (provisional until fixtures confirm):
`a=1` -> 3 tokens (`a`, `=`, `1`); `print("hi")` -> 3 tokens (`print`, `(`,
`"hi"`; trailing `)` free); `local x = 5` -> 3 tokens (`local` free);
`if x > 0 then y = 1 end` -> 8 tokens (`end` free); optional-call sugar
`f"x"` -> 2 tokens; `f("x")` -> 3 tokens.

## Edge cases and quirks

- All unresolved token/char behaviors are tracked as `TOK-*` and `CHAR-*`
  rows in [quirks.md](quirks.md). No probe-dependent rule may be hard-coded
  as final without a fixture; keep rule tables fixture-driven.
- Include/tab accounting rules interact with [cart-format.md](cart-format.md)
  (`INC-*`, `CART-*`).

## Oracle evidence and fixtures

- Phase 0 oracle fixture:
  [`testdata/includes/basic/`](../../testdata/includes/basic/) — comments,
  tabs (`-->8`), included `lib.lua`, shorthand `if`, `!=`, compound
  assignment, `?` print shorthand. Expected tokens/characters and verbatim
  `INFO` output are in `meta.json`.
- Additional focused probe fixtures to be added for `TOK-*`/`CHAR-*` rows.

## Open unknowns / probe tasks

Rows `CHAR-002`..`CHAR-008` and `TOK-001`..`TOK-010` in
[quirks.md](quirks.md), plus include-related accounting (`INC-006`,
`INC-008`) (`CHAR-001` is verified). Resolve every row needed for Phase 1/2
exit criteria.

## Change log

- 2026-12-18: Initial Phase 0 draft from PICO-8 0.2.7 manual, changelogs,
  wiki cross-checks, and fixture `includes/basic`.
