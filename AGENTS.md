# AGENTS.md

## Repository state
- PicoLSP is a Go LSP server for PICO-8 development. Phase 0 is implemented (root Go module, placeholder CLI in `cmd/picolsp` + `internal/version`, `mise` tasks, CI workflow, foundational specs, oracle fixture, LSP spike). Phases 1+ are not implemented: there is no lexer/parser/cart model/counter/LSP server/type checker/plugins yet, and `picolsp` with no arguments or `tokens`/`check` only prints placeholder errors. Do not assume packages or commands described in specs exist until implemented.
- `mise.toml` pins Go (`1.27.5`) and provides tasks `mise run build|test|race|vet|fmt|fmt-check|check|cross` (`check` = fmt-check, vet, race, build, CLI smoke; `cross` = six-target compile check). `spikes/lsp-hello/` is a separate throwaway Go module (not built by root `go test ./...`); run its tests with `cd spikes/lsp-hello && go test -race ./...`.
- Go module path is `github.com/asimmons91/picolsp` (from `origin` = `git@github.com:asimmons91/picolsp.git`); the binary/command name is `picolsp`.

## Sources of truth (read before editing docs or code)
- `docs/IDEA.md` — vision plus locked high-level decisions from all seven planning questions. Do not reverse a decision without explicit user direction.
- `docs/ROADMAP.md` — phased plan (Phases 0–8) with recorded approach decisions and remaining open items per phase.
- `docs/specs/PHASE_0.md` through `docs/specs/PHASE_8.md` — detailed per-phase specs. Read the relevant phase spec before implementing that phase or changing its docs.
- Phase 0 drafts/outlines now exist: `docs/specs/{quirks,dialect,counting,cart-format,config,types,workspace,formatting}.md` and `docs/PROTOCOL.md`; `docs/specs/quirks.md` is the living probe checklist (45 seeded `open` rows). Still-planned deliverables include `docs/schemas/picolsp.schema.json`, `docs/BACKLOG.md`, `docs/RELEASING.md`, `CONTRIBUTING.md`, community/security/issue-template files, and plugins under `editors/`. Create them when the owning phase calls for it; do not assume they exist.
- API oracle fixture: `testdata/counting/basic/` (`43` tokens, `282` chars, `206` compressed; PICO-8 0.2.7 linux-amd64; raw `INFO` in `meta.json`). Real PICO-8 `INFO` capture is manual/GUI only; `pico8 -x` does not expose counts.

## Locked constraints (do not violate without explicit user decision)
- Target PICO-8 **0.2.7 only** (latest stable; no historical version profiles). PICO-8 0.2.6+ has no regex preprocessor; the dialect follows z8lua's modified Lua 5.2 grammar. Real PICO-8 0.2.7 is the oracle; manual/z8lua are references; community tools/implementations are cross-checks only.
- `.p8` text cartridges only. `.p8.png`/`.p8.rom` are never parsed or decoded (at most an unsupported-format warning). Header, section delimiters, non-code sections, `-->8` marker text, and `#include` lines are never edited; every server edit is confined to Lua code regions. Formatting changes whitespace/indentation only.
- Front end is a hand-written pure-Go lexer/lossless CST/error-tolerant parser; no cgo/tree-sitter and no preprocessor emulation. Exact token and character counts match PICO-8 `INFO` on the assembled flat program (tabs + non-recursive, cart-relative `#include`s); counters work on incomplete code independently of parse success. Comments/LuaCATS annotations cost characters, not tokens.
- LSP stack: `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` (after the Phase 0 acceptance spike); fallback is `sourcegraph/jsonrpc2` + minimal typed structs, not `tliron/glsp`. Internal positions are byte offsets converted only at the LSP boundary; negotiate UTF-8 position encoding preferred, UTF-16 fallback; full document sync (no incremental sync currently).
- Diagnostics are on by default for PICO-8 dialect syntax errors, token/character budget threshold and over-limit, and LuaCATS type diagnostics. Standard LSP alone must deliver complete functionality; the custom budget protocol is optional and capability-negotiated only (never editor-specific).
- Config: workspace-root `.picolsp.json` plus LSP settings section `picolsp`; precedence is built-in defaults < `.picolsp.json` < editor/user LSP settings. `workspace.exclude` uses POSIX-style globs relative to the workspace folder. No nested `.picolsp.json`.
- Versioning: SemVer; versions stay `v0.x` until the maintainer manually declares the project stable enough for v1.0 (no automatic/time-based 1.0 trigger). Tags: server `vX.Y.Z`, plugins `vscode/vX.Y.Z` and `nvim/vX.Y.Z`. Distributed as static `CGO_ENABLED=0` binaries for linux/darwin/windows × amd64/arm64.

## Git conventions
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `<type>(<optional scope>): <lowercase imperative summary>` (e.g. `feat(parser): add lossless CST support`), with an optional body/footer for rationale and breaking changes (`!` or `BREAKING CHANGE: ...`). Use the standard types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
- Branch names use `<type>/<kebab-case-summary>` with the same types, lowercase letters/digits/hyphens only, no personal names or spaces; e.g. `feat/phase-1-frontend`, `fix/shared-lua-rename`, `docs/phase-2-spec`, `ci/release-workflow`. Branch from `main` and keep the type consistent with the branch's primary commits.

## Pull requests and code review
- After opening a new PR, automatically run the `code-review` skill (`@code-review`) in PR mode against that PR's head before reporting the PR as ready; do not wait for the user to ask.
- Fix every reported finding, commit the fix, and push it to the same PR. Re-run `@code-review` after each push until a round finishes with complete coverage, zero unresolved candidates, and zero findings (`No issues found. Checked for bugs, edge cases, concurrency, and project-convention compliance.`).
- A PR is mergeable only after it has passed **at least two** complete, clean `@code-review` rounds on the current PR head. Any new push resets the count; incomplete or blocked reviews do not count as passing rounds.
- Make merge readiness visible in the PR summary/comments (e.g., review round count and result). Only post review comments to GitHub when the user explicitly requests it; otherwise run the review and apply/report fixes in the working session.

## Spec conventions and gotchas
- Rules marked `[PROBE: PREFIX-nnn]` (prefixes include `CHAR-`, `TOK-`, `ID-`, `NUM-`, `SYN-`, `INC-`, `CART-`, `API-`, `META-`) are unverified PICO-8 behavior. Keep probe-dependent rules data/fixture-driven; do not silently replace them with guesses. When a probe resolves, update the quirk checklist, relevant domain spec, fixtures, rule tables, and tests together.
- Spec statuses are `draft`/`provisional`/`stable`. A spec is "good enough" for a phase only when the normative rules needed for that phase's exit criteria are written and backed by manual/z8lua references or fixtures, and remaining unknowns are listed as probe tasks that do not affect exit criteria. Update specs when fixtures reveal new behavior.
- This is a hobby side project: never add team-size, effort, or timeline estimates (e.g., "2 developer-weeks") to docs or plans. Record new decisions explicitly in the docs rather than only in chat.
- Match existing docs style: concise Markdown wrapped near 80 columns, plain bullets/tables, links to related docs.
