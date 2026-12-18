# PICO-8 Conformance & Quirk Checklist

**Status:** Living checklist (seeded in Phase 0)
**Target PICO-8 version:** 0.2.7
**Related docs:** [PHASE_0.md](PHASE_0.md), [dialect.md](dialect.md),
[counting.md](counting.md), [cart-format.md](cart-format.md)

This checklist tracks PICO-8 behaviors that are not fully specified by the
public manual and must be verified against real desktop PICO-8 0.2.7. Rules
marked with these IDs in specs are provisional until a probe result is
recorded here.

## Conventions

- **Oracle:** official desktop PICO-8 0.2.7; record the exact build string
  (including any letter suffix) and platform (e.g. `linux-amd64`). Community
  tools and the manual/z8lua sources are references/cross-checks, not the
  oracle.
- **Probe fixtures:** probe carts live under `testdata/<category>/<slug>/`
  with `main.p8` (or `main.lua`), included files, and `meta.json` recording
  provenance and captured `INFO` output (`expected.rawInfo`).
- **Updating:** when a probe resolves an item, update this row, the relevant
  domain spec, the fixture manifest, rule tables, and tests together.
- **Status values:** `open`, `verified`, `rejected` (assumption disproven),
  `deferred` (probe not needed for the current phase).
- Later phases extend this checklist with `API-*` (catalog semantics) and
  `META-*` (metatable support) prefixes.

## Checklist

| ID | Topic | Current assumption / source | Probe fixture(s) | Observed result | PICO-8 build / platform | Status | Spec refs |
|---|---|---|---|---|---|---|---|
| CHAR-001 | Effective character limit (65,535 vs 65,536) | Manual shows character count in code stats without the limit; wiki `INFO` example shows `/ 65535`; some third-party tools use 65,536 | `testdata/includes/basic/` | `INFO` shows `chars:        282 / 65535`, confirming effective limit 65,535 | 0.2.7 / linux-amd64 | verified | counting.md |
| CHAR-002 | Comments and whitespace count as characters | Community docs state comments count toward characters, not tokens | TBD | | | open | counting.md |
| CHAR-003 | Line-ending counting (LF vs CRLF vs bare CR) | Hypothesis: counter counts raw code characters; CRLF/bare CR behavior unknown | TBD | | | open | counting.md |
| CHAR-004 | Trailing newline counting | Hypothesis: trailing newline after last line is counted; unknown at EOF/no-newline | TBD | | | open | counting.md |
| CHAR-005 | `-->8` markers and tab-name comments counted | Markers are Lua comments; hypothesis: counted like any other comment | TBD | | | open | counting.md, cart-format.md |
| CHAR-006 | `#include` line replacement char accounting | Manual: included content treated as if pasted in place of the line; normal char/token limits apply | TBD | | | open | counting.md, cart-format.md |
| CHAR-007 | Unicode/P8SCII glyph counting (UTF-8 bytes vs characters) | `.p8` stores glyphs as UTF-8 Unicode; hypothesis: PICO-8 counts decoded characters, not bytes | TBD | | | open | counting.md |
| CHAR-008 | Embedded NUL / invalid bytes counting | Unknown whether NUL terminates code or is counted | TBD | | | open | counting.md |
| TOK-001 | Negative numeric literal weight (`-3` = 1 token) | Manual/changelog: negative numbers written with `-` count as a single token | TBD | | | open | counting.md |
| TOK-002 | Complemented numeric literal weight (`~1e4` = 1 token) | PICO-8 wiki: unary `~` on numeric literal folded into literal; exponent/hex forms unclear | TBD | | | open | counting.md |
| TOK-003 | String literals of any length = 1 token | Manual: strings each count as 1 token | TBD | | | open | counting.md |
| TOK-004 | Bracket pairs: opening counts 1, closing costs 0 | Manual: pairs of brackets count as 1 token; PICO-8 wiki: opening brackets count, closers free | TBD | | | open | counting.md |
| TOK-005 | Free punctuation/keywords (`, ; . : :: local end`) | Manual: commas, periods, locals, semicolons, ends, comments not counted; PICO-8 wiki adds colons/`::`/closers | TBD | | | open | counting.md |
| TOK-006 | Compound-assignment token weight (1 vs 2) | Community sources conflict: some say one operator token, others say two (operator + assignment); z8lua treats them as single tokens syntactically | TBD | | | open | counting.md |
| TOK-007 | `?` print shorthand token weight | Hypothesis: shorthand counts as print call (`?x` -> `print(x)` historically); z8lua native `?` since 0.2.6; exact token weight unknown | TBD | | | open | counting.md |
| TOK-008 | `//` line comments cost 0 tokens | z8lua supports C++-style line comments; hypothesis: treated like `--` comments for counting | TBD | | | open | counting.md |
| TOK-009 | Bitwise/rotation/floor-division/compound operators count individually | Hypothesis: each operator token counts as 1 (or per TOK-006 for compounds) | TBD | | | open | counting.md |
| TOK-010 | Incomplete/unterminated tokens counting | Hypothesis: unterminated string/comment still counts as one token if recognized; unknown exact behavior | TBD | | | open | counting.md |
| ID-001 | Uppercase/mixed-case input normalization | Manual: PICO-8 has no upper/lower case; saved `.p8` lowercases ASCII letters; runtime treatment of uppercase input unknown | TBD | | | open | dialect.md |
| ID-002 | Runtime case sensitivity of identifiers | Hypothesis: identifiers are lowercased/normalized at load, but exact rule unverified | TBD | | | open | dialect.md |
| ID-003 | Non-ASCII/P8SCII glyphs in identifiers | Glyphs appear in strings/comments; whether glyphs are valid identifier characters is unverified | TBD | | | open | dialect.md |
| ID-004 | Keyword case handling | Hypothesis: keywords recognized case-insensitively if input is lowercased; unknown for external files | TBD | | | open | dialect.md |
| NUM-001 | Numeric literal forms: decimal, hex fractional, binary | Manual documents decimal and hex with fractional part; z8lua lists binary literals (`0b1001001.10010`); leading-dot/sign/trailing-dot details unverified | TBD | | | open | dialect.md |
| NUM-002 | Exponent literals accepted? | pico8parse marks PICO-8 with `noExponentLiteral`; PICO-8 wiki mentions `~1e4` as a literal example (conflict) | TBD | | | open | dialect.md |
| NUM-003 | Number immediately followed by identifier (`a=1b=2`) | PICO-8 0.2.6 changelog: numbers can be immediately followed by identifiers | TBD | | | open | dialect.md |
| NUM-004 | Negative/complement forms and hex/binary signs | Hypothesis: unary sign is separate syntax except for counting folding; hex/binary negatives via two's complement forms | TBD | | | open | dialect.md |
| SYN-001 | Single-line `if`/`while` bodies line-bounded; `else` attachment | Manual: shorthand requires parentheses around condition; community tools: line-bounded and `else` belongs to enclosing standard `if` | TBD | | | open | dialect.md |
| SYN-002 | `do` in place of `then` in `if` statements | PICO-8 0.2.6 release notes: 0.2.6 now allows `do` instead of `then` (previously accidental preprocessor behavior) | TBD | | | open | dialect.md |
| SYN-003 | `?` placement / multiple `?` per line | Manual/0.2.3 notes: `?` may follow shorthand `if` when last on line; multiple/odd placements unverified | TBD | | | open | dialect.md |
| SYN-004 | Empty shorthand bodies (`if (cond)`/`while (cond)`) | pico8parse notes empty `if`/`while` allowed from 0.2.3, colon/semicolon separator variant unclear | TBD | | | open | dialect.md |
| SYN-005 | Labels and `goto` | Lua 5.2 base includes `::label::`/`goto`; exact restrictions in PICO-8 unverified | TBD | | | open | dialect.md |
| SYN-006 | Table-call/string-call syntax (`f"x"`, `f{...}`) | Standard Lua 5.2 sugar; hypothesis: accepted unchanged | TBD | | | open | dialect.md |
| SYN-007 | Unary vs binary `%`, `~`, `@`, `$` | Manual documents unary memory operators `@`/`%`/`$` and binary `%`/bitwise `~`; exact parsing/precedence verified against z8lua | TBD | | | open | dialect.md |
| INC-001 | `#include` keyword case and leading whitespace | Manual examples use uppercase `#INCLUDE`; `.p8` files commonly lowercase; leading whitespace allowance unverified | TBD | | | open | cart-format.md |
| INC-002 | Directive recognition context (line start vs inside long strings/comments) | Hypothesis: line-based scan before parsing (so a line starting `#include` inside a long string may still be treated as directive); unverified | TBD | | | open | cart-format.md |
| INC-003 | Whitespace, quoting, spaces in filenames, trailing comments | Manual shows `#INCLUDE FILENAME`; hypothesis: rest of line trimmed, no quote syntax; unverified | TBD | | | open | cart-format.md |
| INC-004 | `.p8:N` tab index base (0-based vs 1-based) | Manual example `#INCLUDE ONETAB.P8:1`; community tool docs disagree/describe 0-based indexing; unverified | TBD | | | open | cart-format.md |
| INC-005 | Nested, missing, repeated, self includes | Manual: includes not recursive; whether nested include is an error, repeated includes counter behavior, exact missing-file diagnostics | TBD | | | open | cart-format.md |
| INC-006 | `.p8` include tab-marker handling | Manual: all tabs or one tab may be included; whether `-->8` markers are carried into assembled code and counted unverified | TBD | | | open | cart-format.md |
| INC-007 | `.lua`-as-cartridge include behavior | PICO-8 can load `.lua` files as cartridges (0.2.0e changelog); whether `#include` expands in that mode unverified | TBD | | | open | cart-format.md |
| INC-008 | Include line replacement newlines/line endings/trailing newline | Manual: content pasted in place of the line; whether directive newline is removed/inserted or counted unverified | TBD | | | open | cart-format.md |
| CART-001 | Duplicate `__lua__` regions behavior | Hypothesis: multiple `__lua__` sections concatenated in file order; exact PICO-8 loading unverified | TBD | | | open | cart-format.md |
| CART-002 | Repeated/unknown sections tolerance | pico8parse/P8 wiki: sections may repeat/omit and order varies; unknown `__foo__` lines are not delimiters; exact PICO-8 behavior partly inferred | TBD | | | open | cart-format.md |
| CART-003 | Header tolerance (first line marker, second line version) | pico8parse: first line must contain `pico-8 cartridge`; second line discarded except version; PICO-8 tolerance unverified | TBD | | | open | cart-format.md |
| CART-004 | Future header format version behavior | 0.2.7 `.p8` saved carts use header `version 43` (observed); behavior when header version is newer than known unverified | TBD | | | open | cart-format.md |
| CART-005 | `-->8` tab separator recognition and tab-name comment association | Hypothesis: a line in root code whose first bytes are `-->8` at column 0 starts a new tab, the marker line belongs to the new tab, and the tab name comes from the first line after the marker when that line is a line comment (e.g. `-- second tab`); exact prefix/line match and name rules unverified | TBD | | | open | cart-format.md |

## Change log

- 2026-12-18: Seeded checklist in Phase 0 with categories `CHAR-`, `TOK-`,
  `ID-`, `NUM-`, `SYN-`, `INC-`, `CART-`.
