# PICO-8 Cartridge (.p8 Text) Format Specification

**Status:** Stable (Phase 2 implemented; probe-gated rules verified against
PICO-8 0.2.7)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_2.md](PHASE_2.md),
[dialect.md](dialect.md), [counting.md](counting.md), [quirks.md](quirks.md)

## Scope

Lossless, code-focused model of `.p8` text cartridges and the virtual
assembled program used for analysis/budget feedback (Phase 2). Binary cart
formats (`.p8.png`, `.p8.rom`) are out of scope (unsupported-format warning
only). Normative rules below are backed by PICO-8 0.2.7 probes recorded in
[quirks.md](quirks.md) and fixtures under `testdata/carts/`,
`testdata/includes/`, and `testdata/quirks/`.

## Sources

- PICO-8 0.2.7 manual — Loading and Saving (`.p8` text vs `.p8.png`/`.p8.rom`),
  Using an External Text Editor, Program Structure (`#INCLUDE`), Code Tabs
  (tabs concatenated into one program); changelog v0.2.4c (`__meta:*__`
  sections). Observed PICO-8 0.2.7 binary/output handling `__change_mask__`
  and `__meta:*__` as section delimiters.
- P8 file format references (community cross-check): PICO-8 wiki
  `P8FileFormat`; pico8parse `README-pico8parse.md` (header/section parsing
  tolerance).
- PICO-8 0.2.7 desktop oracle INFO captures and headless/GUI behavior probes
  (`INC-*`, `CART-*`, `CHAR-*` in [quirks.md](quirks.md)).

## Normative rules

### Header

- Line 1 contains the case-sensitive substring `pico-8 cartridge` (any text
  before/after allowed; PICO-8 rejects carts without it, while PicoLSP emits
  `cart-header-missing` Warning and continues best-effort; `CART-003`).
- Line 2 is parsed best-effort for `version <integer>` (cartridge **format**
  version, not PICO-8 release version; 0.2.7 saves `version 43`). It is
  otherwise ignored. Missing/unparseable version is accepted silently;
  versions older/equal to the highest known 0.2.7 format version (43) are
  accepted; newer -> `cart-future-version` Warning, best-effort analysis
  (PICO-8 rejects newer versions; PicoLSP continues per Phase 2 spec;
  `CART-004`).
- Lines between header and the first recognized section delimiter are ignored
  for analysis and preserved verbatim.

### Sections and code regions

- Recognized delimiter prefixes at column 0: `__lua__`, `__gfx__`, `__gff__`,
  `__label__`, `__map__`, `__sfx__`, `__music__`, `__change_mask__`, and
  `__meta:<key>__` metadata sections (PICO-8 0.2.4+; e.g.
  `__meta:title__`). Trailing characters on a delimiter line are discarded
  from content (preserved bytes). An indented delimiter is not recognized.
  Payload runs from after the delimiter line's newline to the start of the
  next recognized delimiter line or EOF.
- Order/repetition/omission are preserved tolerantly (`CART-002`). Unknown
  `__foo__` lines are not delimiters (they remain code inside `__lua__` or
  opaque payload elsewhere).
- Non-code sections are opaque payloads; never semantically validated or
  edited; preserved byte-for-byte on all edits.
- **Code regions:** every `__lua__` payload is a code region in file order.
  Missing `__lua__` -> `cart-missing-lua` Warning at `[0,0)` (no code
  features/budget). Multiple `__lua__` regions concatenate in file order for
  assembly (`CART-001`).
- **Tabs:** an exact `-->8` line in root code is a tab separator only when the
  current tab already has content and at least one line follows it
  (`CART-005`). Leading/trailing markers are ordinary comments (one tab
  includes the whole source); consecutive markers collapse so the second is
  content of the current tab after the first split. Markers with leading
  spaces or trailing text are not separators. Recognized marker lines remain
  in the code buffer as line comments (Phase 1 lexer treats them as trivia).
  Tab metadata: 0-based ordinal, byte range (marker line belongs to the new
  tab), optional name from the line immediately following the marker when
  that line is a line comment (leading whitespace allowed; trimmed comment
  text, e.g. `-- second tab`), otherwise `Tab <ordinal+1>`. Tab-name labels are editor
  metadata, not part of `INFO`. `.p8:N` include indices are 0-based
  (`INC-004`).

### `#include` and assembly model

- A directive is a line in root code (or standalone `.lua` root) in normal
  Lua lexical context (not inside a long string/comment or short string)
  consisting of optional leading spaces/tabs, lowercase `#include`, one or
  more ASCII spaces (not a tab), and a non-empty filename to end of line with
  trailing spaces/tabs trimmed (`INC-001`..`INC-003`). Uppercase/mixed case,
  tab separator, `# include`, no separator, or standalone keyword lines are
  ordinary Lua code. Interior spaces in filenames are preserved; quotes and
  trailing comments are literal filename characters. Directive-like text
  inside strings/comments is not recognized (`INC-002`).
- Targets: plaintext `.lua`/code regular files (full bytes), `.p8` text carts
  (all code; `INC-006`), `.p8:N` selected 0-based tab (`INC-004`),
  `.p8.png`/`.p8.rom` or directories -> `include-unsupported`. Filenames
  resolve relative to the root cart's (or standalone `.lua`'s) directory using
  host path semantics (read-only, `..` allowed; workspace excludes never
  block explicit includes). Non-recursive: a directive line inside included
  content yields `include-nested` Error at that origin line, stays verbatim
  in the flat buffer, and syntax diagnostics on that line are suppressed.
  Repeated top-level includes expand and count each time; a self-include
  expands once and its copied directive line is diagnosed as nested
  (`INC-005`).
- **Loader normalization and replacement bytes** (`INC-006`, `INC-008`,
  `CHAR-003`, `CHAR-006`):
  - CRLF normalizes to LF; NUL truncates each line (dropping the NUL and rest
    of that line); an interior bare CR becomes a line break and consumes the
    following byte; a trailing bare CR at EOF drops the CR plus the preceding
    byte.
  - One final newline is stripped from root code only (cart root after
    concatenating `__lua__` payloads, or standalone `.lua`); plaintext include
    content retains its own trailing newlines.
  - A plaintext directive line (including its line ending) is replaced by
    `\n` + normalized content + `\n\n` (synthetic bytes attributed to the
    included contributor). Failed plaintext includes use the same rule with
    empty content (three synthetic newlines).
  - `.p8` includes insert no wrapper newlines. A `.p8` target's code is
    normalized with a final newline ensured for non-empty content. All-tabs
    output removes each recognized `-->8` line and the newline immediately
    before it (e.g. `a=1\n-->8\nb=2\n` -> `a=1b=2\n`). A selected tab excludes
    recognized marker lines, includes bytes between boundaries, and is empty
    for an empty selected tab. Invalid/out-of-range/non-digit `.p8:N` emits
    `include-invalid-tab` (PICO-8 probe quirks `-1`/`abc` are recorded in
    `quirks.md`).
  - Assembly produces a flat code buffer, contiguous segment source map
    (verbatim mapped segments plus synthetic segments with no origin), and
    contributor metadata (root tabs + external files with flat spans).
    Included `.lua` loaded as a cartridge is its own root unit with the same
    rules (`INC-007`).

### Diagnostics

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

- `#include lib.lua` is replaced in place by `\n` + normalized plaintext +
  `\n\n` synthetic bytes.
- `-->8` splits tabs when it is an exact interior marker; the marker line
  stays in the code buffer as a comment and the tab name comes from the line
  immediately after the marker when that line is a line comment (e.g.
  `-- second tab`).

## Edge cases and quirks

- `CART-001`..`CART-005`: duplicate `__lua__`, repeated/unknown sections,
  header tolerance, future version handling, exact `-->8` tab separator
  recognition and tab-name association.
- `INC-001`..`INC-008`: directive grammar/context, whitespace/quoting,
  0-based `.p8:N`, nested/missing/repeated/self includes, `.p8` marker
  accounting, `.lua` root includes, replacement newline/char semantics.
- `CHAR-003`/`CHAR-005`/`CHAR-006`: CRLF/bare-CR loader normalization,
  `-->8` markers, and include-line character accounting.

## Oracle evidence and fixtures

- `testdata/includes/basic/` (43 tokens / 282 chars / 206 compressed; header
  `version 43`, `__lua__`, `#include lib.lua`, `-->8` tab).
- `testdata/includes/` probe fixtures: `plaintext-newline`, `plaintext-crlf`,
  `p8-tab-all`, `p8-tab-selected`, `directive-grammar`, `directive-context`,
  `include-errors`, `lua-root`.
- `testdata/carts/` structural fixtures: `future-version`, `missing-header`,
  `missing-lua`, `duplicate-lua`, `tab-marker-exactness`,
  `unsupported-binary`.
- `testdata/quirks/` loader fixtures (`loader-crlf`, `loader-bare-cr`,
  `loader-trailing-newline`, `loader-nul`, `id-case`) are byte-checked and
  validated through Phase 2 assembly against captured `INFO` counts.
- Diagnostic goldens live alongside Phase 2 fixtures as
  `diagnostics.golden.json` (`{file, code, severity, start, end}`), and probe
  observations live in [quirks.md](quirks.md).

## Open unknowns / probe tasks

Phase 2 `INC-*`/`CART-*` rows are resolved; earlier-Phase loader probes remain
recorded in [quirks.md](quirks.md). Remaining PICO-8 format edges that do not
affect Phase 2 exit criteria (asset payload layout, `.p8.png` decoding,
compressed-size reproduction) remain out of scope.

## Change log

- 2026-12-18: Initial Phase 0 draft from manual, P8 format references,
  pico8parse cross-checks, and oracle fixture `includes/basic`.
- 2026-12-19: Phase 2 probe-pinned rules, replacement/tab/normalization
  details, diagnostics, and fixtures recorded.
