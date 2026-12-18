# Formatting and Editor Experience Specification

**Status:** Draft (Phase 0 outline; normative completion in Phase 6)
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [PHASE_6.md](PHASE_6.md),
[PHASE_4.md](PHASE_4.md), [PHASE_2.md](PHASE_2.md)

## Scope

Formatting, code actions/quick fixes, semantic tokens, inlay hints, and
folding ranges. Detailed normative rules are completed in Phase 6; this
outline captures recorded decisions.

## Decisions recorded

- **Formatting:** whitespace/indentation-only formatter; never rewrites tokens
  or comments (token count invariant); honors LSP `FormattingOptions`
  (`tabSize`, `insertSpaces`; default 2 spaces; no line wrapping); one
  opinionated spacing style; PICO-8 shorthand preserved as authored
  (`?`, single-line `if`/`while`, compound assignments, `!=`, `//`, memory
  operators, numeric literal spelling); comments/LuaCATS/blank lines/line
  structure preserved; trailing whitespace trimmed; `-->8` markers stay at
  column 0 and reset indentation; `#include` lines, header, section
  delimiters, non-code sections untouched; long string/comment lines skipped.
- **Range formatting / line endings / budget:** range expands to touched full
  lines, clamps to code regions, respects tab boundaries; line endings/final
  newline/BOM preserved exactly; if an in-limit unit would exceed the character
  limit after formatting, refuse with `RequestFailed` (-32803) and clear
  message (no edits); crossing warning threshold allowed; already-over units
  allowed.
- **Code actions:** conservative diagnostic quick fixes only (`kind:
  quickfix`, direct edits, code-region-only): suppress diagnostic via
  `---@diagnostic disable-next-line: <code(s)>` (extend existing directive if
  directly above), unique typo replacement for `undefined-global`/
  `unknown-field` (Damerau-Levenshtein ≤2 for length ≥4, ≤1 for length 3,
  unique best candidate), optional malformed-annotation line removal for
  annotation-only lines. Refactors (extract `#include`, meta stub generation,
  etc.) deferred.
- **Semantic tokens:** `full` + `range` (no delta initially); standard token
  types (`keyword comment string number operator function method variable
  parameter property type class enum enumMember typeParameter label macro`)
  and modifiers (`declaration defaultLibrary deprecated documentation`);
  code regions only; `#include` directive keyword/path classified `macro`/
  `string` at origin spans; doc comments `comment`+`documentation` with tags/
  type names colored under `documentation`; API catalog entries
  `defaultLibrary`; PICO-8 shorthand operators classified `keyword`/
  `operator`; multiline tokens split per line; source-map filtered.
- **Inlay hints:** type hints (after unannotated local/global/loop variable
  declarations with concrete non-`any` type; hidden when explicitly annotated)
  and parameter-name hints (single known signature, skip `self` on colon
  calls, hide when unknown/ambiguous/unavailable/already named/table-call
  syntax); config `inlayHints.types` and `inlayHints.parameterNames` (both
  default true); pure display, no edits/budget.
- **Folding ranges:** blocks (opening line to closing line − 1, kind region),
  multi-line long comments/strings (kind comment), `-->8` tabs, `.p8` cart
  sections (delimiter line to the next section/EOF as `region`, header
  unfolded; detailed line-range conventions in `PHASE_6.md` §7), standalone comment-only
  `#region`/`#endregion` markers matched per tab/code region (unmatched
  endregion ignored, unmatched region to end of tab/region). Per-document,
  line-based, stable.

## Normative rules

Outline only: the decisions above summarize the recorded editor-experience
rules; the full spacing table, quick-fix algorithms, semantic-token
classification table, inlay-hint placement/hiding rules, and folding ranges
are finalized in Phase 6 ([PHASE_6.md](PHASE_6.md)).

## Examples

To be added in Phase 6 (before/after formatting samples, quick-fix edits,
decoded semantic token sequences, inlay hints, folding ranges).

## Edge cases and quirks

PICO-8-specific syntax/shorthand and identifier/include forms are consumed from
[quirks.md](quirks.md) (`ID-*`, `SYN-*`, `INC-*`); formatting/quick-fix/
folding edge cases are finalized in Phase 6. Formatting never edits tokens or
comments (including long strings/comments, `-->8` markers, and `#include`
lines; see AGENTS.md for the Phase 5 file-rename exception).

## Oracle evidence and fixtures

Formatting/semantic-token/inlay-hint/folding/code-action fixtures are added in
Phase 6; Phase 0 has none yet.

## Open unknowns / probe tasks

- Final spacing table details/tests, typo candidate thresholds, folding
  `#region` syntax/unmatched behavior, inlay hint label/padding/mapping edge
  cases, semantic-token real-editor verification, fixtures/benchmarks.

## Change log

- 2026-12-18: Initial Phase 0 outline from roadmap decisions.
