# PICO-8 Cartridge (.p8 Text) Format Specification

**Status:** Draft (Phase 0 foundational draft; probe-gated rules linked to
[quirks.md](quirks.md))
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[dialect.md](dialect.md), [counting.md](counting.md), [quirks.md](quirks.md)

## Scope

Lossless, code-focused model of `.p8` text cartridges and the virtual
assembled program used for analysis/budget feedback (Phase 2). Binary cart
formats (`.p8.png`, `.p8.rom`) are out of scope (unsupported-format warning
only). Normative completion happens in Phase 2; this draft records known
rules, planned diagnostics, and open probes.

## Sources

- PICO-8 0.2.7 manual — Loading and Saving (`.p8` text vs `.p8.png`/`.p8.rom`),
  Using an External Text Editor, Program Structure (`#INCLUDE`), Code Tabs
  (tabs concatenated into one program); changelog v0.2.4c (`__meta:*__`
  sections). Observed PICO-8 0.2.7 binary/output handling `__change_mask__`
  and `__meta:*__` as section delimiters.
- P8 file format references (community cross-check): PICO-8 wiki
  `P8FileFormat`; pico8parse `README-pico8parse.md` (header/section parsing
  tolerance).
- Observed saved cart from PICO-8 0.2.7: header `version 43`; `.p8` text uses
  a two-line header and `__lua__`/`__gfx__`/... section delimiters.

## Normative rules (known / provisional)

### Header

- Line 1 contains the case-sensitive substring `pico-8 cartridge` (any text
  before/after allowed per pico8parse; absence -> `cart-header-missing`
  Warning, analysis continues best-effort; `CART-003`).
- Line 2 is parsed best-effort for `version <integer>` (cartridge **format**
  version, not PICO-8 release version; 0.2.7 saves `version 43`). It is
  otherwise ignored. Missing/unparseable version is accepted silently;
  versions older/equal to the highest known 0.2.7 format version are accepted;
  newer -> `cart-future-version` Warning, best-effort analysis (`CART-004`).
- Lines between header and the first recognized section delimiter are ignored
  for analysis and preserved verbatim.

### Sections and code regions

- Recognized delimiter prefixes at column 0 on their own line:
  `__lua__`, `__gfx__`, `__gff__`, `__label__`, `__map__`, `__sfx__`,
  `__music__`, `__change_mask__`, and `__meta:<key>__` metadata sections
  (PICO-8 0.2.4+; e.g. `__meta:title__`). Trailing characters on a delimiter
  line are discarded from content (preserved bytes). Payload runs from after
  the delimiter line's newline to the start of the next recognized delimiter
  line or EOF.
- Order/repetition/omission are preserved tolerantly (pico8parse/P8 wiki;
  probe `CART-002`). Unknown `__foo__` lines are not delimiters (they remain
  code inside `__lua__` or opaque payload elsewhere).
- Non-code sections are opaque payloads; never semantically validated or
  edited; preserved byte-for-byte on all edits.
- **Code regions:** every `__lua__` payload is a code region in file order.
  Missing `__lua__` -> `cart-missing-lua` Warning (no code features/budget).
  Multiple `__lua__` regions are modeled in file order and concatenated for
  assembly (behavior probe `CART-001`).
- **Tabs:** a line in root code whose first bytes are `-->8` starts a new tab
  (marker line belongs to the new tab; exact recognition and tab-name rules
  are probe-gated by `CART-005`). Tabs are editor/convenience boundaries only
  — they do not create Lua scopes. The marker line stays in the code buffer as
  a line comment (trivia). Tab metadata: 0-based ordinal, byte range, optional
  name from the first line **after** the marker when that line is a line
  comment (else `Tab <ordinal+1>`). `.p8:N` include indexing is probe-gated
  (`INC-004`).

### `#include` and assembly model (provisional)

- A directive is a line in root code matching `#include` + whitespace +
  non-empty filename (case-insensitive keyword at line start before Lua
  lexing; exact grammar/edge cases `INC-001`..`INC-003`, `INC-008`).
- Targets: plaintext `.lua`/code files (full bytes), `.p8` text carts (all
  code; `INC-006`), `.p8:N` single tab (`INC-004`), unsupported binary
  `.p8.png`/`.p8.rom` or directories -> `include-unsupported`.
- Filenames resolve relative to the root cart's directory using host
  path semantics (read-only, `..` allowed); includes are not recursive
  (nested include -> `include-nested` Error, not expanded, left verbatim in
  flat buffer; syntax diagnostics over that line suppressed); repeated
  top-level includes expand and count each time (`INC-005`).
- Assembly produces a flat code buffer: non-directive root lines copied
  verbatim, each directive line replaced in place by included content
  (exact newline/CRLF/trailing-newline semantics probe `INC-008`), plus a
  bidirectional segment source map and contributors (root tabs + external
  files). Included `.lua` loaded as a cartridge is its own root unit with the
  same rules (probe `INC-007`).

### Planned diagnostics (Phase 2 draft)

| Code | Default | Trigger |
|---|---|---|
| `cart-header-missing` | Warning | First line lacks `pico-8 cartridge` |
| `cart-missing-lua` | Warning | No `__lua__` section |
| `cart-future-version` | Warning | Header version newer than highest known 0.2.7 format version |
| `include-not-found` | Error | Include target missing/unreadable/not regular file |
| `include-nested` | Error | Directive inside included content (not expanded) |
| `include-invalid-tab` | Error | `.p8:N` out of range/invalid |
| `include-unsupported` | Error | `.p8.png`/`.p8.rom`, directory, unsupported target |
| `unsupported-cart-format` | Warning | Opened `.p8.png`/`.p8.rom` document; no analysis |
| `syntax-error` | Error | Phase 1 lexer/parser errors mapped to origin spans |
| `token-threshold`/`char-threshold` | Warning | Usage reaches configured threshold (default 90%) |
| `token-limit`/`char-limit` | Error | Usage exceeds fixed PICO-8 limits |

## Examples

```text
pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
-- tab 0 code (may contain #include lib.lua)
-->8
-- second tab
function _draw() cls() end
```

- `#include lib.lua` is replaced in place by the plaintext file contents
  (`INC-*` probes define exact newline/char semantics).
- `-->8` splits tabs (marker belongs to the new tab; tab name from the first
  line after the marker when it is a line comment, e.g. `-- second tab`).

## Edge cases and quirks

- `CART-001`..`CART-005`: duplicate `__lua__` regions, repeated/unknown
  sections, header tolerance, future version handling, `-->8` tab separator
  recognition/name association.
- `INC-001`..`INC-008`: directive grammar/recognition context, filename
  handling, tab index base, nested/missing/repeated includes, `.p8` include
  markers, `.lua`-as-cartridge includes, replacement newline/char accounting.
- `CHAR-005`/`CHAR-006`: `-->8` marker and include-line character accounting.

## Oracle evidence and fixtures

- Phase 0 oracle fixture:
  [`testdata/includes/basic/`](../../testdata/includes/basic/) (uses header
  `version 43`, `__lua__`, `#include lib.lua`, `-->8` tab; captured with
  PICO-8 0.2.7 `INFO` — see `meta.json`).
- Future cart/include fixtures belong under `testdata/carts/` and
  `testdata/includes/`.

## Open unknowns / probe tasks

All rows `CART-001`..`CART-005` and `INC-001`..`INC-008` in
[quirks.md](quirks.md), plus table formatting/layout details and diagnostic
tolerances validated during Phase 2.

## Change log

- 2026-12-18: Initial Phase 0 draft from manual, P8 format references,
  pico8parse cross-checks, and oracle fixture `includes/basic`.
