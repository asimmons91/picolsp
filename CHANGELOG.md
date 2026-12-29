# Changelog

All notable changes to PicoLSP are documented here. This project follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Versions remain in
the `0.x` series until the maintainer explicitly declares the project ready
for `1.0.0`.

## [Unreleased]

## [0.7.0] - 2026-12-29

### Server

- Added LuaCATS annotation completion inside `---` doc comments: supported
  `@tag` completion, attached function/table subject names for `@param`,
  `@field`, and `@cast`, type-expression completion (primitives, inline/meta/
  catalog classes/aliases/enums, generic type parameters, and the `fun`
  snippet), and `@diagnostic` directive/code values. Added `@` to completion
  trigger characters (gated to annotation contexts) and enum/type-parameter
  completion kinds.
- Inferred `self` for table field functions and methods (`t = { m =
  function(self) ... end }`, `t.m = function(self) ... end`, and
  `function t.m(self) ... end`), with table/class member completion and
  definition support, expected function `self` type propagation, explicit
  `@param self` precedence, and `__*` metamethod exclusion.

## [0.6.2] - 2026-12-26

### Server

- Updated release policy, documentation, and the Phase 13 implementation
  record for automatic same-series (`0.6.x`) server bugfix updates in the
  standalone editor plugins; no server runtime, protocol, or schema changes.

## [0.6.1] - 2026-12-26

### Server

- Fixed P8SCII `p8-*` glyph completion in clients that cache non-incomplete
  LSP completion responses: ordinary `p`/`p8` alias-prefix responses now
  report `isIncomplete: true` so clients re-request completion as the alias
  grows through the hyphen, while `p8-*` glyph responses remain complete.

## [0.6.0] - 2026-12-26

### Server

- Added the optional capability-negotiated `picolsp/enter` smart-Enter editing
  helper (editing protocol v1) with PICO-8-aware Enter/indentation planning in
  `internal/editing`, standard-block `end`/`until` insertion, shorthand
  same-indent behavior, and cart/non-code guards; the plugins keep their local
  classifier fallback.
- Added Phase 12 P8SCII glyph support: standard-LSP `p8-*` completion aliases
  (45 named glyphs with full-alias replacement in code/strings/comments),
  canonical glyph metadata validated against the counting oracle, and
  probe-confirmed Shift+A..Z built-in numeric constants (six button glyphs
  0–5 plus other Shift glyph values) with hover docs and no false
  `undefined-global` diagnostics. Added `ID-005`/`ID-006` probe and golden
  completion/type/CLI/LSP tests.

### Neovim

- Extracted the Neovim plugin to the standalone
  [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  repository. `editors/neovim/` is now a redirect README, and monorepo CI and
  release workflows build/release only the server.

### VS Code

- Extracted the VS Code extension to the standalone
  [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  repository. `editors/vscode/` is now a redirect README, and monorepo CI,
  release, and Dependabot configuration maintain only the server.

## [0.5.0] - 2026-12-24

### Server

- Added the Phase 10 PICO-8-aware linter (`lint.preset` default
  `recommended`; `off`/`strict` presets) with selene-inspired correctness
  rules, PICO-8 callback/catalog rules, `mustUse` catalog metadata, strict
  scope/style/complexity rules, and token-saving rules with exact computed
  token deltas and verified quick fixes. Added `source.fixAll.picolsp`
  document auto-fix, lint suppression via `---@diagnostic`, `lint.*`
  config/schema, and `picolsp check` lint diagnostics.
- Resolved Phase 9 token conflicts: default `formatter.callParentheses` is
  now `none`, unary `-`/`~` + numeric literal is an atomic formatter
  invariant that preserves sign folding, and `call-sugar-parens` is gated
  against explicit formatter modes.
- Added the Phase 9 opinionated formatter core: Doc IR width-aware printer,
  PICO-8-aware layout/comment handling, `formatter.*` configuration and
  schema, quote/call-parenthesis/function-spacing/collapse/require-sort
  options, `-- picolsp: ignore` directives, malformed-input sibling
  formatting, verification/idempotence checks, whole-statement range
  formatting, and token+character budget refusal messages.
- Added the `picolsp format` CLI with file/directory/stdin inputs,
  `.picolsp.json`/EditorConfig resolution, ignore/glob traversal,
  `--check`/diff/JSON/summary output, byte-range complete-statement
  formatting, and verification/budget refusal handling.
- Fixed `mise run release-dry-run` snapshot version selection when namespaced
  plugin tags share a commit with server tags.

### Neovim

- Added default-on `fix_on_save` (`fix_on_save = true`) alongside
  `format_on_save`: the abortable save hook requests `source.fixAll.picolsp`,
  synchronizes applied edits, then formats, then writes; failures abort the
  write and notify. Added `settings.lint`/quick-fix documentation and
  integration/unit tests.
- Added default-on `format_on_save` (`format_on_save = true`) using the
  server's document formatting provider; failed formatting aborts the write
  and shows an error notification. Added `settings.formatter` documentation
  and integration/unit tests.

### VS Code

- Added `picolsp.lint.preset`/`picolsp.lint.options` settings, documented
  built-in quick-fix UI, and contributed language-scoped
  `editor.codeActionsOnSave` defaults enabling `source.fixAll.picolsp`
  (`"explicit"`) for `[pico8]`/`[pico8-lua]` (overridable/disableable with
  language-scoped VS Code settings). Added quick-fix, suppression, combined
  save-time auto-fix/formatting, default-override, and settings mapping tests.
  Updated `formatter.callParentheses` default to `none`.
- Added `picolsp.formatter.*` settings with validation and server pass-through
  (explicit settings preserve `.picolsp.json` precedence), documented
  built-in `editor.formatOnSave`/Format Document/Selection support, and added
  formatter/document/format-on-save unit and integration coverage.

## [0.4.0] - 2026-12-23

### Server

- Fixed cross-platform path handling exposed by the Phase 8 CI matrix:
  canonical file URIs on Windows, case-insensitive/8.3 workspace path
  resolution, slash-normalized hover locations, and Windows test binary/path
  handling.
- Added the optional, capability-negotiated custom budget protocol v1
  (`picolsp/budget` push snapshots and `picolsp.getBudget` pull command)
  with runtime config gating and additive contributor `occurrences`.
- Added `picolsp version --json` / `--version --json` schema v1 output.
- Implemented the lossless PICO-8 0.2.7 lexer, CST, error-tolerant parser,
  exact token/character counters, `.p8` cart/include assembly and source maps,
  workspace indexing, and budget feedback diagnostics/code lens/hover.
- Added the embedded PICO-8 0.2.7 API catalog, symbols, completion, hover,
  signature help, definitions, references, rename, workspace symbols, and
  file operations.
- Added LuaCATS annotations/type checking, meta files, shared-`.lua`
  diagnostics, semantic tokens, folding ranges, inlay hints, formatting, and
  conservative quick-fix code actions.
- Added the Phase 8 release/verification tooling: GoReleaser archives,
  checksums, CycloneDX SBOM, cosign signing hooks, CI quality gates, fuzzing
  and benchmark gates, and PICO-8 update/release documentation.

### Neovim

- Added the Neovim 0.11+ plugin under `editors/neovim/` (verified downloads
  and `:PicoLSPUpdate`, binary discovery, settings bridge, statusline/store,
  Markdown breakdown, commands, `:checkhealth`, and version checks).
- Fixed default empty `setup({})` settings being sent as an empty JSON array
  instead of an object, which caused an invalid workspace configuration
  warning from the server.
- Added LazyVim/lazy.nvim support: `ftdetect/picolsp.lua`, a LazyVim recipe
  with lualine and LuaLS guidance, and expanded `:checkhealth picolsp`
  reporting for filetype registration and LSP config/enabled state.
- `.lua` files inside a `.p8` workspace now default to filetype `pico8-lua`
  (`lua_attachment = "auto"`), while non-PICO-8 `.lua` files remain `lua` for
  LuaLS; `"never"`/`"always"` override the automatic detection.

### VS Code

- Added the VS Code 1.150+ extension under `editors/vscode/` with `pico8` and
  `pico8-lua` language support, settings bridge, status bar/breakdown,
  commands, logs, version checks, and six-target VSIX packaging scripts.
- Updated extension dev dependencies (`@types/vscode`, `esbuild`,
  `typescript`, `@vscode/test-electron`, `@vscode/vsce`) and raised the
  minimum supported VS Code version to 1.150 (`engines.vscode: ^1.150.0`).

[Unreleased]: https://github.com/asimmons91/picolsp/compare/v0.7.0...HEAD
[0.7.0]: https://github.com/asimmons91/picolsp/releases/tag/v0.7.0
[0.6.2]: https://github.com/asimmons91/picolsp/releases/tag/v0.6.2
[0.6.1]: https://github.com/asimmons91/picolsp/releases/tag/v0.6.1
[0.6.0]: https://github.com/asimmons91/picolsp/releases/tag/v0.6.0
[0.5.0]: https://github.com/asimmons91/picolsp/releases/tag/v0.5.0
[0.4.0]: https://github.com/asimmons91/picolsp/releases/tag/v0.4.0
