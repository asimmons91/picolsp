# Phase 0 — Specifications, Spikes, and Bootstrap

**Status:** Provisional (Phase 0 implemented; CI passing on PR #1, awaiting
the post-merge `main` run required by §8; see execution record in §10)
**Phase:** 0
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[quirks.md](quirks.md)

## 1. Purpose

Phase 0 establishes the repository, tooling, conventions, foundational spec
drafts, and technical spike results needed to start Phase 1 without guessing.
It does not implement the lexer, parser, cart model, counters, catalog,
language features, or plugins; those begin in later phases.

Phase 0 is complete when every deliverable and exit criterion below is
verified and the execution record is filled in.

## 2. Recorded decisions (inputs to this spec)

These were settled in [IDEA.md](../IDEA.md) and [ROADMAP.md](../ROADMAP.md):

- Module path `github.com/asimmons91/picolsp`; binary/command `picolsp`; MIT
  license for code and docs (API summaries original with manual links).
- CLI: no-subcommand `picolsp` runs the stdio server; subcommands `version`
  (`--version`), `tokens [--json] <path...>`, `check [--json] <path...>`; no
  required `serve` alias; debug transport flags deferred to Phase 2.
- Language IDs: `.p8` → `pico8`; opt-in PICO-8 `.lua` → `pico8-lua`.
- LSP stack: primary `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` subject to
  the acceptance spike; fallback `sourcegraph/jsonrpc2` + minimal typed LSP
  structs (not `tliron/glsp`).
- Oracle authority: official desktop PICO-8 0.2.7; manual `INFO` capture is
  the baseline; scripted/headless capture is investigated but optional; Linux
  x86-64 is the primary capture environment, with a spot-check on another
  desktop platform when available.
- Living quirk checklist; fixture conventions under `testdata/`; shared spec
  template/statuses; good-enough bar tied to phase exit criteria.
- Tooling/CI: Go from `mise.toml`; `gofmt`, `go vet`, `go test -race ./...`;
  `mise` task or Makefile; GitHub Actions baseline with Linux build/test/vet
  plus cross-compile smoke check; placeholder `cmd/picolsp`.

## 3. Repository bootstrap

### 3.1 Layout

Create the following layout (directories only as needed; avoid empty
placeholder packages until code exists):

```text
.
├── .github/workflows/ci.yml
├── .gitignore
├── LICENSE                     # MIT
├── README.md
├── mise.toml                   # Go toolchain + tasks
├── cmd/picolsp/main.go         # placeholder CLI/bijection
├── internal/version/           # server version + supported PICO-8 version
├── docs/
│   ├── IDEA.md
│   ├── ROADMAP.md
│   ├── PROTOCOL.md             # initial outline (custom budget hook)
│   └── specs/
│       ├── PHASE_0.md          # this document
│       ├── quirks.md           # seeded conformance checklist
│       ├── dialect.md          # draft
│       ├── counting.md         # draft
│       ├── cart-format.md      # draft
│       ├── config.md           # outline
│       ├── types.md            # outline
│       ├── workspace.md        # outline
│       └── formatting.md       # outline
├── testdata/
│   ├── counting/               # fixtures (directory per fixture)
│   ├── carts/
│   ├── parser/
│   └── includes/
├── editors/
│   └── README.md               # placeholder describing future plugin dirs
└── spikes/
    └── lsp-hello/              # separate Go module, throwaway spike
        ├── go.mod
        ├── main.go
        └── README.md
```

- `editors/` holds placeholders only in Phase 0; `editors/neovim` and
  `editors/vscode` are created in Phase 7.
- `spikes/lsp-hello/` is its own Go module (`go.mod` inside) so root-module
  builds/tests do not include throwaway code. It may be deleted before public
  release or kept as a minimal reference; it is never shipped as `picolsp`.
- Phase 1+ packages are added as implementation begins, following the
  package names in the roadmap (`cart`, `lexer`, `parser`, counting, `types`,
  `analysis`, `lsp`, `config`, embedded API catalog).

### 3.2 License and repository metadata

- `LICENSE` contains the MIT license text. Copyright line:
  `Copyright (c) 2026 PicoLSP contributors` unless the maintainer prefers a
  specific name.
- `README.md` is updated with project summary, current status (early
  development), links to `docs/`, and the planned install/usage placeholder.
- `.gitignore` excludes Go build outputs (`/picolsp`, `dist/`), editor/OS
  files, and local logs; no generated files committed except pinned fixtures
  and golden outputs.
- Verify every third-party dependency's license before adoption (the LSP stack
  is BSD-3; the spike module pins exact versions in its `go.mod`).

### 3.3 Tooling

- Use the Go toolchain pinned in `mise.toml` (currently 1.27.5).
- Provide `mise` tasks in `mise.toml` (no Makefile required):
  - `build`: `go build ./cmd/picolsp`
  - `test`: `go test ./...`
  - `race`: `go test -race ./...`
  - `vet`: `go vet ./...`
  - `fmt`: `gofmt -w .`
  - `fmt-check`: fails if `gofmt -l .` is non-empty
  - `check`: `fmt-check`, `vet`, `race`, `build`, and `version` smoke test
  - `cross`: cross-compile smoke builds for all six release targets
- CLI parsing uses the Go standard library (`flag` / small subcommand switch);
  no CLI framework dependency is added in Phase 0.
- Version constants live in `internal/version`:
  - `Version` (server SemVer; defaults to `dev` and can be overridden at build
    time via `-ldflags -X ...`)
  - `PICO8Version = "0.2.7"` (supported PICO-8 version).
- Placeholder `picolsp` behavior in Phase 0:
  - `picolsp version` and `picolsp --version` print one line including the
    server version and supported PICO-8 version (e.g.
    `picolsp dev (PICO-8 0.2.7)`) and exit 0.
  - `picolsp` with no arguments exits non-zero with a clear message that the
    LSP server is not yet implemented (the real stdio server arrives in
    Phase 2; the spike lives in `spikes/lsp-hello`).
  - `picolsp tokens` and `picolsp check` are reserved: they print a clear
    "planned, not yet implemented" message to stderr and exit non-zero;
    implementations arrive in Phases 1–2.
  - Unknown commands print concise usage and exit non-zero.
  - stdout is never used for diagnostics/logs in server mode; logs go to
    stderr or a log file.

### 3.4 Baseline CI (`.github/workflows/ci.yml`)

- Trigger on pull requests and pushes to `main`; minimal permissions;
  concurrency cancels superseded runs.
- Install Go and tools from `mise.toml` (e.g. `jdx/mise-action`; exact pinned
  action version chosen when authoring the workflow).
- Jobs:
  1. **`test` (ubuntu-latest):** checkout; `fmt-check`, `vet`,
     `go test -race ./...`; build `cmd/picolsp`; run `picolsp version` smoke
     test and `picolsp --version`; verify the no-arg exit status/message.
  2. **`cross-build` (ubuntu-latest):** for
     `linux|darwin|windows` × `amd64|arm64`, build `./cmd/picolsp` with
     `CGO_ENABLED=0` (compile-only smoke check; artifacts not uploaded in
     Phase 0).
- `spikes/lsp-hello` is a separate Go module (not covered by root
  `go test ./...`); once it has its own tests, CI runs `go vet` and
  `go test -race ./...` inside the spike module as a step in the `test` job
  (and `mise run check` runs the same).
- Branch protection/required checks are repository settings outside the
  workflow file.

## 4. Foundational specification drafts

### 4.1 Spec files and statuses

Canonical file locations:

- Phase specs: `docs/specs/PHASE_<n>.md` (this file is `PHASE_0.md`).
- Domain specs: `docs/specs/<topic>.md` — initial set:
  `dialect.md`, `counting.md`, `cart-format.md`, `config.md`, `types.md`,
  `workspace.md`, `formatting.md`; additional topic specs (e.g.
  `lsp-features.md`) may be added as phases require.
- Quirk checklist: `docs/specs/quirks.md`.
- Custom budget protocol: `docs/PROTOCOL.md` (per earlier decision; outline
  only in Phase 0, finalized in Phase 7).

Every spec starts with a header: title, **Status**
(`draft` / `provisional` / `stable`), **Target PICO-8 version** (`0.2.7`),
and related-doc links. Status meanings:

- `draft`: structure and known rules/questions recorded; not yet sufficient
  to implement the dependent phase without further decisions/probes.
- `provisional`: normative rules needed for the dependent phase's exit
  criteria are written and backed by manual/z8lua references or fixtures;
  remaining unknowns are listed as probe tasks that do not affect exit
  criteria.
- `stable`: verified by oracle fixtures; changes require updating fixtures and
  recording the change.

Shared template headings for domain specs: Scope; Normative rules; Examples;
Edge cases and quirks; Oracle evidence and fixtures; Open unknowns / probe
tasks; Change log (optional). Specs must link to quirk checklist IDs and
fixture slugs rather than duplicating evidence.

### 4.2 Phase 0 required outputs

| File | Required Phase 0 depth | Status at end of Phase 0 |
|---|---|---|
| `docs/specs/dialect.md` | Construct list from manual/z8lua/pico8parse (shorthands, operators, literals, comments, identifiers, `#include` boundary), known rules, open probe list | `draft` (sanity-checked) |
| `docs/specs/counting.md` | Known token and character counting rules, hypotheses/edge cases, open probe list, fixture links | `draft` (sanity-checked) |
| `docs/specs/cart-format.md` | Header/sections/`__lua__`/`-->8`/include assembly model, tolerance rules, planned diagnostics/severities, open probes | `draft` (sanity-checked) |
| `docs/specs/quirks.md` | Seeded checklist covering categories in §5 | living checklist |
| `docs/specs/config.md` | Outline: schema namespaces, precedence, active/reserved keys from Phase 2 decisions, open schema details | outline (`draft`) |
| `docs/specs/types.md` | Outline: LuaCATS subset, type model, inference/diagnostic/metadata decisions from Phase 4 | outline (`draft`) |
| `docs/specs/workspace.md` | Outline: index membership, refactoring boundaries, multi-root/perf decisions from Phase 5 | outline (`draft`) |
| `docs/specs/formatting.md` | Formatting, semantic tokens, inlay hints, folding, code actions decisions and normative rules from Phase 6 | stable (`Phase 6`) |
| `docs/PROTOCOL.md` | Outline: budget protocol decisions/capability/versioning questions from Phases 4/7 | outline (`draft`) |

- "Sanity-checked" means: every known normative rule cites the manual/z8lua
  or another named source; hypotheses that could not be confirmed are marked
  as open probe tasks in the spec and in `quirks.md`; no unresolved rule
  contradicts a recorded decision in `IDEA.md`/`ROADMAP.md`.
- Detailed normative completion of each domain spec happens in the phase that
  needs it (Phase 1 for dialect/counting, Phase 2 for cart-format/config,
  Phase 4 for types, etc.), using the good-enough bar.

## 5. Quirk checklist (`docs/specs/quirks.md`)

Markdown table with one row per unknown; columns:

`ID | Topic | Current assumption / source | Probe fixture(s) | Observed result | PICO-8 build / platform | Status | Spec refs`

- ID prefixes: `CHAR-` (character counting), `TOK-` (token counting),
  `ID-` (identifier/case/glyph rules), `NUM-` (numeric literal forms),
  `SYN-` (syntax/shorthand acceptance), `INC-` (`#include` syntax/semantics),
  `CART-` (cart structure/tolerance). Numbers are stable once assigned.
- Status values: `open`, `verified`, `rejected` (assumption disproven),
  `deferred` (probe not needed for current phase).
- A probe can cover several rows; each observed result records the fixture
  slug and exact PICO-8 build/platform.
- Findings update three places together: `quirks.md` row, the relevant domain
  spec, and the fixture manifest (`expected` values/notes).
- Seed topics (at minimum):
  - `CHAR-`: effective character limit (65,535 vs 65,536); comments/whitespace
    counted; LF/CRLF/bare CR; trailing newline; `-->8` markers and tab-name
    comments; include-line replacement/newlines; UTF-8 bytes vs characters for
    Unicode/P8SCII glyphs; embedded NUL/invalid bytes.
  - `TOK-`: negative/complemented numeric literals; string literals of any
    length; bracket pairs; commas/periods/colons/`::`/`local`/`end` free;
    compound-assignment weight (one vs two); `?` shorthand weight; `//`
    comments; bitwise/rotation/floor-division operators; incomplete/unterminated
    tokens.
  - `ID-`: uppercase/mixed-case input normalization; runtime case sensitivity;
    non-ASCII/P8SCII glyph identifier characters; keyword case handling.
  - `NUM-`: decimal/hex fractional/binary literal forms; exponent literals;
    number immediately followed by identifier (`a=1b=2`); negative/complement
    forms.
  - `SYN-`: line-bounded single-line `if`/`while` bodies and `else`
    attachment; `do` in place of `then`; `?` placement/multiple per line;
    empty shorthand bodies; labels/`goto`; table-call syntax; unary vs binary
    `%`/`~`/`@`/`$`.
  - `INC-`: directive keyword case, recognition context (line start, inside
    long strings), whitespace/quoting/filename rules, `.p8:N` index base,
    nested/missing/repeated includes, `.p8` tab-marker handling, `.lua`-as-cart
    include behavior, line-ending/trailing-newline behavior.
  - `CART-`: duplicate `__lua__` regions, repeated/unknown sections, header
    tolerance, future format version behavior.

## 6. Fixtures and oracle capture

### 6.1 Fixture layout

- One directory per fixture: `testdata/<category>/<slug>/`
  - Initial categories: `counting/`, `carts/`, `parser/`, `includes/`; later
    phases add categories (e.g. `types/`, `workspace/`).
  - `<slug>` is lowercase kebab-case (`[a-z0-9]+(-[a-z0-9]+)*`) and unique
    within its category.
  - Entry file: `main.p8` for cart fixtures; `main.lua` for standalone PICO-8
    Lua fixtures. Included files sit at relative paths inside the fixture
    directory (e.g. `lib.lua`, `tabs.p8`) so `#include` paths resolve
    naturally.
  - Metadata: `meta.json` (JSON sidecar manifest) in the fixture directory.
  - Golden outputs added by later phases live alongside (naming defined by
    those phases; e.g. `expected.json`, `diagnostics.golden.json`).
- Generated/synthetic fixtures are original work licensed under the repo's MIT
  license (`source.origin: "original"`, `source.license: "MIT"`).
- Third-party fixtures are committed only when their license permits
  redistribution and provenance is complete (origin `"third-party"`, author,
  URL, license/attribution required). PICO-8 bundled demos and unlicensed BBS
  carts are never committed; an optional local/external corpus runner arrives
  in Phase 1+.

### 6.2 Fixture manifest schema (`meta.json`, version 1)

Required fields: `schemaVersion`, `name`, `description`, `tags`, `source`,
`pico8`, `expected` (except category-specific optional expectations), `notes`
(may be empty string). Sketch:

```json
{
  "schemaVersion": 1,
  "name": "basic-comments-and-tabs",
  "description": "Counts for a cart with comments, tabs, and an include.",
  "tags": ["counting", "tabs", "include"],
  "source": {
    "origin": "original",
    "author": "PicoLSP contributors",
    "url": "",
    "license": "MIT"
  },
  "pico8": {
    "version": "0.2.7",
    "build": "0.2.7",
    "platform": "linux-amd64"
  },
  "expected": {
    "tokens": 0,
    "chars": 0,
    "compressed": 0,
    "rawInfo": "file: ...\ntokens: ...\nchars: ...\ncompressed: ..."
  },
  "notes": ""
}
```

Field rules:

- `name`: matches fixture slug.
- `tags`: free-form lowercase kebab-case labels for selection/reporting.
- `source.origin`: `"original"` or `"third-party"`; `author`, `url`, `license`
  required for third-party, author/license required for original (url may be
  empty). `license`/`attribution` text free-form (SPDX identifier preferred).
- `pico8.version`: targeted PICO-8 release (`"0.2.7"`); `pico8.build`: exact
  installed build string including any letter suffix; `pico8.platform`:
  lowercase OS-arch (`linux-amd64`, `darwin-arm64`, `windows-amd64`, ...).
- `expected.tokens` / `expected.chars`: integers from real PICO-8 `INFO`;
  required for `counting/` and any fixture making count claims. Optional
  category-specific expectations (e.g. `syntaxErrors`, diagnostics) are added
  by later phases with their fixture specs.
- `expected.compressed`: optional informational integer from `INFO` (never
  used for required budget behavior).
- `expected.rawInfo`: verbatim captured `INFO` output when oracle counts are
  present.

### 6.3 Manual oracle capture procedure (baseline)

1. Assemble the fixture directory on disk (`main.p8` or `main.lua`, included
   files, `meta.json` stub). Includes require the cart to be saved first.
2. Record the exact PICO-8 build (including letter suffix if present) and
   platform of the primary capture machine (currently Linux x86-64).
3. Open the fixture cart in official desktop PICO-8 0.2.7 (from the fixture
   directory / mounted path so relative includes resolve).
4. Run `INFO` at the PICO-8 console and capture the complete raw output
   verbatim. (The editor's live token counter excludes `#include`d code;
   `INFO` reports assembled totals.)
5. Fill `expected.tokens`, `expected.chars`, optional `expected.compressed`,
   and `expected.rawInfo` from the captured output; add notes describing what
   the fixture probes and update `quirks.md` rows if findings apply.
6. Commit the fixture directory. CI reads `meta.json`; PICO-8 never runs in CI.
7. Optional: spot-check the same fixture on a second desktop platform if
   available; record any discrepancy in `quirks.md` and fixture notes.

### 6.4 Scripted capture spike (optional accelerator)

- Investigate whether PICO-8's headless `-x` execution and/or a helper cart
  can capture `INFO`-equivalent counts reliably without manual console work,
  or whether console automation is practical. Record feasibility, commands,
  limitations, and whether it handles includes/tabs identically to `INFO`.
- If reliable, document it in `docs/specs/` as an optional capture aid; manual
  capture remains the baseline and fixture provenance/authority always comes
  from real PICO-8 0.2.7 output. The spike is not a blocker if infeasible.

## 7. Technical spikes

### 7.1 LSP library spike (`spikes/lsp-hello/`)

- Separate throwaway Go module implementing a minimal stdio server on
  `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` (pin exact versions in its
  `go.mod`; do not add these dependencies to the root module until Phase 2).
- Exercise: `initialize` (return minimal capabilities + `serverInfo`) →
  `initialized` → `textDocument/didOpen` (dummy `pico8` doc) → server
  `textDocument/publishDiagnostics` and responds to `textDocument/codeLens`
  → cancellation path check (e.g. cancelled request) → `shutdown` → `exit`.
- Logging goes to stderr only; correct `Content-Length` framing; clean exit
  codes.
- Clients to verify against:
  1. A minimal Go test client in the spike module (protocol/jsonrpc2 client or
     raw stdio framing) with an automated test or scripted run.
  2. Neovim 0.11+ built-in LSP client (`vim.lsp.start`) against the spike
     binary (headless/scripted or documented manual check with captured
     logs).
- Acceptance checklist (all must pass unless fallback is chosen):
  - builds with the pinned Go toolchain (1.27.x) without blocking dependency
    friction (including the experimental JSON dependency);
  - exposes LSP 3.18 types/capabilities needed across the roadmap
    (diagnostics, code lens, completion, hover, signature help, semantic
    tokens, inlay hints, rename, workspace symbols, code actions, formatting,
    refresh paths);
  - completes the exchange above with both clients over stdio, correct
    framing, cancellation behavior, and stderr-only logging;
  - dependency license is acceptable (BSD-3) and maintenance looks healthy.
- On failure, record the failing criterion and adopt the fallback
  (`sourcegraph/jsonrpc2` + minimal typed LSP structs for required methods);
  update `ROADMAP.md` Phase 0 remaining items and record the decision in this
  spec's execution record (and an ADR-style note if useful).

### 7.2 Dialect/quirk review spike

- Review the PICO-8 0.2.7 manual, z8lua (pico8/zepto8 grammar), pico8parse
  notes, and existing implementations as cross-checks only.
- Seed `docs/specs/quirks.md` with all rows from §5.
- Draft `dialect.md`, `counting.md`, `cart-format.md` per §4.
- Run a small set of real PICO-8 probes to capture at least one complete
  oracle fixture and verify the capture procedure end-to-end (include at
  least a simple cart; a tab/include fixture is recommended to exercise
  provenance).

## 8. Exit criteria and verification

Phase 0 is done when all of the following hold:

1. Repository builds with `mise run build`; `mise run check` passes locally and
   the GitHub Actions baseline `test` and `cross-build` jobs pass on `main`.
2. `cmd/picolsp` prints the expected `version`/`--version` line; placeholder
   command behavior matches §3.3; CI smoke-tests it.
3. Foundational drafts exist for `dialect.md`, `counting.md`,
   `cart-format.md`, outlines exist for `config.md`, `types.md`,
   `workspace.md`, `formatting.md`, and `docs/PROTOCOL.md`, and `quirks.md`
   is seeded — each sanity-checked against manual/z8lua sources with open
   probe tasks listed and linked.
4. At least one fixture directory under `testdata/` has a complete
   `meta.json` with provenance, PICO-8 build/platform, expected tokens/chars,
   and verbatim `rawInfo` captured from real PICO-8 0.2.7 via the documented
   procedure.
5. LSP spike result is recorded: pass with pinned dependency versions, or
   fallback chosen with recorded reasons. Oracle scripted-capture spike
   feasibility is recorded (yes/no + details; not a blocker either way).
6. Execution record below is filled in, and any remaining Phase 0 follow-ups
   are listed in `ROADMAP.md`.

## 9. Out of scope for Phase 0

- Implementing the real lexer/parser/CST/counters/cart parser or server
  (Phases 1–2; spike code only in `spikes/lsp-hello`).
- Final normative completion of domain specs (Phase 1+).
- API catalog content or LuaCATS parser/type checker (Phases 3–4).
- Editor plugins (Phase 7) and release/signing/SBOM pipelines (Phase 8).
- Binary cart formats (`.p8.png`/`.p8.rom`), asset validation/editing, or
  PICO-8 emulation/runtime features (out of scope).

## 10. Execution record (filled 2026-12-18)

- [x] Repo bootstrap complete: `go.mod` (module
      `github.com/asimmons91/picolsp`), `LICENSE` (MIT, copyright
      `PicoLSP contributors`), `README.md`, `.gitignore`, `mise.toml` tasks
      (`build`, `test`, `race`, `vet`, `fmt`, `fmt-check`, `check`, `cross`),
      placeholder `cmd/picolsp` + `internal/version`, `editors/README.md`,
      `testdata/README.md` + category dirs.
- [ ] CI baseline green on `main` (`test`, `cross-build`): workflow authored
      at `.github/workflows/ci.yml` (`actions/checkout@v7.0.1`,
      `jdx/mise-action@v5.6.2`); local equivalents pass (`mise run check`,
      `mise run cross`); PR #1 CI runs are green for both jobs (including
      LSP spike tests); awaiting the post-merge `main` run to close this item.
- [x] `docs/specs/quirks.md` seeded (46 rows across `CHAR-`, `TOK-`, `ID-`,
      `NUM-`, `SYN-`, `INC-`, `CART-`); drafts written and sanity-checked:
      `dialect.md`, `counting.md`, `cart-format.md`; outlines written:
      `config.md`, `types.md`, `workspace.md`, `formatting.md`,
      `docs/PROTOCOL.md`.
- [x] Oracle fixture captured:
  - fixture slug/path: `testdata/includes/basic/`
  - PICO-8 build/platform: `0.2.7` (desktop build displayed as PICO-8 0.2.7,
    no letter suffix) / `linux-amd64`
  - raw `INFO` captured: yes — `file: main.p8`, `tokens: 43 / 8192`,
    `chars: 282 / 65535`, `compressed: 206 / 15616` (recorded in
    `meta.json` with provenance/notes; includes `lib.lua`, one `-->8` tab,
    comments, shorthand `if`, `!=`, compound assignment, and `?`)
- [x] Scripted-capture spike investigated:
  - feasible: partial (desktop GUI automation only; no headless/CI capture)
  - notes/commands: `pico8 -x <cart.p8>` runs carts headlessly and captures
    `printh()` on stdout, but does not expose `INFO` counts and `info()`
    prints nothing to stdout. A desktop session (Wayland/XWayland) can be
    automated with `DISPLAY=:0`, `SDL_VIDEODRIVER=x11`, virtual keyboard via
    `ydotoold`/`ydotool` (`load main.p8`, then `info`), and reading the
    PICO-8 window via XGetImage; this is environment-specific and not
    CI-friendly. Manual `INFO` capture remains the documented baseline.
- [x] LSP stack spike result:
  - primary/fallback: primary **accepted**; fallback not triggered
  - dependency versions: `go.lsp.dev/protocol v1.0.1`,
    `go.lsp.dev/jsonrpc2 v1.0.1`, `go.lsp.dev/uri v1.0.1`,
    `github.com/go-json-experiment/json
    v0.0.0-20260623181947-01eb4420fa68` (indirect) in
    `spikes/lsp-hello/go.mod`
  - test client result: pass — `go test -race ./...` and `go vet ./...` in
    `spikes/lsp-hello`; in-process `net.Pipe` test covers initialize →
    initialized → didOpen → publishDiagnostics → codeLens → cancelled
    `picolsp/sleep` → shutdown → exit (exit code 0)
  - Neovim result: pass — Neovim 0.13.0 headless
    `nvim --headless -u NONE -l spikes/lsp-hello/nvim_check.lua /tmp/lsp-hello`:
    `NVIM_CHECK_PASS initialize`, `NVIM_CHECK_PASS codeLens`,
    `NVIM_CHECK_PASS publishDiagnostics`, `NVIM_CHECK_PASS cancellation`, and
    `NVIM_CHECK_PASS shutdown/exit (exit code 0)`
  - notes: SDK builds with Go 1.27.5; LSP 3.18 generated surface covers
    planned roadmap features; see `spikes/lsp-hello/README.md`
- [x] Small spec-level conventions confirmed (fixture layout/manifest schema,
      quirk checklist columns/prefixes, mise task names, spike location,
      LICENSE copyright line `PicoLSP contributors`).
- [x] Remaining Phase 0 follow-ups recorded in `ROADMAP.md`.
