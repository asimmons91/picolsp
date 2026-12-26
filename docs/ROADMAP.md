# PicoLSP — Phased Implementation Roadmap

**Status:** Draft roadmap. Builds on the decisions in [`IDEA.md`](IDEA.md).
Detailed specifications are intentionally not included here; they will be
written as separate documents as each area is approached.

PicoLSP is a **hobby side project**. This document describes the proposed order
and scope of work only. It makes no assumptions about team size and gives no
timelines, durations, or effort estimates. Phases are ordered by dependency, not
by calendar; work may overlap where dependencies allow, and individual items
may be pulled forward or deferred.

## How to read this roadmap

- Each phase has a **goal**, **deliverables**, **exit criteria**, and the
  **open questions** that must be settled before or while working on it.
- Exit criteria describe observable, testable outcomes rather than dates.
- Some workstreams span phases and can proceed in parallel once their inputs
  exist: oracle fixture recording, API catalog curation, spec writing, CI/
  benchmarks, and release scaffolding.
- A small, explicitly deferred set of ideas is listed at the end so it does not
  get lost.

## Phase overview

| Phase | Theme | Primary outcome |
|---|---|---|
| 0 | Specifications, spikes, and bootstrap | Repo foundations, first spec drafts, oracle workflow, LSP library spike |
| 1 | Pico-8 language front end | Pico-8 lexer, lossless CST, error-tolerant parser, exact token/char counting |
| 2 | Cart model, source assembly, and budget feedback | First usable LSP: `.p8` carts/includes, position mapping, budget diagnostics/code lens, config |
| 3 | API catalog and core language intelligence | Embedded API catalog, symbol analysis, completion/hover/signature/definition/outline |
| 4 | LuaCATS annotations and type system | Annotation support, type model/inference, type diagnostics on by default, type-aware tooling |
| 5 | Workspace intelligence and refactoring | Workspace-wide index, references, rename, workspace symbols, multi-root support |
| 6 | Editor experience features | Semantic tokens, folding, inlay hints, formatting, code actions |
| 7 | Editor plugins and custom protocol | Optional budget hook, Neovim plugin, VS Code extension |
| 8 | Release hardening, distribution, and maintenance | Release pipeline, install channels, quality gates, Pico-8 update loop |
| 9 | Opinionated formatter (StyLua parity for PICO-8 Lua) | Width-aware pretty-printer, style options, ignore directives, verification |
| 10 | PICO-8-aware linter and quick fixes | Default-recommended selene-adapted/PICO-8 rules, token-saving quick fixes and save-time auto-fix, editor/CLI integration, formatter conflict resolution |
| 11 | Smart Enter and PICO-8 indentation | Parser-aware `picolsp/enter` helper, plugin-local classifiers/fallback, smart `end`/`until` insertion, shorthand same-indent behavior |
| 12 | P8SCII glyph snippets and built-in constants | Standard-LSP `p8-*` glyph completion, probe-confirmed built-in glyph constants, editor polish |
| 13 | Automatic bugfix server updates for editor plugins | Plugin-declared compatible server series auto-resolves the latest same-series bugfix release; server feature/minor and major releases require a plugin release |

---

## Phase 0 — Specifications, spikes, and bootstrap

**Status:** Implemented (PR #1 open) — bootstrap, foundational spec drafts,
oracle fixture, and both technical spikes are complete (see
[`docs/specs/PHASE_0.md`](specs/PHASE_0.md) §10). PR #1 CI runs are green for
`test` (including LSP spike tests) and `cross-build`; the post-merge `main`
run required to mark the phase Stable happens on merge.

**Goal:** Establish project foundations, settle small project-level choices,
resolve technical unknowns, and draft the foundational specs so later phases
are not built on guesses.

### Deliverables / scope
- **Repository bootstrap:** Go module and directory layout (`cmd/picolsp`,
  `internal/...`, `docs/`, `testdata/`, `editors/` placeholders), license,
  baseline CI (build, tests, vet/lint, placeholder binary), and local tooling.
- **Foundational spec drafts** (separate `docs/` files, expanded later):
  Pico-8 dialect, exact token/character counting, `.p8` cart model, plus
  initial conventions for the LuaCATS subset, configuration schema, and the
  optional budget protocol.
- **Technical spikes:**
  - `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` wired over stdio with a
    minimal `initialize`/`shutdown` exchange; confirm the dependency is
    workable or trigger the fallback plan.
  - Real Pico-8 `INFO` oracle capture on a sample set of edge-case carts;
    demonstrate the fixture recording and provenance process.
  - Review z8lua/pico8parse/manual for dialect behaviors and build a checklist
    of quirks that need empirical verification.
- **Small project decisions:** module path/repo host, license, language ID
  names for `.p8` and opt-in Pico-8 `.lua`, exact CLI command names, spec and
  fixture conventions.

### Exit criteria
- Foundational spec drafts exist and have been sanity-checked against the
  manual, z8lua, and at least a few real Pico-8 experiments.
- The LSP library spike completes an `initialize`/`shutdown` round trip over
  stdio (or the fallback approach is chosen and recorded).
- The repo builds and runs placeholder tests in CI; the oracle fixture
  recording process is demonstrated on at least one cart with recorded
  provenance.
- The small project decisions above are recorded in the docs.

### Decisions recorded
- **Project identity and license:** module path
  **`github.com/asimmons91/picolsp`** (taken from the repository's `origin`
  remote, `git@github.com:asimmons91/picolsp.git`), used from day one;
  binary/command name `picolsp`; **MIT** license for code and docs (keep API
  summaries original with manual links; verify third-party dependency
  licenses).
- **CLI surface and language IDs:** `picolsp` with no subcommand runs the
  stdio server; `picolsp version` / `--version`; `picolsp tokens [--json]
  <path...>`; `picolsp check [--json] <path...>`. No required `serve`
  subcommand (optional alias later); debug transport flag names settled in
  Phase 2. Language IDs: `.p8` → `pico8`, opt-in Pico-8 `.lua` →
  `pico8-lua` (same strings in Neovim and VS Code). The server recognizes
  `.p8` by extension, treats `pico8-lua` as an explicit opt-in hint, and
  otherwise uses `.picolsp.json`/settings globs.
- **LSP library spike and fallback criteria:** primary stack is
  `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2`, accepted if the spike shows:
  builds with the project Go toolchain (1.27) without blocking dependency
  friction (including the experimental JSON dependency); covers the LSP 3.18
  types/capabilities needed across the roadmap; completes initialize/
  initialized/didOpen/publishDiagnostics/code lens/shutdown/exit over stdio
  with correct `Content-Length` framing, cancellation, and stderr logging
  against a minimal Go test client and Neovim's built-in client; acceptable
  maintenance and BSD-3 license. If it fails on protocol correctness, missing
  types, or toolchain friction, fall back to `sourcegraph/jsonrpc2` + minimal
  typed structs for the methods needed (not `tliron/glsp`).
- **Oracle capture workflow and authority:** maintainer-run manual capture of
  real Pico-8 `INFO` output recorded in fixture metadata is the baseline;
  investigate scripted/headless capture during the spike and adopt it only if
  reliable (optional accelerator, never in CI). Community implementations are
  never the oracle. Authoritative reference: official desktop Pico-8 0.2.7
  with exact build (including letter suffix) and platform recorded; Linux
  x86-64 is the primary capture environment with a spot-check on another
  desktop platform if available. Capture tokens and characters plus raw `INFO`
  output; compressed size is optional informational metadata only.
- **Quirk investigation:** maintain a living conformance/quirk checklist
  (e.g. `docs/specs/quirks.md` or a spec appendix) with columns: topic,
  current assumption/source, probe cart, observed result, Pico-8
  version/platform, status. Probe carts live in fixtures. Seed topics: exact
  character limit and what counts (comments, whitespace, CRLF/LF, trailing
  newline, `-->8` markers, include-line replacement, non-ASCII/P8SCII glyphs,
  NULs); token-counting quirks (negative/complemented literals, strings,
  brackets, `?`, compound assignments, number literal forms, `//` comments,
  bitwise/rotation/floor-division ops); identifier case normalization and
  glyph identifiers; `#include` syntax/indexing/nesting edge cases; shorthand
  and section-layout acceptance boundaries. Only items needed for a phase's
  exit criteria block that phase.
- **Fixture conventions:** `testdata/` subdirectories by purpose (e.g.
  `carts/`, `counting/`, `parser/`, `includes/`), with fixture `.p8`/included
  files plus a JSON metadata sidecar (name, description, tags, source/origin,
  author/URL, license/attribution, Pico-8 version and capture platform,
  expected tokens/chars, optional raw `INFO` output, notes). Prefer small
  original synthetic probe carts; include third-party carts only when licenses
  permit redistribution; golden outputs live alongside.
- **Spec organization and "good enough" bar:** living specs live in
  `docs/specs/` (e.g. `dialect.md`, `counting.md`, `cart-format.md`,
  `config.md`, `types.md`, `workspace.md`, `formatting.md`), with
  `docs/PROTOCOL.md` for the custom budget hook. Shared template: scope,
  normative rules, examples, edge cases/quirks, oracle evidence/fixture links,
  open unknowns, status (`draft`/`provisional`/`stable`), target Pico-8 version
  (0.2.7). A spec is good enough for a phase when the normative rules needed
  for that phase's exit criteria are written and backed by manual/z8lua/
  fixtures, and remaining unknowns are listed as probe tasks that do not affect
  the phase's exit criteria. Specs are updated whenever fixtures reveal new
  behavior.
- **Bootstrap tooling and CI baseline:** Go from the existing `mise.toml`;
  require `gofmt`, `go vet`, `go test -race ./...`; use a `mise` task or
  Makefile for common commands. Baseline CI (GitHub Actions if GitHub is the
  host): build, tests, and vet on Linux plus a cross-compile smoke check for
  the other target OS/arch pairs; build a placeholder `cmd/picolsp` so version
  and link paths are exercised from day one. Defer `golangci-lint`, security,
  and SBOM tooling to Phase 8 unless adopted earlier as an optional aid.

### Remaining open items (post-execution)
- CI baseline: `.github/workflows/ci.yml` (`test`, `cross-build`) passes on
  PR #1 (including LSP spike tests) and local `mise run check`/`cross` pass;
  the post-merge `main` run occurs on merge.
- **LSP spike outcome (resolved):** primary `go.lsp.dev/protocol v1.0.1` +
  `go.lsp.dev/jsonrpc2 v1.0.1` (+ `go.lsp.dev/uri v1.0.1`) accepted; Go test
  client and Neovim 0.13.0 headless client pass; fallback not triggered.
- **Oracle scripted-capture outcome (resolved):** no reliable headless/CI
  capture (`pico8 -x` lacks `INFO` output); desktop GUI automation is
  possible locally but environment-specific; manual `INFO` capture remains
  the baseline. Fixture `testdata/includes/basic/` captured from PICO-8
  0.2.7 (`43` tokens, `282` chars, `206` compressed).
- Empirical outcomes from remaining quirk probe rows (`quirks.md` seeded;
  rows stay `open` until probed, starting in Phase 1).
- Per-phase spec readiness assessed against the "good enough" bar as each
  phase begins.

---

## Phase 1 — Pico-8 language front end

**Status:** Implemented — front end, counters, token CLI, probe results, and
flat/raw probe fixtures complete (full cart acceptance corpus and cart-aware
benchmarks belong to Phase 2 assembly); see
[`docs/specs/PHASE_1.md`](specs/PHASE_1.md) §11 for implementation record and
probe/benchmark results.

**Goal:** A reliable pure-Go Pico-8 lexer, lossless CST, error-tolerant parser,
and exact token/character counters.

### Deliverables / scope
- **Lexer and lossless CST:** Pico-8 tokens, operators, and shorthands per the
  dialect spec; comments, whitespace, `-->8` tab markers, and other trivia
  preserved; byte offsets/spans for every token and node.
- **Exact token counter and character counter:** implemented against the
  counting spec; run on the lexer/assembled code text and work independently of
  parse success (incomplete code still yields counts).
- **Error-tolerant parser:** recursive-descent/Pratt parser with
  statement-boundary recovery, no panics on malformed input, and syntax
  diagnostics with precise spans. The tree/accessors must be suitable for
  later analysis, type checking, and formatting.
- **CLI counting utility:** count code text (cart-aware output arrives with the
  cart model in Phase 2).
- **Conformance and robustness assets:** golden counting fixtures with expected
  counts recorded from real Pico-8 `INFO`, parser-acceptance fixtures of valid
  flat code plus minimal raw quirk probe carts, unit tests, Go fuzz targets
  for lexer/parser, and max-size synthetic flat-input benchmarks.

### Exit criteria
- Counts match all golden fixtures, including the tricky cases captured in the
  spec.
- Valid parser corpus fixtures parse with zero syntax errors (full cart
  acceptance corpus is Phase 2 work); malformed/partial inputs never panic
  and still produce defined counts and useful errors.
- Fuzz targets run clean; lexer/parser/benchmarks are tracked.
- Counting and parse APIs are documented and usable without LSP concerns.

### Decisions recorded
- **Dialect scope and shorthand representation:** model Pico-8 0.2.7's actual
  grammar directly on z8lua (Pico-8 0.2.6+ no longer uses a regex
  preprocessor; code runs through z8lua's modified Lua 5.2 implementation
  as-is). Shorthands are native tokens/grammar productions in a lossless CST
  preserving original source spelling with no desugaring in the tree; helper
  APIs may expose normalized semantics. The dialect spec enumerates every
  construct (single-line `if`/`while`, `?`, `!=`, `//` comments, compound
  assignments, bitwise/rotation/logical-shift/floor-division operators, unary
  `@`/`%`/`$` memory operators, hex-fractional/binary literals, P8SCII
  escapes, Lua 5.2 features, etc.) against z8lua + probes. `#include` is
  Phase 2 source assembly; `-->8` is comment trivia.
- **Identifier and text rules:** preserve raw token spelling in the lexer/CST
  (never lowercase/normalize at lex time); apply Pico-8's identifier rules in
  a dedicated normalization/semantic layer determined by probes (uppercase/
  case-folding behavior, whether P8SCII/Unicode glyphs are valid identifier
  characters). Strings/comments are lexed as UTF-8; P8SCII escapes are string
  content, not identifier characters.
- **Character counting:** dedicated counter matching Pico-8 `INFO` character
  counts on flat assembled code, driven by fixture-backed rules and
  independent of parsing. Rules to pin via probes: effective limit, comments/
  whitespace, LF/CRLF/bare CR, trailing newline, `-->8` marker/tab-name
  comments, include-line replacement and newlines, UTF-8 bytes vs characters
  for Unicode/P8SCII glyphs, embedded NULs/invalid bytes. Kept separate from
  token counting.
- **Token counting and numeric literals:** lexer emits raw tokens with spans;
  parser builds expression nodes separately; a dedicated counting pass over
  the token stream applies Pico-8's counting rules with contextual literal
  folding (unary `-`/`~` on numeric literals, strings = 1 token, opening
  brackets count / closing free, free punctuation/`local`/`end`, etc.) and
  works on incomplete code independently of parse success. Disputed rules
  (compound-assignment weight, exponent literals, whitespace around unary
  sign, unterminated tokens, etc.) are resolved via quirk probes/fixtures.
  Counting returns per-token contributions with spans for Phase 2 aggregation.
- **Grammar and syntax-error threshold:** exact 0.2.7 grammar is normative;
  the parser accepts a tolerant superset with recovery at statement
  boundaries. Recovery nodes do not automatically emit diagnostics; syntax
  diagnostics fire only for constructs definitively rejected by Pico-8
  0.2.7, verified through probes/fixtures. Edge cases (line-bounded shorthand
  `if`/`while` and `else` attachment, `do` in place of `then`, `?` placement,
  `%`/`~` operator roles, `//` vs `\`, number-adjacent identifiers, exponent
  literals, labels/`goto`, table-call syntax) get accept/reject fixtures.
- **Corpus and provenance:** commit original synthetic fixtures covering every
  rule/edge case (JSON sidecars, repo license, tagged to spec sections), plus
  a small curated set of real carts only when their licenses permit
  redistribution (URL, author, license, Pico-8 version/platform recorded).
  Do not commit Pico-8 bundled demos or unlicensed carts. Provide an optional
  local/external corpus runner for user-supplied directories (not checked in);
  failures get reduced to new synthetic fixtures. Counting fixtures carry
  oracle `INFO` values; parser-acceptance fixtures carry an "expect zero
  syntax errors" marker.
- **Front end / source assembly boundary:** dialect-pure front-end API
  (`Parse(flatSource []byte) -> tokens, lossless CST, diagnostics, counts`)
  with flat byte offsets; no filesystem, cart, include, or LSP types. Phase 2
  builds the assembled buffer (tab concatenation, `#include` replacement,
  newline rules), owns the source map segments mapping flat spans to original
  files/tabs, and emits cart/include structural diagnostics. `-->8` remains
  ordinary comment trivia in the CST; tab semantics live in Phase 2's source
  map. Standalone `.lua` and unit tests use an identity single-segment map.
  Token/char results include spans so Phase 2 can attribute totals to tabs and
  included files.

### Remaining open items
- All Phase 1 probe rows (`CHAR-002`..`CHAR-008`, `TOK-001`..`TOK-010`,
  `ID-001`..`ID-004`, `NUM-001`..`NUM-004`, `SYN-001`..`SYN-008`) are
  recorded in `quirks.md`; `CHAR-006` and the `INC-*`/`CART-*` rows are now
  verified and recorded in Phase 2.
- Synthetic counting/parser acceptance, rejection/recovery golden fixtures, and
  raw loader/identifier probe fixtures under `testdata/quirks/` are committed
  and byte/slug-validated; a small curated set of permissively licensed real
  flat `.lua` sources remains optional (external corpus runner is env-gated and
  not in CI).
- CST/parser APIs and invariants are implemented and documented in
  `docs/specs/PHASE_1.md` §4/§11; the precedence table and diagnostic rules
  are documented in `dialect.md`/§4.1 and §4.3 (message wording is finalized
  in parser tests); external corpus/benchmark comparison continues as Phase 8
  hardening.

---

## Phase 2 — Cart model, source assembly, and budget feedback

**Status:** Implemented — cart model, include assembly/source maps, stdio LSP
server, budget diagnostics/code lens/hover, configuration foundation,
workspace snapshots/discovery, cart-aware CLI, probe results, fixtures, and
tests/benchmarks (see [PHASE_2.md](specs/PHASE_2.md) §12).

**Goal:** The first usable LSP: understand `.p8` carts and includes, expose
exact cart budgets through diagnostics, code lens and breakdowns, and provide
configuration and workspace basics.

### Deliverables / scope
- **Lossless `.p8` cart model:** header, sections, `__lua__` regions, and
  `-->8` tabs; conservative structural diagnostics for cart problems affecting
  code; code-focused, byte-preserving treatment of non-code sections; tolerant
  handling of older format versions; clear handling of unsupported binary cart
  formats.
- **Source assembly:** resolve `#include` (`.lua`, `.p8`, `.p8:N`; relative to
  the cart, non-recursive; diagnostics for missing/nested/invalid includes),
  build the virtual assembled program, and maintain bidirectional source maps
  between assembled offsets and real file/tab positions. Support standalone
  `.lua` as its own unit when explicitly configured.
- **LSP server foundation:** stdio server on `go.lsp.dev/protocol`, lifecycle,
  capabilities, full document sync, workspace folders, UTF-8-preferred/UTF-16
  position encoding conversion, immutable per-version analysis snapshots,
  logging, and a headless LSP integration test harness.
- **Budget feedback (standard LSP):** cart totals for tokens and characters,
  per-tab and per-file contribution breakdown, warning/over-limit diagnostics
  anchored on the cart document with related information, code-lens summary,
  hover/command detail, syntax diagnostics wired for cart and included files,
  live updates on contributor edits, and code-only text-edit mapping.
- **Configuration foundation:** pull settings via `workspace/configuration`,
  optional workspace-root `.picolsp.json`, precedence (defaults < file <
  editor settings), JSON schema, file watching/validation, graceful error
  handling, and the config knobs needed now (standalone `.lua` globs,
  workspace excludes, budget thresholds/toggles, code-lens visibility).
- **Workspace cart discovery skeleton:** find `.p8` carts in workspace folders
  respecting excludes; track open documents vs on-disk files. Full workspace
  indexing waits for Phase 5.

### Exit criteria
- Server runs over stdio and passes integration tests for initialize, open/
  change/close, diagnostics, code lens, and breakdown.
- Budget counts match fixtures through cart tabs and includes; editing an
  included `.lua` updates the cart's diagnostics and summary; code-only edits
  provably leave non-code bytes untouched.
- Configuration precedence, `.picolsp.json` reload, and invalid-config handling
  work; malformed carts never crash the server.
- The server can be tried in a real editor via manual LSP setup for early
  dogfooding.

### Decisions recorded
- **Cart tolerance and structural diagnostics:** use a Pico-8-tolerant
  lossless cart model. First header line should contain `pico-8 cartridge`
  (absence → Warning); second line parsed best-effort for `version N` but not
  required. Recognize known section delimiter prefixes at line start with
  arbitrary order/repetition/omission preserved; trailing junk after a
  delimiter tolerated. Model all `__lua__` regions in file order (multiple
  code regions supported); non-code sections opaque and byte-preserved. Other
  conservative diagnostics: missing `__lua__` → Warning (code features
  disabled); header version newer than known 0.2.7 formats → Hint/Warning with
  best-effort parsing. Duplicate/non-code sections and unknown text outside
  code stay silent unless probes show Pico-8 rejects them. Structural quirks
  are never Errors; asset payloads are never validated.
- **`#include` syntax and resolution:** Pico-8-compatible textual includes:
  `.lua`, `.p8` (all code), and `.p8:N` (0-based single tab per probe).
  Probe-pinned grammar: optional leading spaces/tabs, lowercase `#include`
  only, spaces-only separator, filename remainder trimmed of trailing
  spaces/tabs (interior spaces preserved; quotes/trailing comments literal),
  recognized only in normal Lua lexical context (not inside strings/comments).
  Resolve relative to the cart directory using host filesystem semantics,
  read-only, `..` allowed (no workspace sandbox); workspace excludes affect
  discovery only, never explicit includes.
  Non-recursive: an include inside included content is not expanded and emits
  an Error at that line in the included source; self-include behaves the same.
  Repeated top-level includes are allowed and expanded/counted each time.
  Missing, unreadable, invalid-tab, or unsupported-format includes emit an
  Error on the directive line and are treated as empty content.
- **Source assembly and position mapping:** build a flat assembled code buffer
  plus a bidirectional segment source map. Tabs are concatenated and include
  lines replaced in place; exact byte semantics (directive newline removal,
  inserted newlines, trailing newline, CRLF, tab markers) are pinned by
  probes/fixtures, and synthetic bytes with no origin are supported by the
  map. Segments carry `{flatStart, flatEnd, sourceURI, sourceStart, kind}`
  (code / include / tab marker). Diagnostics, definitions, and completion
  targets in included code map to the real `.lua` or `.p8` tab; only
  directive-level errors (missing file, nested include, invalid tab) anchor
  on the directive line. `-->8` markers remain comment trivia in the flat
  buffer; tab boundaries live in the cart/source map, and tab/include
  contributions to Pico-8 `INFO` character counts are fixture-verified.
  Budget counts compute on the flat buffer. Core offsets are bytes with LSP
  UTF-16/UTF-8 conversion at the protocol boundary. All edits stay in
  original documents' code regions; edits in included files trigger cart
  reanalysis.
- **Budget anchoring, refresh, and messages:** code-lens summary and budget
  diagnostics anchor on the first `__lua__` delimiter line (line 1 for
  standalone `.lua`). Empty `__lua__` still shows a `0 / limit` lens; missing
  `__lua__` shows no budget lens; multiple code regions anchor on the first
  `__lua__` line with totals spanning all regions. At most one budget
  diagnostic per metric per cart: Error when `used > limit`; otherwise
  Warning when usage reaches the configurable threshold (default 90%,
  evaluated per metric). Stable codes `token-threshold`, `token-limit`,
  `char-threshold`, `char-limit`; messages include used, limit, and
  overage/remaining; `relatedInformation` points to the largest contributing
  tabs/included files (capped). Lens shows used/limit tokens and characters;
  hovering the anchor line returns a Markdown breakdown sorted by
  contribution. Structured plugin/status data stays under the optional budget
  protocol finalized in Phase 7. Recompute on any cart/contributor change,
  republish cart diagnostics, and request `workspace/codeLens/refresh` when
  supported (otherwise recompute on next request). Included `.lua` files get
  an informational code lens listing parent cart totals and their own
  contribution, without duplicating budget diagnostics, updating when include
  relationships change.
- **Workspace discovery, excludes, and open buffers:** scan workspace folders
  recursively for `.p8` on initialize/folder changes (bounded, cancellable).
  Skip dot-prefixed/hidden directories and `workspace.exclude` globs; do not
  traverse directory symlinks inside the tree (an explicitly configured
  workspace-root symlink is resolved); canonicalize and dedupe paths so nested
  roots scan once. Open documents overlay on-disk content for analysis and
  opened `.p8` files are tracked even outside workspace roots or matching
  excludes; non-`file` documents (`untitled:`) are inert overlays in Phase 2
  (no analysis/features or relative include resolution). Excludes control
  discovery only. Watch and
  reload `.picolsp.json`; full disk-watcher invalidation and hardened
  multi-root precedence wait for Phase 5.
- **Standalone `.lua` behavior:** explicit opt-in only (config globs or
  `pico8-lua` language ID, never content sniffing). Treat as a single-file
  cart-like unit with no `__lua__` header: own budget lens/diagnostics
  anchored at the top of the file, same fixed limits and thresholds; resolve
  `#include` relative to the file's directory under the same non-recursive
  rules (Phase 2 probe `INC-007` confirmed PICO-8 expands includes in
  `.lua`-as-cartridge mode). If a configured
  `.lua` file is currently included by a discovered cart, analyze it only in
  those cart contexts for budget/diagnostics rather than also as an
  independent budget unit.
- **Binary cartridge formats:** `.p8.png` and `.p8.rom` are not registered or
  claimed by the server/editor integrations. If one is opened anyway, detect
  it as binary by extension and publish a single Warning at the top of the
  document ("PicoLSP supports text `.p8` cartridges only; `.p8.png`/`.p8.rom`
  are not supported"), perform no parsing or features, clear on close, and
  log once. Never feed binary bytes to the lexer; decoding remains out of
  scope.
- **Workspace indexing scope for Phase 2:** keep only a lightweight registry:
  canonical cart registry, include graph (cart → included files/tabs and
  reverse file → parent carts), per-folder config basics, open-document
  overlay, and per-cart analysis caches (assembled buffer, token/char counts,
  diagnostics/lens data). No cross-cart symbol/type index, references/rename
  backends, background indexing with progress, general disk watchers, or full
  multi-root precedence yet (Phase 5). Closed included files are read during
  assembly; changes to open buffers trigger reanalysis; `.picolsp.json` is
  watched.
- **Configuration schema baseline:** one JSON schema shared by `.picolsp.json`
  and the LSP settings section (section name `picolsp`), with stable
  namespaces: `files`, `workspace`, `budget`, `metaFiles` (Phase 4),
  `diagnostics`, `experimental` (custom budget notification, Phase 7).
  Unknown keys warn via log/notification (not fatal); invalid values fall back
  to defaults. Active keys for Phase 2: `files.standaloneLuaGlobs` (default
  `[]`), `workspace.exclude` (globs; hidden directories excluded by default),
  `budget.warningThreshold` (percent, default `90`, applied separately to
  tokens and characters), `budget.warnings` (default `true`),
  `budget.codeLens` (default `true`), `diagnostics.severities` (code →
  severity/off; Phase 2 supports the four budget codes). `metaFiles` and
  `experimental.budgetNotifications` are reserved/inactive until their
  phases.

### Remaining open items
- Phase 2 probe gates resolved: `INC-001`..`INC-008`, `CART-001`..`CART-005`,
  and `CHAR-006` are recorded in [quirks.md](specs/quirks.md) and backed by
  `testdata/carts/`/`testdata/includes/` plus unit/LSP/CLI tests.
- Spec/implementation details finalized in [PHASE_2.md](specs/PHASE_2.md):
  diagnostic codes/messages, related-information top-5 cap, threshold math,
  schema location/validation, publication/refresh fallback, and CLI JSON.
- Deferred to later phases: broader disk watchers/workspace indexing (Phase 5),
  editor plugins/optional custom budget protocol (Phase 7), compressed-size
  and CI benchmark regression gates (Phase 8).

---

## Phase 3 — API catalog and core language intelligence

**Status:** Implemented — embedded PICO-8 0.2.7 catalog, shared LuaCATS
foundation, symbol analysis, completion/hover/signature help/definition/
document symbols, API-* probe results, golden fixtures, and tests/benchmarks
complete (see [PHASE_3.md](specs/PHASE_3.md) §11).

**Goal:** Everyday editing intelligence: Pico-8 API-aware completion, docs,
signatures, and symbol navigation across a cart and its includes.

### Deliverables / scope
- **Embedded Pico-8 0.2.7 API catalog** authored as hand-curated LuaCATS
  definition files: functions, signatures (optional/vararg parameters, multiple
  returns), coroutine helpers, callbacks, constants/pseudo-enums, original
  concise summaries plus manual links (API-001 confirmed PICO-8 0.2.7 has no
  string methods or string metatable; string-receiver members return empty).
  Includes catalog
  loader, validation tests, and the per-Pico-8-release update checklist.
- **Symbol analysis over the assembled program:** lexical scopes, locals,
  parameters, globals, functions, table members discoverable from literals/
  assignments/`function tbl.field` forms, API globals and shadowing rules;
  document symbols/outline; cross-tab and include-aware symbol resolution.
- **LSP features:**
  - Completion for API and user-defined symbols (with docs, signatures,
    snippets), respecting the assembled cart scope.
  - Hover for API docs/signatures and user symbols.
  - Signature help for API functions.
  - Go-to-definition for locals, globals, functions, and static table members
    across tabs/includes.
  - Document symbols and syntax diagnostics fully wired for all cart/include
    code.
- Unit/integration tests and snapshots for each feature, plus baseline
  benchmarks.

### Exit criteria
- Completion, hover, signature help, go-to-definition, and document symbols
  pass integration tests on multi-tab carts with includes.
- Catalog validation confirms complete coverage of the documented Pico-8 API;
  no stock Lua globals are offered.
- User-defined symbols resolve correctly across include and tab boundaries.
- Performance stays within the benchmark envelope established in Phase 2.

### Decisions recorded
- **Catalog authoring conventions:** LuaCATS definition files are the single
  source of truth for signatures, types, and doc comments, accompanied by a
  small validated JSON catalog manifest for catalog-only metadata (category/
  grouping, manual URL/anchor, callback flag, variable-return metadata,
  optional sort hints). Optional/variadic parameters use pinned LuaCATS/LuaLS
  syntax; `@overload` is used only when a single optional/union signature
  cannot express the behavior. Fixed multiple returns use one `@return` per
  value in order; variable return arity is manifest-backed. Callbacks
  (`_init`, `_update`, `_update60`, `_draw`) are declared with a `callback`
  marker so completion can suggest them and symbol resolution lets users
  define/override them. API-001 verified 0.2.7 has no string metatable,
  `string` global, or colon string methods; `string` remains a type-only class
  and string-receiver member completion returns no items (loader support for
  future string-method catalogs remains validated). Pseudo-enums/numeric codes use
  `@alias` literal unions (namespaced alias names such as `pico8.stat`) with
  code meanings in docs; no named runtime constants invented. Validation
  rejects symbols missing required metadata or manifest keys with no matching
  symbol.
- **Catalog review and verification workflow:** schema/validation tests
  (unique names, kinds, signatures, original concise summary, category, manual
  link, manifest/definition matching, alias references, callback shape,
  string-method loader validation), a golden coverage checklist derived from the manual's API sections
  (including stat codes, `extcmd` commands, button ids, colors), empirical
  probes against real Pico-8 0.2.7 for ambiguous optional-arg defaults, return
  arity/types, accepted argument shapes, callback names, and string-method
  availability (API-001 recorded no string methods; recorded in manifest/probe
  checklist, never CI), 1–3 sentence original doc
  summaries + manual links, per-entry review checklist, and the per-Pico-8
  release update checklist. Example snippets parse in Phase 3 and type-check
  once Phase 4 exists.
- **Symbol semantics:** one flattened chunk with ordinary Lua lexical scoping
  for locals/params/blocks in source order; tabs and `#include` boundaries are
  textual only and never introduce scopes. Locals are visible only after
  declaration (`local function f` sees itself); globals and built-ins resolve
  regardless of textual order. User globals/functions with an API name shadow
  the built-in for that cart (built-in remains fallback); redefining API names
  or callbacks never diagnoses; duplicate user globals merge definitions;
  locals/params shadow outer locals/globals. Static member collection covers
  table literals (`{a=1, ["b"]=2}`), static assignments (`t.a=...`,
  `t["a"]=...`), and `function t.a()`/`function t:a()` (recording member `a`
  plus implicit `self`); dynamic keys and metatable `__index` are not guessed;
  unknown tables stay open. Aliases resolve only the variable binding (no
  transitive inference until Phase 4). Go-to-definition returns multiple
  locations for repeated global/field assignments; inner bindings win for
  shadows. Document symbols describe symbols physically in the requested
  document; `.p8` outlines group symbols by tab (tab name from its leading
  comment or `Tab N`), and symbols in included files appear in their own
  documents' outlines.
- **Completion behavior:** `.` and `:` are trigger characters for member
  completion; known static table receivers offer their members while known
  string receivers offer no members/methods in 0.2.7 (API-001), unknown
  receivers return no suggestions (never leak globals), and
  globals/keywords are never offered after `.`/`:`. Candidates are locals/
  params in lexical scope, receiver members, all cart globals/functions
  (including later declarations), built-in API + callbacks, and keywords;
  completion is suppressed inside comments, strings, and non-code cart
  sections. Ranking via `sortText`/`filterText` with correct replacement
  ranges: locals/params → receiver members → cart globals → built-in API →
  keywords/snippets; alphabetical ties. Matching follows probe-derived
  identifier case rules; inserted API names are canonical lowercase. API items
  show kind, signature detail (optionals/varargs), Markdown summary + manual
  link, and insert plain identifiers (no surprise parentheses); callbacks are
  completable function definitions; user items carry kind/signature/Phase 3
  docs. Symbol insertion stays plain; small curated keyword/control-flow
  snippets (and optionally explicitly curated API call templates) are
  provided; signature help handles parameter guidance. Full completion items
  are returned directly (no lazy resolve); `isIncomplete: false` in
  single-document context.
- **Go-to-definition targets:** Phase 3 returns source locations for user
  symbols only; built-ins return no location (hover/completion carry docs and
  a clickable manual URL; virtual API documents are a possible future plugin
  enhancement). Locals/params resolve to their unique declaration token range;
  globals/functions/table members return all static definition sites
  (`Location[]`, sorted/deduped); innermost lexical binding wins for shadowed
  names; dynamic/unknown targets return null. Definitions in included files
  map back to origin locations: `.lua` files to that file; included `.p8`
  (all tabs or `.p8:N`) to the origin cart's matching tab/`__lua__` offset via
  the source map. Duplicate expansions of the same physical definition dedupe
  to one location; targets may be unopened files; non-code sections are never
  targets. Definition on an `#include` filename jumping to the included
  file/tab is an optional nice-to-have.
- **Hover before the type model:** add a lightweight leading-comment/
  LuaCATS-tag scanner in Phase 3 (shared with Phase 4's annotation parser)
  that extracts doc text and recognized tags for display only, with no type
  checking/inference or diagnostics. API hover shows signature, original
  summary, manual link, and enum/code notes for pseudo-enums. User hover shows
  symbol kind, declaration snippet or syntactic function signature, definition
  location, and formatted doc comments/tags (resolved types arrive in Phase
  4). Unknown tags display gracefully; hover fires only on relevant
  identifiers/keywords, not whitespace/strings/non-code sections, and returns
  none for unknown/dynamic symbols. Supports and signature help share these
  displays.

### Remaining open items
- Resolved during Phase 3 implementation (see [PHASE_3.md](specs/PHASE_3.md)
  §11): `API-001`..`API-005` probe results recorded in `quirks.md`; full
  manual coverage/catalog manifest/coverage checklist and original summaries
  committed under `internal/catalog/data/` and `testdata/catalog-coverage.txt`;
  pinned LuaCATS/LuaLS subset and manifest fields recorded in
  `catalog-workflow.md`/`types.md`; completion filtering/replacement ranges,
  snippet set, hover formatting, and `#include` filename definition decided
  and tested.
- Deferred to later phases: full LuaCATS type checking/inference/user meta
  files (Phase 4), workspace-wide references/rename/workspace symbols
  (Phase 5), semantic tokens/formatting/code actions (Phase 6), plugins
  (Phase 7), release/update workflow automation (Phase 8).

---

## Phase 4 — LuaCATS annotations, type system, and type checking

**Status:** Implemented — annotation/type parser, type model/checker,
diagnostics/config/directives, meta files/precedence/conflicts, shared-`.lua`
aggregation, type-aware tooling, META-* probes, fixtures, tests, and
benchmarks complete (see [PHASE_4.md](specs/PHASE_4.md) §10 and
[types.md](specs/types.md)).

**Goal:** Full LuaCATS-aware type checking with inference on by default,
powering type-aware completion/hover/signature help and user meta definitions.

### Deliverables / scope
- **LuaCATS parser and attachment:** supported initial annotation subset,
  comment-to-declaration attachment, annotation model, low-severity diagnostics
  for malformed recognized annotations, silent handling of unknown tags, and
  `---@diagnostic` suppression directives.
- **Type system:** Pico-8 primitives (single fixed-point `number`, `string`,
  `boolean`, `nil`, `table`, `function`, `thread`), literal types, unions/
  optionals, aliases/enums, classes and fields, table shapes, function types
  (optional/vararg/multiple returns), overloads, generics, and `any`/unknown.
- **Inference and checking:** expressions, assignments, table constructors,
  calls (including `self`/colon methods), and returns; annotations guide or
  override inference; balanced diagnostics with stable codes, default
  severities, category configuration, and suppression; permissive handling of
  metatables/dynamic tables/unknowns.
- **Type-aware tooling:** hover displays resolved types, completion uses
  inferred types and annotated class members, signature help uses annotated
  signatures.
- **User meta definitions:** configured `---@meta` stub files analyzed outside
  cart budgets, injected into cart contexts, with predictable precedence and
  conflict diagnostics.
- **Verification:** annotation/type tests, meta-file tests, catalog type-check
  suite, false-positive regression corpus over valid carts, and performance
  benchmarks.

### Exit criteria
- Type system and catalog suites pass; meta files load, scope, and conflict-
  report correctly.
- Type diagnostics are on by default with the agreed category defaults,
  tunable via config, suppressible via `---@diagnostic`, and produce no
  unexpected errors on the valid-cart corpus.
- Type-aware completion, hover, and signature help respond to inferred and
  annotated types; malformed annotations degrade gracefully without breaking
  other features.
- Max-size-cart performance is acceptable within benchmarks.

### Decisions recorded
- **Initial LuaCATS subset, semantics, and reference:** pin a concrete
  LuaLS/LuaCATS release/docs snapshot in the spec (record version/commit and
  any deliberate deviations); support a documented initial subset and expand
  in stages; unknown tags stay comments and are silently ignored. Initial
  tags: `@class` (optional parent), `@field`, `@type`, `@alias`, `@enum`,
  `@param` (optional/vararg per pinned syntax), `@return` (repeated,
  positional), `@overload`, `@generic` (type parameters with simple
  constraints), `@vararg`, `@deprecated`, `@meta`, `@cast`, `@diagnostic`.
  Type expressions: primitives (`nil`, `boolean`, `number`, `string`,
  `table`, `function`, `thread`, `any`, `unknown`), literal types, arrays,
  unions, optionals, table/record shapes, function types with multiple
  returns, named classes/aliases, generic parameters. `@class` declarations
  merge additively; `@overload` signatures are tried alongside the primary
  signature; `@deprecated` marks hover/completion and optional diagnostics;
  `@cast` overrides/narrows a variable's type from that point per pinned
  LuaLS semantics; `@enum` follows LuaLS's enum-table model while catalog
  pseudo-enums remain literal-union aliases. Deferred: `@module`, `@package`,
  `@source`, `@operator`, visibility tags, `@see`, `@nodiscard`, inline
  `--[[@as T]]` casts.
- **Inference rules and limits:** analysis unit is the assembled cart chunk
  per cart context with ambient meta/catalog definitions. Two-pass top-level
  collection (global declarations, annotations, function signatures) resolves
  globals/forward calls regardless of textual order; locals stay lexical.
  Bottom-up expression typing plus top-down expected types where an
  annotation/target exists (assignments, annotated params/returns, table/
  function literals). Locals, assignments, table constructors, calls,
  `self`/colon methods, and returns are inferred. Unannotated parameters are
  `any` (no call-site parameter inference). Return types come from
  annotations if present, otherwise inferred from returned expressions
  (positional multiple returns; parenthesized calls truncate to one value;
  varargs `any` unless catalog/meta metadata refines them). Annotated
  recursion is checked against annotations; unannotated recursion falls back
  to `any` while unresolved (bounded isolated prepass handles forward chains).
  Multiple assignment/returns match
  positionally, missing positions become `nil`, extras follow Lua semantics.
  Unions distribute over operations; narrowing is limited to cheap local
  cases (truthiness removing `nil`/`false`, `== nil`/`~= nil` tests on
  locals), with no loop/closure/alias flow analysis. `function T:m(...)` in a
  known class/table context gets implicit `self: T`; colon calls check
  receiver against `self`; `@class` values are closed to declared fields,
  inferred table literals are open shapes; fields added by static assignment
  open the shape. No integer/float split or fixed-point range checks.
  Unknown/error types become `any`/error and suppress cascades.
- **Type-diagnostic categories and policy:** each category has a stable code
  (aligned with LuaLS names where sensible), default severity, message with
  expected/actual types and symbol names, and `relatedInformation` pointing
  to the expectation's declaration/annotation. Proposed defaults:
  `param-type-mismatch` Error; `missing-parameter` Error;
  `redundant-parameter` Warning; `return-type-mismatch` Error;
  `assign-type-mismatch` Error (includes incompatible initializers and
  missing required class fields); `operator-type-mismatch` Error;
  `not-callable` Error; `not-indexable` Error; `unknown-field` Warning;
  `undefined-global` Warning; `cast-type-mismatch` Warning; `deprecated` Off
  by default; `type-declaration-conflict` Warning. A **definite mismatch**
  exists when both expected and actual types are concrete after erasing
  `any`/unknown/error and actual is not assignable under structural rules
  (literals → base types, member-wise union checking, optionals include
  `nil`, width subtyping for tables/classes, specified function
  variance). If either side is `any`/unknown/error, stay silent; on error
  bind an error type to suppress cascades. Every code is individually
  configurable via `diagnostics.severities` and suppressible with
  `---@diagnostic`; type diagnostics remain on by default.
- **Metatable typing and dynamic escapes:** recognize direct
  `setmetatable(t, mt)` when both types are statically known (propagating
  through simple locals/aliases) and attach the metatable type to `t`.
  `__index` table/class contributes declared fields to missing-field lookup
  (with `nil` appropriately); annotated `__index` function yields its return
  type for missing fields; unannotated/dynamic `__index` yields `any`.
  Known metatable types declaring a matching metamethod field (e.g.
  `__add fun(a: T, b: T): U`) allow the operator with result `U`; a known
  metatable lacking it gives `operator-type-mismatch`; unknown metatable is
  permissive. Unknown metatable/`__index`/operator uses (dynamic metatable
  argument, `rawset`, dynamic keys, unknown calls, load-like escapes) mark
  affected tables/types dynamic/open and fall back to `any` for members/
  operators, suppressing related errors. Pure primitive operations are
  checked strictly; table/class operators only with known metatable info.
  `@operator` remains deferred and can lower onto this mechanism later.
- **User meta files:** configured explicitly via `metaFiles` paths/globs
  relative to workspace root/config (no auto-discovery); workspace-folder
  scoped and applied to all carts and configured standalone `.lua` units in
  that folder; included `.lua` files inherit the cart's meta context. Meta
  files carry `---@meta`, are parsed for annotations/declarations only (stub
  bodies not checked), and never count toward cart token/character budgets.
  Precedence: built-in catalog < workspace meta files < inline cart
  declarations/annotations. Class/alias declarations merge additively;
  identical/redundant declarations merge silently; conflicting field types,
  alias redefinitions, or incompatible duplicates emit
  `type-declaration-conflict` (Warning) at the conflicting declaration.
  Inline cart declarations override/extend meta and built-ins predictably;
  overriding built-in names is allowed. Malformed annotations in meta files
  get the same `malformed-annotation` diagnostics when analyzed; meta files
  emit no runtime/syntax diagnostics for carts.
- **Shared `.lua` type diagnostics across carts:** publish syntax and type
  diagnostics on the `.lua` document aggregated across every discovered cart
  context that includes it; dedupe identical diagnostics; context-dependent
  ones add `relatedInformation` naming/linking the applicable cart(s).
  Context-independent syntax diagnostics appear once without attribution.
  Include-directive errors inside a `.lua` (e.g. nested include) are emitted
  on the directive line and attributed to the relevant parent cart(s).
  Recompute when any parent cart, meta file, config, or the `.lua` buffer
  changes. A configured standalone `.lua` included by any discovered cart is
  analyzed only in those cart contexts; when not included it forms its own
  context. `---@diagnostic` applies within the `.lua` file; cart-level budget
  diagnostics remain cart-document-only.
- **Pico-8 numeric literal forms:** reuse the Phase 1 PICO-8 numeric-literal
  parser for annotation type expressions (decimal integers/fractions,
  negative literals, hex with optional fractional part, binary, per the
  0.2.7 form set; no exponent literals unless probes show otherwise).
  Normalize literal types by numeric value so `1`, `1.0`, and `0x1` are the
  same literal type; literal types are assignable to `number`, `number` is
  not assignable to a literal. Out-of-range/unrepresentable values are not
  diagnosed (no fixed-point range/precision checks); parse failures become
  malformed-annotation diagnostics.
- **Annotation attachment, malformed recovery, and severity:** a contiguous
  block of `---` doc-comment lines immediately preceding a declaration/
  statement attaches to it per pinned LuaLS rules (locals/globals, function
  declarations, fields/table entries, `@type` before assignments); non-doc
  `--` comments or blank lines break attachment as specified. `@param`
  annotations match by parameter name (including `...`); `@return` positions are ordered;
  `@class` blocks merge additively. Standalone `---@diagnostic` comments
  (`disable`, `enable`, `disable-next-line`, `disable-line`, `all`,
  comma-separated codes) apply by file/region/line scope from their location
  to matching type/annotation diagnostic codes; unknown codes are ignored;
  budget/syntax diagnostics stay under their own config toggles. Malformed
  recognized annotations produce a configurable low-severity diagnostic
  (default **Warning**, code `malformed-annotation`), never an error; the
  malformed tag/type is skipped or best-effort as `any`/unknown without
  breaking other annotations or checking. Unknown tags stay silent for
  forward compatibility; comments remain preserved in CST/hover scanning.

### Remaining open items
- Resolved during Phase 4 implementation (see [PHASE_4.md](specs/PHASE_4.md)
  §10 and [types.md](specs/types.md)): pinned LuaLS commit
  `1d3993ba` and finalized grammar/semantics; `NUM-*`/`API-*`/`META-001`..
  `META-002` probes recorded (metamethod set, unsupported bitwise/bnot names);
  diagnostic spellings/default severities/message templates, overload
  selection, generic inference/constraints, assignability/variance, and
  directives fixed in `types.md`; `testdata/types/` fixtures,
  `testdata/meta/` workspace fixtures, false-positive corpus, catalog example
  suite, shared-`.lua` aggregation tests, max-cart/meta benchmarks; hover
  keeps Phase 3 docs plus resolved typed blocks, completion/signature details
  typed, and unopened meta files are publication targets for meta diagnostics.
- Deferred to later phases: workspace-wide index/references/rename/multi-root
  watchers (Phase 5), formatting/semantic tokens/inlay hints/code actions and
  quick fixes (Phase 6), plugins/custom budget protocol (Phase 7), release
  automation/CI benchmark gates (Phase 8).

---

## Phase 5 — Workspace intelligence and refactoring

**Status:** Implemented — workspace index, references, rename, workspace
symbols, file operations, multi-root/standalone globs, watchers, caching, and
benchmarks (see [PHASE_5.md](specs/PHASE_5.md) §10).

**Goal:** Cross-cart workspace awareness, safe refactoring, and multi-root
support.

### Deliverables / scope
- **Workspace-wide index:** all carts in workspace folders plus their include
  graphs; cross-cart relationships via `#include`; invalidation on edits,
  watchers, and config changes; disk vs open-buffer handling; background
  indexing with progress and cancellation.
- **Navigation and refactoring:** find references, rename (with prepareRename
  validation and conflict handling), workspace symbols, and cross-cart
  definition/references through `.p8`/`.p8:N` includes.
- **Multi-root workspaces:** per-folder `.picolsp.json` and settings,
  independent cart discovery/excludes, config reload, and consistent
  cross-root behavior.
- **Caching and performance:** index structures and caches appropriate for
  multiple carts and shared include files; benchmarks for realistic and large
  workspaces.

### Exit criteria
- References and rename work across tabs, included files, and carts, with
  conflict validation and tests.
- Workspace symbol search and cross-cart navigation return expected results
  for indexed carts and respect excludes/config.
- Multi-root configuration and file-watch invalidation work correctly; large
  workspace benchmarks and memory usage are tracked/accepted.

### Decisions recorded
- **Workspace index membership and include traversal:** index every `.p8`
  cart discovered under workspace folders (Phase 2 discovery/excludes) plus
  any opened `.p8` even outside roots/excludes, and configured standalone
  `.lua` files as their own contexts; unrelated `.lua` files are never
  indexed. Explicit `#include` targets are always resolved even in excluded
  dirs or outside the workspace root (read-only); that target joins the
  including cart's context but its directory is not scanned for extra carts
  unless inside a workspace folder. Shared `.lua` files stay one physical file
  analyzed per parent cart context; index stores per-context symbol data keyed
  by `(context, file)` and merges physical locations when reporting.
  `.p8.png`/`.p8.rom` are never indexed; untitled docs stay session-only.
- **File lifecycle, watchers, and include-graph updates:** open documents
  override disk content; closed files are read from disk and cached by content
  hash; `didClose` without save falls back to disk. Register
  `workspace/didChangeWatchedFiles` for `.p8`, `.lua`, and `.picolsp.json`
  under workspace folders; created/deleted/changed events add/remove/modify
  carts and include edges and reanalyze only affected contexts via the reverse
  dependency graph (cart → included URIs, URI → dependent carts/standalone
  units), coalescing bursts, cancelling stale work by document version, and
  clearing diagnostics for removed carts. Handle `workspace/didRenameFiles`/
  `didDeleteFiles` by updating the graph/index. Offer
  `workspace/willRenameFiles` to rewrite `#include` paths in affected carts
  via a `WorkspaceEdit` (code-region-only edits, preserving directive spelling/
  separators, recomputing relative paths, skipping/reporting conflicts);
  watcher events keep the index consistent if the client lacks file
  operations. Config reload invalidates affected roots/contexts incrementally
  by content hash.
- **Reference and rename boundaries:** scope-aware symbol identity per cart
  context (not text search). Locals/params resolve to their exact lexical
  binding respecting shadowing and update only occurrences of that binding in
  that context. Globals/functions share one namespace per cart context across
  its tabs/includes (not shadowed by locals); no relationships between
  unrelated carts even with identical names; cross-cart links exist only
  through `#include`. Table members/methods match by static table/class symbol
  and constant key occurrences (dot access, constant string bracket access,
  `function t.a`/`function t:a`, colon calls; colon vs dot call syntax updated
  accordingly); dynamic accesses (`t[k]`) are never guessed or renamed and
  documented as a limitation; unknown/dynamic receivers excluded. Field
  renames validate new name as a valid PICO-8 identifier and keep access forms
  valid. LuaCATS `@class`/`@alias`/`@enum` names form a separate type-level
  namespace; references/rename cover annotation references (`@type`,
  `@param`, `@return`, `@field`, `@cast`, `@generic`, etc.) within the
  compilation/meta scope, resolved by cursor context (`@` annotation vs code);
  overloads are not separate symbols (rename applies to the function
  symbol); `@generic` type parameters are local to their declaration. Built-in
  API/callback symbols may appear in find-references but rename rejects
  renamable built-ins; renaming a user global to an existing built-in API name
  is rejected (field names may match built-ins). `prepareRename` only on
  renamable occurrences and validates new name (PICO-8 identifier rules, not a
  keyword, no conflicting binding in the same scope/namespace) with clear
  refusal messages; `references` honors `includeDeclaration`; results
  deduped/sorted; edits non-overlapping and code-region-only.
- **Rename in shared `.lua` files across carts:** analyze the symbol in every
  parent cart context. If the declaration/occurrence resolves consistently,
  update the shared declaration plus every true reference across all parent
  carts (including `.p8` tabs and other included files), deduped to physical
  locations in one atomic `WorkspaceEdit`; shared locals declared in the
  `.lua` are one physical binding whose references in each including cart are
  updated. If the declaration/occurrence itself resolves differently across
  contexts (e.g. shadowed by a preceding local in one cart, different binding
  kind), refuse in `prepareRename` with a message naming the conflicting
  carts/contexts. Occurrences shadowed in one context are not edited there;
  never partial or ambiguous renames. For shared globals, include all true
  references in every parent context (including extra cart definitions/uses);
  if any context fails or edits conflict, refuse the whole rename. Edits in
  included `.p8`/`.p8:N` tabs land once in the origin cart's tab via source
  map; file renames use 5.2 file operations.
- **Workspace symbols:** include user-defined globals/functions, table/class
  members and methods, and LuaCATS `@class`/`@alias`/`@enum` declarations from
  indexed carts, configured standalone `.lua` units, shared includes, and
  configured user meta files (container names cart/file/meta file). Exclude
  locals/params, generic parameters, built-in catalog entries, anonymous/
  dynamic symbols, and non-code content. Shared files/symbols appear once per
  physical definition (deduped across parent carts); overloaded functions
  appear as one symbol. Match queries per PICO-8 identifier case rules
  (exact > prefix > substring), deterministic ordering by path/position/kind,
  return full `WorkspaceSymbol`/`SymbolInformation` locations, and cap result
  count (documented in spec).
- **Multi-root configuration and standalone `.lua` globs:** each workspace
  folder is an independent root with effective config defaults < folder
  `.picolsp.json` < folder-scoped LSP settings (user settings fill gaps; only
  the workspace-root `.picolsp.json` is read, no nested config). A file
  belongs to the workspace folder with the deepest matching root (nested/
  duplicate roots assign once, innermost wins); roots keep independent
  `metaFiles`, excludes, thresholds, and standalone globs. Cross-root symbol
  relationships exist only via relative `#include` resolution; workspace
  symbols merge across roots with physical dedupe. `files.standaloneLuaGlobs`
  uses standard glob patterns relative to the owning folder root, matches only
  non-excluded files (excludes win; open docs still analyzed via `pico8-lua`
  language ID); cart inclusion wins over standalone association; globs
  matching across roots resolve per owning folder; config reload adds/removes
  standalone contexts and reindexes.
- **Index invalidation, caching, and performance:** immutable workspace
  snapshots; per-file parse/CST cache keyed by content hash and per-cart
  assembled/analysis cache keyed by hashes of contributing files + config/meta;
  reverse include dependencies so a change reanalyzes only affected carts/
  standalone contexts. Prioritize open-document analysis; run full workspace
  warm-up in background with `$/progress` when supported, cancellable and
  restartable; coalesce rapid events; guard stale async results by document
  version. Source-mapped locations keep per-context results consistent.
  Benchmarks cover large workspaces with many carts/shared includes; persistent
  disk caches deferred until benchmarks justify them.

### Remaining open items
- Resolved during Phase 5 implementation (see
  [PHASE_5.md](specs/PHASE_5.md) §10 and
  [workspace.md](specs/workspace.md)): workspace-symbol cap/ranking,
  fixed refusal wording, include-path rewrite preservation/conflicts,
  annotation/class/alias/generic rename edges, verified `ID-*`/`INC-*` probe
  results, `testdata/workspace/` golden fixtures, watcher/file-lifecycle and
  progress/cancellation integration tests, cache eviction/content hashes,
  150 ms debounce, one shared `picolsp/index` progress token, and
  `internal/refactor` workspace/rename benchmarks.

---

## Phase 6 — Editor experience features

**Status:** Implemented — formatting, code actions, semantic tokens, inlay
hints, folding ranges, fixtures, tests, config/schema, benchmarks, docs, and
Neovim 0.13.0 headless verification complete (see
[PHASE_6.md](specs/PHASE_6.md) §10).

**Goal:** Complete the remaining broad-LSP editing features: semantic tokens,
folding ranges, inlay hints, formatting, and code actions.

### Deliverables / scope
- **Semantic tokens:** Pico-8-aware token legend and modifiers covering API
  names, locals, parameters, tables, types/annotations, etc., within code
  regions.
- **Folding ranges:** functions, blocks, long comments, `-->8` tabs, and
  cartridge sections (display-only).
- **Inlay hints:** inferred types (and any other agreed hint content),
  range-aware and configurable, with no edit or budget side effects.
- **Formatting:** document and range formatting for Lua code only, aware of
  Pico-8 shorthand, preserving `-->8` boundaries and never touching headers or
  asset sections.
- **Code actions / quick fixes:** safe fixes tied to diagnostics and
  annotations (scope finalized in the phase spec), with edits confined to code
  regions and never rewriting asset data.
- Snapshot and integration tests for every capability, plus real-editor
  checks.

### Exit criteria
- Every feature has tests and behaves correctly with config toggles/options.
- Formatting preserves token counts/semantics invariants and non-code bytes
  exactly; code actions apply cleanly without overlapping edits.
- Semantic tokens, folding, and inlay hints are verified in at least one real
  editor and via generic LSP clients.
- Diagnostics, completion, and type checking show no regressions.

### Decisions recorded
- **Formatting rules and shorthand handling:** whitespace/indentation-only
  formatter that never rewrites tokens or comments (token count guaranteed
  invariant; string/comment/identifier spelling preserved; no statement,
  line-break, or semicolon insertion/removal/reordering). Honor LSP
  `FormattingOptions` (`tabSize`, `insertSpaces`; default 2 spaces, no line
  wrapping) with one predictable spacing style otherwise and no custom style
  config. Pico-8 shorthand stays as authored (`?`, line-bounded single-line
  `if`/`while`, compound assignments, `!=`, `//` comments, memory operators,
  binary/hex/fixed-point literals); single-line shorthand bodies stay on one
  line with only horizontal spacing normalized. Comments/LuaCATS blocks,
  trailing comments, and blank lines are preserved verbatim, line structure is
  kept intact, trailing whitespace trimmed, and the document's final-newline
  state preserved. `-->8` marker lines stay at column 0 and reset indentation
  for the next tab; header, section delimiters, and non-code sections are
  never touched; edits are code-region-only.
- **Range formatting, line endings, and budget safety:** range formatting
  expands to the complete lines touched by the range, clamps to code regions,
  skips header/non-code, respects tab boundaries inside the range, and returns
  edits only there; empty/whitespace-only selections format the current line.
  Line endings are preserved exactly (per-line CRLF/LF, trailing newline, BOM;
  no normalization). Token count invariance is asserted in tests. If a cart or
  standalone unit was within limits before formatting and formatting would push
  its character count over the limit, refuse the request with a clear error
  and apply no edits; crossing the advisory warning threshold is allowed; if
  already over limit, allow formatting. Same rule for document and range
  formatting; budget diagnostics update normally after applied formatting.
- **Code actions / quick fixes:** diagnostic-driven conservative quick fixes
  only (no unsafe automatic fixes, no speculative multi-site changes);
  `kind: quickfix`, diagnostic-tagged, direct `WorkspaceEdit` responses (no
  lazy resolve), code-region-only, non-overlapping edits preserving non-code
  bytes and line endings. Initial set: (1) **Suppress diagnostic** — insert
  `---@diagnostic disable-next-line: <code(s)>` above the line for any
  suppressible type/annotation diagnostic, combining codes sharing a line and
  preserving indentation/EOL; (2) **Typo replacement** for
  `undefined-global`/`unknown-field` when a unique close candidate exists in
  scope/receiver type (similarity/edit-distance threshold defined in spec;
  preferred when unique), replacing the identifier token only; (3) optional
  **Malformed annotation cleanup** removing an annotation-only line for
  `malformed-annotation` (never prose/mixed comment blocks). Refactors —
  extracting code to an `#include` file, generating `---@meta` stubs,
  organizing annotations, standalone-file conversion — are deferred to a
  later optional phase/backlog.
- **Semantic tokens:** advertise `textDocument/semanticTokens/full` and
  `semanticTokens/range`; delta encoding is not required initially (add later
  only if benchmarks justify). Use standard LSP token-type names (proposed
  legend finalized in spec): types `keyword`, `comment`, `string`, `number`,
  `operator`, `function`, `method`, `variable`, `parameter`, `property`,
  `type`, `class`, `enum`, `enumMember`, `typeParameter`, `label`, `macro`;
  modifiers `declaration`, `defaultLibrary`, `deprecated`, `documentation`.
  Pico-8-aware classification: API catalog entries get `defaultLibrary`; user
  locals/params/globals/fields resolve via symbol/type analysis; colon methods
  use `method`; labels/`goto` use `label`; `#include` directive keyword/path
  use `macro`/`string`; `-->8` markers/comments use `comment`; Pico-8-only
  operators/shorthands use `keyword`/`operator` as appropriate; doc comments
  emit base `comment`+`documentation` with recognized annotation tags/type
  names colored as `keyword`/`type`/`class` under the `documentation`
  modifier. Classification applies to code regions only (`.p8` code sections,
  included `.lua`, standalone `.lua`) with positions mapped through the source
  map. Plugins keep minimal grammars for baseline coloring; server tokens
  layer on top as authoritative for Pico-8 constructs without client-grammar
  coordination.
- **Inlay hints:** support both type hints (`InlayHintKind.Type`) and
  parameter-name hints (`InlayHintKind.Parameter`), each independently
  toggleable via config (`inlayHints.types`, `inlayHints.parameterNames`,
  both default enabled when requested; editor clients may also hide hints).
  Type hints appear after unannotated local/global declarations (and loop
  variables where useful) when the resolved type is concrete and not
  `any`/unknown/error; hidden when an explicit `@type`/`@param` annotation
  already states the type and never shown in strings/comments/annotations/
  non-code regions. Parameter hints appear before positional arguments when
  the call target resolves to a single known signature (catalog or user
  annotations with parameter names), skipping `self` on colon calls and
  mapping optional/vararg positions; hidden when target is unknown, signatures
  are ambiguous/unresolved overloads, parameter names are unavailable, or
  argument text already equals the parameter name; table/string call syntax
  gets no hint unless the spec decides otherwise. Hints are pure display
  metadata (no edits, no budget side effects), computed directly without a
  resolve step, respect the requested range, and degrade to none for
  `any`/unknown.
- **Folding ranges:** fold language structures (functions, `if`/`else` chains,
  `for`/`while`/`repeat`, `do` blocks, multi-line table constructors, long
  comments and long strings as `comment` kind) and `-->8` tab boundaries in
  `.p8` (tab folds until next tab marker/end of code region). Fold each `.p8`
  section from its delimiter line to the next section/EOF as `region` kind
  (header stays unfolded); display-only, no edits, no budget effect. Support
  conventional line-comment region markers `#region` / `#endregion` inside
  code regions only (exact syntax, e.g. `-- #region name`, case-insensitive,
  optional title, finalized in spec); unmatched markers degrade safely.
  Folding is per requested document: included/standalone `.lua` gets language
  + comment-region folds; tabs/cart sections appear only in `.p8`; ranges are
  line-based, stable, computed from the lossless CST.

### Remaining open items
- Resolved during Phase 6 implementation (see
  [PHASE_6.md](specs/PHASE_6.md) §§8–10 and
  [formatting.md](specs/formatting.md)): final spacing/indent table, range
  and line-ending/BOM/budget-refusal fixtures, suppress-code combination
  policy, typo distance thresholds/candidate rules, malformed cleanup rules,
  semantic legend/classification (including enum members/generic/tag spans
  and directives), inlay label/padding/parameter mapping (`self`,
  optional/vararg, overloads, table/string calls), folding block/tab/section/
  `#region` semantics, config/schema keys, fixtures under
  `testdata/{formatting,semantic-tokens,inlay-hints,folding,code-actions,
  byte-invariants}/`, unit/LSP/config tests, benchmark baselines, and Neovim
  headless real-editor verification.
- Deferred beyond Phase 6: delta semantic tokens, additional quick fixes/
  refactors beyond suppress/typo/malformed cleanup, graphical editor theme
  snapshots, plugins/custom budget protocol (Phase 7), and release/CI
  benchmark gating (Phase 8).

---

## Phase 7 — Editor plugins and custom protocol

**Status:** Implemented — custom budget protocol, Neovim plugin, VS Code
extension, tests, six-target packaging/verification, and docs complete (see
[PHASE_7.md](specs/PHASE_7.md) §10).

**Goal:** Easy setup in Neovim and VS Code, with the optional budget hook
implemented and both plugins kept thin.

### Deliverables / scope
- **Custom budget protocol:** `docs/PROTOCOL.md` specifying the structured
  budget notification/command, capability negotiation, versioning, and
  fallback rules; server implementation behind the opt-in capability.
- **Neovim plugin (first owned plugin):** filetype detection for `.p8` and
  opt-in Pico-8 `.lua`, server launch over stdio, settings bridge, PATH/Mason
  discovery plus opt-in checksum-verified download, statusline budget display
  with standard-LSP fallback, thin commands (restart, logs, budget breakdown,
  docs), minimal syntax/filetype assets, version compatibility check,
  documentation and tests.
- **VS Code extension (second):** `.p8` language contribution with minimal
  TextMate grammar/language configuration, opt-in Pico-8 Lua mode, LSP client,
  settings schema mapping, platform-specific VSIX bundling the matching static
  binary plus binary-path override, status bar budget display with fallback,
  commands, logs, version check, documentation and packaging/publishing setup.
- Both plugins remain thin adapters; no language logic, duplicated config
  model, or run/export/asset tooling.

### Exit criteria
- Neovim plugin installs and provides full setup plus status-bar budget on
  supported platforms; VS Code extension packages platform-specific VSIXs and
  runs the bundled or overridden binary.
- With the custom hook disabled, standard LSP code lens/diagnostics/hover
  still deliver budget feedback in both editors.
- Version mismatches between plugin and server produce clear messages; install
  flows are documented and tested.
- Server remains fully functional without either plugin.

### Decisions recorded
- **Custom budget protocol:** capability-negotiated push notification plus a
  pull command using one versioned snapshot schema (details in
  `docs/PROTOCOL.md` with JSON schema/examples). Plugins advertise support in
  `initialize` client capabilities (e.g. `experimental.picolsp.budget:
  { versions: [1], notifications: true }`); server advertises its support in
  server capabilities and selects the highest common version. Without
  negotiation or with `experimental.budgetNotifications` false, no custom
  messages are sent (standard code lens/diagnostics/hover remain complete).
  Methods: server→client notification (e.g. `picolsp/budget`) and standard
  `workspace/executeCommand` (e.g. `picolsp.getBudget`) accepting a document/
  cart URI. Snapshot schema: protocol version, cart URI/name, token and
  character `{used, limit}` plus warning/over-limit state flags, sorted
  per-contributor breakdown (`{uri, tab index/name?, kind, tokens, chars}`),
  and a removal/empty state for deleted carts. Push on changed budget/breakdown
  (coalesced, skipped when unchanged), cart creation/removal, and pull for
  initial state/detail. Shared `.lua` contributors are listed so plugins can
  map an active `.lua` to parent carts. Additive changes stay within v1;
  breaking changes bump the protocol version; unknown fields ignored.
- **Neovim plugin specifics:** minimum Neovim 0.11+ using built-in
  `vim.lsp.config()`/`vim.lsp.enable()`; no dependency on nvim-lspconfig,
  Mason, or statusline plugins. Config via `require('picolsp').setup({...})`
  (`cmd` path override, `settings` mirroring server schema, optional
  `auto_download` default `false`, optional statusline formatting, log level);
  users may also call `vim.lsp.config('picolsp', ...)` directly. Binary
  discovery order: explicit `cmd` path → `picolsp` on `PATH` (covers
  Mason-installed binaries; no owned Mason package) → opt-in cached download
  under `stdpath('data')/picolsp/<version>/picolsp` when `auto_download` is
  enabled. Downloads: HTTPS GitHub Releases for the pinned server release,
  SHA-256 verified in-process (`vim.fn.sha256`) against release checksums,
  fail closed on mismatch/partial downloads, cache per version, never
  auto-update; `:PicoLSPUpdate` explicitly re-downloads the configured/pinned
  version with verification. Statusline: exported pure function
  (e.g. `require('picolsp').statusline()`) plus structured state/user event;
  no built-in statusline replacement (docs include lualine/heirline/default
  examples). Commands: `:PicoLSPRestart`, `:PicoLSPLog` (cache-dir log file),
  `:PicoLSPBudget` (breakdown floating window/scratch buffer),
  `:PicoLSPUpdate`; server stderr logged under `stdpath('cache')`. Default
  `lua_attachment = "auto"` detects `.lua` files inside a `.p8` workspace as
  `pico8-lua` (other `.lua` stays `lua` for `lua_ls`), and `ftdetect` plus
  README docs support LazyVim/lazy.nvim without changing that override model.
- **VS Code extension specifics:** TypeScript extension using
  `vscode-languageclient` with a recent stable engine baseline (e.g. ≥1.90 at
  implementation time; exact `engines.vscode` recorded in manifest).
  Contributes `pico8` (`.p8`) and `pico8-lua` languages with a small
  self-authored TextMate grammar (or permissively licensed one with
  attribution) covering cart sections, `-->8`, comments/operators/keywords/
  strings/numbers, plus `language-configuration.json`; deep PICO-8
  highlighting comes from semantic tokens. Six platform-specific VSIXs
  (`win32-x64`, `win32-arm64`, `linux-x64`, `linux-arm64`, `darwin-x64`,
  `darwin-arm64`) each bundle the matching stripped static binary;
  `picolsp.binaryPath` override takes precedence and is validated/version-
  checked at startup. Publish to VS Code Marketplace (publisher account/PAT)
  and optionally Open VSX; document override for unsupported platforms.
  Settings: native `picolsp.*` keys mirroring server schema (`binaryPath`,
  `files.standaloneLuaGlobs`, `workspace.exclude`, `metaFiles`, `budget.*`,
  `diagnostics.severities`, `inlayHints.*`, `experimental.budgetNotifications`)
  mapped to the server's `picolsp` section; `.picolsp.json` stays the
  repo-shared config and is not duplicated in UI; support standard `[picolsp]`
  trace. Status bar item fed by the custom notification, click opens
  breakdown; standard code lens/diagnostics remain fallback; server stderr
  goes to a "PicoLSP" output channel.
- **Language IDs and `.lua` opt-in without collisions:** `.p8` always uses
  language ID/filetype `pico8` in both editors. Standalone PICO-8 `.lua` uses
  `pico8-lua` as explicit opt-in (Neovim filetype via autocmd/pattern or
  command `:PicoLSPEnableLua`, registering `lua` treesitter/syntax highlighting
  for it; VS Code `files.associations` globs to `pico8-lua` or a "Pico-8:
  Enable for this Lua file" command switching buffer language mode). Server
  treats `languageId: pico8-lua` as an opt-in hint alongside
  `files.standaloneLuaGlobs`. Included `.lua` files: plugins attach the client
  to `lua` buffers when the workspace/project contains Pico-8 markers (`.p8`
  carts or `.picolsp.json`) or an explicit attach setting; server analyzes
  such files only when a discovered cart includes them (plain `lua` didOpen
  never opts into standalone mode); unrelated `.lua` files stay inert for
  PicoLSP (no features/diagnostics) and continue working with existing Lua
  LSPs/highlighting. `files.standaloneLuaGlobs` still opts matching `.lua` into
  standalone mode; never sniff content.
- **Budget display with multiple carts, included files, commands, and logs:**
  status item follows the active buffer: `.p8` → that cart's totals; included
  `.lua` → parent cart(s) with deterministic primary (cart path/order) and
  `(+N)` indicator for multiple, tooltip/click lists all parents with
  breakdown; standalone `.lua` → own unit labelled standalone; unrelated docs
  hide the item. No workspace aggregation; multiple open carts switch with the
  active editor. Commands with consistent roles in both editors: Show Budget
  Breakdown (per-tab/file table via quick pick/scratch/floating UI), Restart
  Server, Show Logs, Open Documentation/API Reference; Neovim also
  `:PicoLSPUpdate`. No default keybindings (documented suggested mappings
  only). Logs: server stderr captured in editor output channel (VS Code) or
  cache-dir log opened by `:PicoLSPLog` (Neovim); download/update messages and
  LSP trace distinguishable; logs never go to stdout.
- **Plugin–server compatibility and update UX:** plugins declare a minimum
  compatible server version and custom protocol version; on launch/attach they
  check `picolsp --version` / `serverInfo.version` (SemVer). Too old or
  incompatible major version → clear error with upgrade instructions; newer
  server → allowed with capability negotiation; unparseable version → warning
  while proceeding cautiously. Server reports its own version and targeted
  PICO-8 version; protocol checks degrade gracefully (no hard failure on
  absent/unknown custom capabilities). No silent background self-updates: VS
  Code updates the bundled binary via extension/marketplace updates (override
  path user-managed and version-checked); Neovim updates via plugin updates
  (new pinned version) or explicit `:PicoLSPUpdate`, checksum-verified before
  swapping, leaving the previous binary working on failure. Version info
  command shows plugin/server versions and targeted PICO-8 version.
- **Plugin testing, packaging, and publishing:** headless Neovim test harness
  (`nvim --headless -u tests/minimal_init.lua`) with a minimal Lua assert/test
  runner covering filetype detection, stdio server launch, settings
  propagation, statusline function, commands, version checks, and download/
  checksum logic (mocked downloader); CI run once Phase 8 pipelines exist.
  VS Code unit tests for settings mapping/protocol handling, integration smoke
  test using packaged VSIX/extension host with the real server, `vsce package
  --target` for the six platforms, and verification of bundled binary and
  `binaryPath` override. Publishing prerequisites are user inputs: VS Code
  Marketplace publisher ID + token (optional Open VSX), Neovim plugin
  repo/package metadata (monorepo subdir, optional mirror split if plugin
  managers require it); record attribution/license notice for any reused
  grammar.

### Remaining open items
- Resolved during Phase 7 implementation (see [PHASE_7.md](specs/PHASE_7.md)
  §10 and [PROTOCOL.md](PROTOCOL.md)): finalized protocol v1 schema/examples
  (including additive `occurrences`), server negotiation/notifications/pull
  tests, Neovim plugin modules/headless tests (Neovim 0.13.0), VS Code
  extension (`engines.vscode ^1.150.0`, `vscode-languageclient ^12.0.0`),
  self-authored grammar, settings mapping, vitest unit tests, extension-host
  smoke, six-target VSIX packaging/verification, publisher `asimmons91`,
  version `0.4.0` constants, statusline/breakdown/command docs, and
  download/update/version-mismatch error handling.
- Deferred to Phase 8: CI plugin jobs, release artifact uploads, actual
  Marketplace/Open VSX publishing secrets/accounts, and tag/release dry runs.

---

## Phase 8 — Release hardening, distribution, and maintenance

**Status:** Implemented — release/CI/maintenance tooling, fuzz/benchmark
gates, PICO-8 update/release documentation, backlog, and community files
complete; local dry-run verification recorded (see
[PHASE_8.md](specs/PHASE_8.md) §11).

**Goal:** Make PicoLSP easy to install and update, trustworthy in CI, and
sustainable as a hobby project across Pico-8 and editor changes.

### Deliverables / scope
- **Release pipeline:** static pure-Go binaries for linux/darwin/windows ×
  amd64/arm64 via GoReleaser/CI with archives and checksums; `--version` and
  `serverInfo`; release notes recording the targeted Pico-8 version; SemVer
  policy and tag naming across monorepo packages.
- **Distribution and installation docs:** manual GitHub Releases install,
  editor plugin install/setup, and evaluation/adoption of additional channels
  (e.g. Homebrew, Mason) where appropriate.
- **Quality gates:** CI matrix across OS/Go versions, race tests, vet/lint,
  fuzz smoke runs, benchmark tracking, dependency hygiene, published JSON
  schema for `.picolsp.json`/settings.
- **Maintenance loop:** documented Pico-8 release watch and update checklist
  (API catalog refresh, dialect deltas, oracle fixture refresh, targeted
  version bump), contributing guide, issue templates, security reporting
  guidance, and a maintained deferred-features backlog.
- **Docs polish:** user guide, configuration reference, protocol spec, and
  organized specs in `docs/`.

### Exit criteria
- Tagged releases build automatically for all targets with checksums; install
  instructions are verified from a clean environment.
- CI gates are enforced and documented; the Pico-8 update checklist has been
  exercised as a dry run.
- The SemVer/v0.x-until-manual-v1.0 policy and tag naming are recorded, and
  the deferred backlog is recorded.

### Decisions recorded
- **Versioning and release policy:** SemVer for every component with
  independent releases in the monorepo. Server releases use root
  Go-module-compatible tags **`vX.Y.Z`** (so `go install
  github.com/asimmons91/picolsp/cmd/picolsp@vX.Y.Z` works); plugins use
  **`vscode/vX.Y.Z`** and **`nvim/vX.Y.Z`**; each tag creates its own GitHub
  Release with appropriate artifacts and release notes. **Versions stay in
  `v0.x` until the maintainer manually declares the project stable enough for
  a v1.0 release** — there is no automatic or time-based 1.0 trigger;
  phase exit criteria are reference signals, not an automatic gate. Pre-1.0
  SemVer semantics apply: minor releases may include breaking changes
  (documented in the changelog), patches are fixes only. Preview releases start
  once Phase 3 makes the core server useful (marked pre-1.0 `0.x`); plugins get
  previews when Phase 7 lands.
- **Distribution channels, signing, and SBOMs:** own the minimum canonical set
  — GitHub Releases (static binaries for linux/darwin/windows × amd64/arm64,
  checksums, release notes stating targeted Pico-8 version), VS Code
  Marketplace/VSIXs (plus optional Open VSX), and the Neovim plugin in the
  monorepo (or mirror). Document `go install` as a bonus channel. Welcome
  community-maintained packages (Homebrew, Mason, AUR, Nix, etc.) pointing at
  release artifacts/checksums without owning them initially. SHA-256 checksums
  (`checksums.txt`) are mandatory and plugin downloads always verify them. Add
  keyless Sigstore/cosign signatures of checksums/artifacts from CI and a
  CycloneDX/SPDX SBOM per release as archived assets; neither is required for
  normal plugin operation initially (checksums over HTTPS enforce integrity,
  signatures/SBOM improve supply-chain confidence). No custom updater/TUF/
  reproducible-build infrastructure now. Release notes include checksums,
  targeted Pico-8 version, protocol/config compatibility notes, and upgrade
  instructions.
- **CI platform, OS/arch matrix, benchmarks, and gates:** GitHub Actions as the
  single CI platform. Full tests (unit/integration/catalog/type/schema
  validation/plugin headless and unit-smoke tests, `-race`, `go vet`, `gofmt`
  check) run on Linux with the pinned Go toolchain from `mise.toml`;
  macOS/Windows runner jobs are intentionally omitted to keep CI simple
  (maintainer decision); cross-compile verification builds all six release
  targets (`CGO_ENABLED=0`);
  optionally test the previous Go minor; no nightly/tip requirement. Fuzz
  smoke runs (short budget per target) on schedule/main rather than blocking
  every PR; longer local fuzz runs encouraged. `govulncheck` on
  schedule/PRs plus Dependabot/Renovate for dependencies/actions. Small
  deterministic benchmark suite (max-size cart analysis, workspace indexing,
  token counting/parsing, LSP microbenchmarks) runs in CI; results stored as
  artifacts and/or appended to a `benchmarks` branch; `benchstat` compares to
  the recorded baseline. PRs fail only on large, statistically stable
  regressions (e.g. >20–25% time or >30% memory/alloc increase); noisier/
  medium regressions surface as warnings. No external dashboard initially;
  baseline JSON updated deliberately. Add minimal `golangci-lint`/`staticcheck`
  as a blocking check once noise is controlled; CI never auto-commits fixes.
- **New Pico-8 stable release tracking and pre-release policy:** lightweight
  manual periodic watch of official manual/BBS/release notes (plus a "new
  Pico-8 release" issue template for user reports; no scraping). Pre-release
  Pico-8 versions are not targeted or supported (latest-stable-only decision);
  they may be explored in issues/branches without guarantees until stable
  exists. On a new stable release: open a tracking issue → inspect
  changelog/manual → probe/verify API, dialect, token/character limits, cart
  format → update catalog/docs/queries and oracle fixtures → bump targeted
  version metadata → run full conformance tests and benchmarks → publish a new
  server release (patch/minor depending on impact) with updated notes. Even
  releases that don't affect API/dialect/limits get a small release or
  verified-version note update so the supported Pico-8 version is explicit.
  Record the supported Pico-8 version (`SUPPORTED_PICO8`) in
  `--version`/`serverInfo` and docs; old server releases remain available.
- **Deferred features after core completion:** demand-driven ranked candidate
  backlog, no fixed commitments; revisit by user demand. Suggested order:
  (1) compressed-code size feedback (Pico-8 `INFO` compressed size for
  `.p8.png`/`.rom` export); (2) stricter type-checking/lint preset and
  optional lint categories (later specified by Phase 10: default
  `recommended`; `strict`/style checks opt-in); (3) token optimization
  analytics (per-function hotspots, token-saving hints); (4) read-only
  `.p8.png`/`.p8.rom` import/view (decode
  code for viewing/diagnostics, no writing); (5) historical Pico-8 version
  profiles only if the latest-stable-only policy is deliberately revisited;
  (6) richer plugin features (run/export integration, asset viewing, etc.) as
  separate optional/community plugins, not core server scope. Staying
  non-goals unless re-decided: writing binary cart formats, semantic
  validation/editing of non-code sections, cart emulation/running/debugging,
  general-purpose Lua support.
- **Documentation hosting and community/support workflow:** canonical docs are
  Markdown in the repo (`README.md`, `docs/` including user guide, config
  reference, protocol spec, specs, roadmap, changelog); publish a rendered
  site (GitHub Pages/simple static) only if user docs outgrow the repo; no
  external wiki. README carries quick-start for manual binary + both plugins.
  Lightweight structured GitHub workflow: issue templates (bug report with
  Pico-8/server/plugin versions, minimal repro cart/logs; feature request;
  Pico-8 release report), PR template checklist, concise `CONTRIBUTING.md`
  (mise-based dev setup, tests, specs/fixtures workflow; no CLA/DCO signoff
  unless chosen), Contributor Covenant code of conduct, `SECURITY.md` using
  GitHub private vulnerability reporting (no email exposure), per-release
  changelog (keep-a-changelog style), GitHub Discussions optional for Q&A/
  ideas if volume warrants; no separate forum. Support expectations stated
  clearly: hobby/best-effort project, no SLA/timelines, support the current
  server release and latest stable Pico-8 only; release checklist/process doc
  lives in the repo; credentials (e.g. Marketplace PAT) are maintainer-only
  secrets.

### Remaining open items
- Resolved during Phase 8 implementation (see
  [PHASE_8.md](specs/PHASE_8.md) §11 and
  [RELEASING.md](RELEASING.md)): GoReleaser config/artifacts/SBOM/cosign
  hooks, CI matrix/lint/plugins/benchmark/fuzz/vuln workflows, Dependabot,
  benchmark gate/baseline seeding policy, fuzz targets, PICO-8 update and
  release checklists with dry-run records, backlog, community/security/issue
  files, version policy/docs, `SUPPORTED_PICO8`, and local clean-environment
  dry-run verification.
- Not executed by maintainer decision: creating immutable tags/GitHub
  Releases, keyless cosign signing in CI, published-artifact clean-install
  verification, and marketplace/Open VSX publishing (VS Code VSIX assets are
  attached to GitHub Releases only). A manual CI `benchmark` dispatch on
  `main` will seed the `benchmarks` branch; pushes and pull requests skip
  benchmarks until it exists.
- Deferred candidates live in [BACKLOG.md](BACKLOG.md); historical PICO-8
  profiles, binary cart import/write, and richer optional plugins remain
  deferred as documented.

---

## Phase 9 — Opinionated formatter (StyLua parity for PICO-8 Lua)

**Status:** Implemented (Phase 9 formatter core and editor formatting; see
[PHASE_9.md](specs/PHASE_9.md)). Phase 10 is implemented and updates two
formatter token defaults/invariants (call parentheses `none`, unary
sign/literal adjacency).

**Goal:** Upgrade the Phase 6 whitespace/indentation-only formatter to an
opinionated, deterministic, width-aware pretty-printer with feature parity
with StyLua for the PICO-8 Lua dialect, while retaining PICO-8/cart safety
invariants.

### Deliverables / scope
- **Layout engine:** lossless CST/trivia to Doc IR printer with width-driven
  wrapping, deterministic comment/LuaCATS attachment, and idempotent output.
- **Style parity:** StyLua-equivalent rules/options adapted to PICO-8 syntax
  (width/column wrapping, quote style, call parentheses, function-name
  spacing, block newline gaps, simple-statement collapsing, optional require
  sorting), with PICO-8 shorthand/operator/comment handling and
  `#include`/`-->8`/cart-region boundaries.
- **Editor workflow:** whole-statement range formatting, `-- picolsp: ignore`
  directives, camelCase `formatter` config/schema, LSP `FormattingOptions`,
  verification/safety, and token+character budget refusal.
- **CLI parity:** `picolsp format` with `--check`/diff formats, stdin,
  globs, `.picolspignore`, EditorConfig, ranges, verify, and StyLua-style
  options/exit codes.
- **Editor plugin formatting:** Neovim default-on `format_on_save`
  (abortable write on formatting failure) and VS Code built-in
  `editor.formatOnSave`/document/range formatting, `formatter.*` settings
  pass-through (VS Code settings schema, Neovim `settings.formatter` docs),
  built-in format commands only, and plugin tests.
- **Tests/docs:** PICO-8-specific golden fixtures, idempotence/equivalence
  tests, fuzzing/benchmarks, rewritten `formatting.md`, config/CLI docs, and
  StyLua-inspired acknowledgment/parity table.

### Exit criteria
- Every StyLua formatter/option parity item in PHASE_9 §3 is implemented or
  explicitly declined; PICO-8 shorthand/cart/include/line-ending/budget
  invariants hold; formatting is idempotent and verified.
- Config/schema/LSP integration tests and real-editor smoke checks pass; no
  regressions in diagnostics/type analysis/budget behavior. Neovim
  format-on-save and VS Code built-in formatting/format-on-save plus
  formatter settings pass-through are covered by plugin tests/docs.
- Attribution/reference policy is recorded and no StyLua code or fixtures
  are vendored without explicit license review.

### Decisions recorded
- **Direction:** target StyLua-style opinionated formatting for PICO-8 Lua
  only ([PHASE_9.md](specs/PHASE_9.md)); this supersedes the Phase 6
  whitespace/indentation-only formatting decisions where they conflict, once
  implemented. Phase 6 code-region-only/cart-byte/budget safety remains.
- **Reference policy:** StyLua is a design/behavior reference only, not a
  dependency; independent Go implementation, no copied source/tests/fixtures
  without MPL-2.0 compliance review; add a StyLua-inspired acknowledgment and
  parity table in docs; no compatibility overclaiming.
- **Defaults and config:** hybrid defaults (`columnWidth = 80`, 2-space LSP
  indentation, line endings `preserve`, `autoPreferDouble`, call parentheses
  `always`, function-name spacing `never`, block gaps/collapse `never`,
  `sortRequires = false`); camelCase keys under `formatter`; LSP
  `FormattingOptions` override indent; no indent config keys.
- **Policy decisions:** malformed input formats valid siblings only; always
  reparse + canonical AST equality + idempotence verification; PICO-8
  shorthands unbreakable and never converted; compact StyLua-like blank-line
  policy; `-- picolsp: ignore` only; whole-statement range semantics; refuse
  on either newly exceeded token/char limit; preserve numeric literal
  spelling and final-newline state as deliberate deviations.
- **Editor plugin decisions:** format-on-save defaults on in Neovim via
  `format_on_save = true` (abort write + error notification on failure;
  disable with false); VS Code uses built-in `editor.formatOnSave` and
  Format Document/Selection through the standard LSP provider with no custom
  save listener; no new plugin format commands/keymaps; VS Code exposes all
  `formatter.*` settings, Neovim documents `settings.formatter`.

### Remaining open items
None; all draft questions are resolved in [PHASE_9.md](specs/PHASE_9.md).
Phase 9 is implemented. Phase 10 resolves the deferred token-count edge-case
follow-ups (unary sign-folding guard and call-parenthesis token increases):
`formatter.callParentheses` defaults to `none` and unary sign/number-literal
adjacency is an atomic invariant.

---

## Phase 10 — PICO-8-aware linter, quick fixes, and editor integration

**Status:** Implemented (Phase 10 linter, quick fixes, auto-fix on save,
formatter conflict resolution, config/CLI/editor integration, tests, and docs;
see [PHASE_10.md](specs/PHASE_10.md) and [linting.md](specs/linting.md)).

**Goal:** Add a PICO-8-aware linter (default preset `recommended`) with
selene-inspired generic Lua rules, PICO-8 callback/catalog/type-aware rules,
and token-saving rules with safe quick fixes and save-time auto-fix; integrate
lint diagnostics/quick fixes/save pipeline into standard LSP and both owned
editors; and resolve Phase 9 formatter token conflicts in favor of token
saving where possible.

### Deliverables / scope
- **Lint engine/rules:** `internal/lint` over existing CST/symbol/type/
  catalog/counting/source-map analysis; stable codes, presets
  (`off`/`recommended` default/`strict`), rule options, false-positive
  fixtures, incomplete-code safety, shared-include/cart context.
- **Rule catalog:** ported/adapted selene rules (`almost-swapped`,
  `duplicate-keys`, `constant-table-comparison`, `if-same-then-else`,
  `ifs-same-cond`, `type-check-inside-call`, `suspicious-reverse-loop`,
  `unbalanced-assignments`, `unused-local`/`unused-parameter`,
  `shadowed-local`, `empty-if`/`empty-loop`, `multiple-statements`,
  `mixed-table`, `parenthese-conditions`, `cyclomatic-complexity`,
  `must-use-call`, etc.), PICO-8 callback/type-aware rules
  (`conflicting-callbacks`, `non-global-callback`, `and-or-fallback`,
  `shadowed-builtin`, `unscoped-global-write`, etc.), and token-saving rules
  (`compound-assignment`, `list-append-idiom`, `print-shorthand`,
  `unfolded-sign-literal`, `call-sugar-parens`); catalog `mustUse` metadata.
- **Token/formatter conflict resolution:** formatter default
  `callParentheses = none`; unary `-`/`~` + numeric literal atomic/unbreakable
  invariant; shared conflict-gating for `call-sugar-parens`; round-trip tests
  with Phase 9 formatter.
- **Quick fixes/auto-fix/LSP:** verified direct `WorkspaceEdit` lint quick
  fixes and document-scoped `source.fixAll.picolsp` (compatible with
  `source.fixAll` filters) with exact token-delta reporting and budget/safety
  checks; `---@diagnostic` suppression extended to lint codes; no new LSP
  provider/custom protocol.
- **Config/CLI:** `lint.preset`/`lint.options` and lint codes in
  `diagnostics.severities`; schema/validation; `picolsp check` human/JSON/exit
  integration; no new lint subcommand or CLI auto-fix.
- **Editor integration/auto-fix on save:** standard quick-fix UI in Neovim
  and VS Code; Neovim default-on `fix_on_save` unified abortable save hook
  (source fix-all then formatting, alongside existing `format_on_save`);
  VS Code `picolsp.lint.*` settings schema/mapping/override tests plus
  language-scoped `configurationDefaults` enabling built-in
  `editor.codeActionsOnSave` (`source.fixAll.picolsp`, overridable/disableable
  in matching language-scoped settings) alongside documented
  `editor.formatOnSave` extension-host smoke; no custom lint logic/keymaps or
  extension-owned save listener.
- **Tests/docs:** `testdata/lint/` corpus, quick-fix/round-trip/fuzz/
  benchmark/config/schema/CLI/editor tests; `linting.md`, config/CLI/README/
  changelog/AGENTS/BACKLOG updates; selene-inspired acknowledgment/parity
  table without copied code/fixtures.

### Exit criteria
- `lint.preset` defaults `recommended`; presets/rules/options/severity
  overrides/suppression and schema/config validation work; all required rules
  have positive/negative/false-positive fixtures and PICO-8/cart/include/
  incomplete-code safety.
- Safe lint quick fixes and document-scoped `source.fixAll.picolsp` are
  verified, preserve non-code/cart/line-ending/budget invariants, report exact
  token deltas, and never oscillate with formatting; both editors surface
  quick fixes through standard UI with settings pass-through and integration
  tests.
- Auto-fix on save is implemented end-to-end: Neovim `fix_on_save` default-on
  source fix-all then formatting in the abortable save hook; VS Code
  contributes a language-scoped default for built-in
  `editor.codeActionsOnSave` (`source.fixAll.picolsp`) and documents/tests it
  with `editor.formatOnSave`; save-time fix + format round-trips preserve
  non-code bytes.
- Token-saving formatter conflict resolution is implemented and tested
  (default `callParentheses = none`, sign/literal atomic invariant,
  conflict-gated `call-sugar-parens`), with updated Phase 9 tests/docs and
  round-trip properties.
- `picolsp check` includes lint diagnostics in human/JSON with correct exit
  codes; benchmarks/fuzz gates pass; docs/attribution updated; no selene code
  or fixtures copied.

### Decisions recorded
- **Direction/defaults:** PICO-8-aware linter with default preset
  `recommended` (overrides the earlier opt-in lint default in
  [IDEA.md](IDEA.md); `off` disables; `recommended` covers correctness/dead-
  code/PICO-8 + token-saving hints; `strict` adds scope/shadow/style/
  complexity rules and enables existing `deprecated`); existing syntax/budget/
  type defaults unchanged ([PHASE_10.md](specs/PHASE_10.md)).
- **Reference policy:** selene is a design/rule reference only, not a
  dependency; independent Go implementation, no copied source/fixtures
  without MPL-2.0 review; add selene-inspired acknowledgment and rule parity
  table; no compatibility overclaiming.
- **Token-saving precedence:** shared single-ownership policy (Option C):
  formatter defaults become token-minimizing for syntax-only rewrites it owns
  (`callParentheses = none`, unary sign/literal atomic enough to preserve
  folding); linter owns semantic token-saving rewrites with exact counter
  deltas; `call-sugar-parens` is conflict-gated against explicit formatter
  modes so formatting and lint fixes never oscillate. Dynamic
  budget-aware formatter switching is rejected.
- **Quick fixes/editor/auto-fix decisions:** safe deterministic lint quick
  fixes plus document-scoped `source.fixAll.picolsp` using the same verified
  planners; auto-fix on save composes source fix-all then formatting (formatter
  stays pure; no semantic rewrites inside `textDocument/formatting`), with
  Neovim default-on `fix_on_save` in the existing abortable save hook and VS
  Code built-in `editor.codeActionsOnSave` (`source.fixAll.picolsp`, with
  language-scoped `configurationDefaults` for `[pico8]`/`[pico8-lua]`) +
  `editor.formatOnSave` documented/tested; no CLI auto-fix, suppression via
  `---@diagnostic`; no editor-side lint rules or new keymaps.
- **Post-review decisions:** catalog `mustUse` covers pure result-only
  query/math/string/table APIs (stateful/side-effecting APIs excluded);
  `suspicious-reverse-loop` stays auto-fixable on save after token-saving/
  neutral fixes; VS Code contributes language-scoped
  `editor.codeActionsOnSave` defaults enabling `source.fixAll.picolsp`
  (`"explicit"`) for `[pico8]`/`[pico8-lua]` that users can override or
  disable in a matching language-scoped settings block.

### Remaining open items
None; all decisions are resolved and implemented in
[PHASE_10.md](specs/PHASE_10.md). Probe-gated rules (fixed-point literals,
floor-division/memory-operator/all-loop idioms), token-hotspot analytics,
compressed-size feedback, and CLI/cross-document fixes remain deferred to
[PHASE_10.md](specs/PHASE_10.md) §13 and [BACKLOG.md](BACKLOG.md).

---

## Phase 11 — Smart Enter and PICO-8 indentation

**Status:** Implemented (server `internal/editing`, optional `picolsp/enter`
helper protocol, shared fixtures, Neovim and VS Code local classifiers/smart
Enter/indentexpr/language-config fallback, tests, and docs; see
[PHASE_11.md](specs/PHASE_11.md) and [PROTOCOL.md](PROTOCOL.md) §8).

**Goal:** Add endwise-style smart Enter and PICO-8-aware indentation in both
owned editor plugins, backed by an optional capability-negotiated parser-aware
server helper with mandatory synchronous plugin-local fallback.

### Deliverables / scope
- **Server editing model/protocol:** `internal/editing` CST-backed Enter/indent
  planner, `internal/version` editing protocol v1, optional `picolsp/enter`
  capability negotiation/request/response/error handling, independent of the
  budget protocol, with no budget refusal on interactive edits.
- **Shared fixtures/tests:** `testdata/editing/` common/server-only decision
  corpus, server unit/fuzz tests, protocol negotiation/validation tests, and
  plugin fixture parity plus editor integration tests.
- **Neovim plugin:** local PICO-8 classifier, `indentexpr`/`indentkeys`,
  `smart_enter` setting (default true), buffer-local `<CR>` mapping/guards,
  atomic undo/cursor/EOL behavior, helper request/fallback, older-server
  compatibility, plain-Lua exclusion, docs.
- **VS Code extension:** local PICO-8 classifier/response validator,
  `picolsp.smartEnter.enabled` setting (default true), command/keybinding,
  guards, atomic undo/cursor/EOL behavior, helper request/fallback,
  tightened `language-configuration.json` fallback, settings/docs/tests.
- **Docs:** `docs/specs/PHASE_11.md`, `docs/PROTOCOL.md` §8,
  `docs/ARCHITECTURE.md`, plugin READMEs/CHANGELOGs, root/plugin AGENTS docs.

### Decisions recorded
- **Hybrid architecture:** local classifier is mandatory baseline/fallback and
  required for Neovim `indentexpr`; server helper is optional and
  capability-negotiated independently of `experimental.budgetNotifications`;
  plugins prefer valid helper responses and fall back locally on missing
  capability/error/timeout/stale/malformed responses; authoritative
  `status: "pass"` uses normal Enter without local fallback.
- **PICO-8 semantics:** shorthand `if`/`while` lines stay same-indent with no
  closer; standard openers insert `end`/`until`; clauses add no duplicate
  closer; bare `if (cond)` is never converted; cart/include/`-->8`/long-token/
  CRLF/BOM invariants and code-region-only edits are preserved.
- **Scope:** single cursor/EOL only; no multi-cursor smart edits; plain `lua`
  buffers keep normal Lua editing; no `.picolsp.json` keys.

---

## Phase 12 — P8SCII Glyph Snippets and Built-in Constants

**Status:** Implemented (server `internal/p8scii` metadata/completion/type
constants, `testdata/symbols/p8scii-glyphs/`, probe
`testdata/probes/p8scii-glyph-constants/`, Neovim and VS Code plugin polish,
tests, and docs; see [PHASE_12.md](specs/PHASE_12.md)).

**Goal:** Add server-side standard-LSP `p8-*` completion aliases for canonical
P8SCII glyphs and teach type/diagnostic tooling the probe-confirmed built-in
glyph constants, with small editor-specific polish in both plugins.

### Deliverables / scope
- **Server glyph metadata/completion:** new `internal/p8scii` canonical table
  (45 aliases, VS16-preserving UTF-8, P8SCII codes, button ids, probe-confirmed
  constant values); dedicated origin-level trigger/context handling and
  glyph-only completion items across `.p8`/included/standalone Lua documents.
- **Server constants/diagnostics:** six button glyphs plus the 20 other
  Shift+A..Z from probe `ID-006` registered as catalog-layer built-in numeric
  constants, with hover docs and no `undefined-global`; non-shift glyphs remain
  insertion aliases only.
- **Probes/fixtures:** `testdata/probes/p8scii-glyph-constants/` records
  `ID-005`/`ID-006`; `testdata/symbols/p8scii-glyphs/` golden completion
  fixture; type/CLI/LSP tests cover trigger boundaries, contexts, UTF-8/UTF-16
  ranges, constants, hover, and user shadowing.
- **VS Code extension:** language-scoped `editor.quickSuggestions` defaults for
  code/strings/comments in `[pico8]`/`[pico8-lua]`, `p8-*` single-word
  `wordPattern`, manifest/unit tests, and gated extension-host smoke coverage;
  no runtime TypeScript/command/setting/snippet changes.
- **Neovim plugin:** default-off `native_completion` option and
  server-version-gated (`MIN_GLYPH_COMPLETION_SERVER_VERSION = 0.6.0`)
  built-in `vim.lsp.completion` integration with targeted `p8-*` autotrigger,
  guarded/deduped triggers, glyph `convert` shim for full-alias glyph
  insertion, headless/integration tests, and LazyVim/blink.cmp/nvim-cmp docs
  guidance to keep the option off.
- **Docs:** `docs/specs/PHASE_12.md`, `types.md`, `dialect.md`, `counting.md`,
  `catalog-workflow.md`, `quirks.md` (`ID-005`/`ID-006`), this roadmap,
  architecture/AGENTS/changelog, and standalone plugin README/CHANGELOG/AGENTS
  updates.

### Decisions recorded
- **Standard-LSP snippets/constants:** `p8-*` aliases are served through
  existing completion items (kind Snippet, plaintext insertion, canonical
  glyph, full-alias replacement span); no new custom protocol/capability/config
  keys, and built-in glyph constants are runtime metadata outside the API
  catalog.
- **Contexts and boundaries:** glyph snippets work in code and strings/
  comments, never in numbers, member context, cart headers/non-code sections,
  `-->8` markers, `#include` directives, or suppressed syntax spans; existing
  completion suppression/ranking is unchanged.
- **Probe results:** `ID-005` verifies button glyphs as numeric constants 0–5
  (`btn`/`btnp` accept glyphs; string form false; assignment overrides);
  `ID-006` verifies the other 20 Shift+A..Z glyphs as fixed-point numeric
  constants. Non-Shift glyphs remain unnamed for constants.
- **Plugin scope:** VS Code gets language-scoped quick suggestions and
  `p8-*` wordPattern only (no runtime TypeScript changes); Neovim gets
  default-off opt-in native completion for bare/minimal setups with targeted
  triggering/convert shim and explicit LazyVim/blink.cmp/nvim-cmp guidance to
  leave it off; no default plugin keymaps, dependencies, or version/pin bumps.

---

## Phase 13 — Automatic Bugfix Server Updates for Editor Plugins

**Status:** Implemented (Phase 13 spec decisions resolved and implemented
across the standalone Neovim/VS Code plugins and release policy/docs; see
[PHASE_13.md](specs/PHASE_13.md)).

**Goal:** After a one-time plugin release introducing the behavior, the
standalone Neovim and VS Code plugins declare a compatible PicoLSP server
series and automatically check, verify, download, and cache the latest stable
bugfix server release in that series without a plugin release per server
patch. Server feature/minor and major releases remain excluded and still
require a new plugin release that adopts the new series.

### Deliverables / scope
- **Compatibility/version policy:** per-plugin declared compatible server
  series, same-series stable patch selection, feature/minor/major exclusion,
  and preserved exact pin/binary override semantics.
- **Neovim plugin:** series-aware latest-patch discovery, verification, cache,
  and update lifecycle integrated with the existing verified downloader,
  resolution order, and `:PicoLSPUpdate`; offline/failure fallback; tests and
  docs.
- **VS Code extension (conditional on OD-4):** runtime patch downloader,
  verified cache under global storage, bundled baseline fallback, settings,
  commands/status, tests, and docs; requires explicitly reversing the current
  no-runtime-download contract.
- **Server/release docs:** release-process policy updates (no plugin pin
  bump/release per server patch; plugin release required for series changes),
  optional release manifest if chosen, bootstrap verification records; no
  server runtime, protocol, schema, or PICO-8 behavior changes.

### Decisions recorded
OD-1 through OD-10 in [PHASE_13.md](specs/PHASE_13.md) §2 are resolved:
explicit `COMPATIBLE_SERVER_SERIES` with `MIN_SERVER_VERSION` floor;
default-on patch following with exact-pin/opt-out semantics; async startup
checks with next-restart activation plus immediate explicit update command;
VS Code verified runtime downloader with `globalStorageUri` cache and bundled
fallback; GitHub Releases API discovery; versioned cache keeping active +
previous/baseline with 24h TTL; mandatory checksum + extracted binary/version
validation with candidate skip/baseline fallback; stable-only quiet fallback;
Neovim `server_version = "latest-patch"` / VS Code
`picolsp.serverUpdatePolicy = "patch" | "bundled"`; one-time plugin `0.6.1`
bootstrap releases for server series `0.6`.

---

## Specs to write as the roadmap progresses

Detailed specs are out of scope for this roadmap and will be written alongside
the phases that depend on them:

| Area | Needed by |
|---|---|
| Dialect, token/character counting | Phases 0–1 |
| `.p8` cart model, include semantics, structural diagnostics | Phases 0, 2 |
| Configuration schema (`.picolsp.json` + settings) | Phase 2 |
| LSP feature behavior (budget UX, positions, refreshes) | Phase 2+ |
| API catalog conventions and doc style | Phase 3 (curation may start earlier) |
| LuaCATS subset, type system, diagnostic categories, meta files | Phase 4 |
| Workspace indexing, references, rename semantics | Phase 5 |
| Formatting style, semantic tokens, inlay hints, code actions | Phase 6 |
| Opinionated formatting style, options, and verification | Phase 9 |
| Lint rule catalog, presets, quick fixes, token/formatter conflict policy | Phase 10 (implemented; [linting.md](specs/linting.md)) |
| Custom budget protocol, plugin setup/update UX | Phase 7 |
| Release/versioning/maintenance policy | Phase 8 |

## Parallel workstreams

- **Oracle fixtures:** recording and growing the Pico-8 `INFO` fixture corpus
  can start in Phase 0 and continues whenever new edge cases appear.
- **API catalog curation:** once authoring conventions exist (Phase 0/3), the
  manual-driven catalog work can proceed in parallel with other phases.
- **CI/release scaffolding:** basic CI from Phase 0; full release hardening in
  Phase 8, with preview releases possible earlier once a phase produces a
  usable server.

## Deferred and out-of-scope for now

These were deliberately deferred in the decisions in [`IDEA.md`](IDEA.md) and
are **not** part of the phases above unless re-prioritized later:

- Compressed-code size feedback (relevant to `.p8.png`/`.rom` export).
- Reading or writing `.p8.png` and `.p8.rom` binary cartridge formats.
- Semantic validation or editing of non-code cart sections (gfx, label, gff,
  map, sfx, music).
- Per-function token-hotspot analytics and broad token-optimization reports
  (Phase 10 adds targeted token-saving lint rules and quick fixes).
- Lint rule extensions beyond Phase 10, including probe-gated fixed-point and
  PICO-8 idiom rules, batch/CLI fixes, and selene config/stdlib import.
- Multiple/historical Pico-8 version profiles (server targets latest stable
  only).
- Plugin features beyond thin setup/status integration (run/export/asset
  tooling, editor-specific language logic).
- Running, emulating, or debugging cartridges; general-purpose Lua support.
