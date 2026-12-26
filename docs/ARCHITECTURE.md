# Architecture

PicoLSP is a pure-Go PICO-8 language server plus thin standalone editor
plugins (Neovim and VS Code). It has no cgo and no tree-sitter dependency; the
front end is a
hand-written lossless lexer, PICO-8 cart model, error-tolerant parser, and
byte-accurate counters. PICO-8 0.2.7 is the behavior oracle.

## High-level flow

```text
source file(s) / open overlays
        |
        v
cart + #include assembly  --->  flat text, source map, tabs/contributors
        |                                      |
        v                                      v
lexer -> lossless CST -> error-tolerant parser  counting (tokens/chars)
        |                                      |
        +------------------+-------------------+
                           v
                per-unit analysis (analysis.Unit)
      diagnostics, budget/breakdown, symbols/types, completion/hover,
      semantic tokens, inlay hints, folding, formatting, code actions
                           |
                           v
workspace snapshots (folders, configs, include graph, index, overlays)
                           |
                           v
LSP handlers (internal/lsp) + optional custom protocols (budget, editing)
        /                                      \
  editor plugins                         CLI commands (tokens/check/version)
```

All internal offsets are byte offsets into origin files or the assembled flat
program. Conversion to/from LSP `(line, character)` positions happens only in
`internal/lsp` (UTF-8 preferred, UTF-16 fallback). Edits are confined to Lua
code regions; cart headers, section delimiters, non-code sections, `-->8`
marker text, and `#include` lines are preserved byte-for-byte (the explicit
exception is editor file-rename rewriting of the filename portion of
`#include` lines).

## Packages

| Package | Responsibility |
|---|---|
| `cmd/picolsp` | CLI entry point: `version [--json]`, `tokens [--json]`, `check [--json]`, stdio/TCP LSP server flags |
| `internal/version` | Server version (`dev` default, injected via `-ldflags`), supported PICO-8 version (`0.2.7`), budget and editing protocol versions |
| `internal/source` | File URI/path normalization, spans, line indexes, diagnostics primitives |
| `internal/lexer` | PICO-8 Lua tokenizer preserving trivia/comments; lossless tokens |
| `internal/cart` | Lossless `.p8` cart parser/model: header, sections, `__lua__` code regions, `-->8` tabs, structural diagnostics, byte-preserving helpers |
| `internal/parser` | Error-tolerant Lua/PICO-8 CST parser with recovery and syntax diagnostics |
| `internal/counting` | Token and character counters over lexer/CST/bytes |
| `internal/p8scii` | Canonical P8SCII glyph metadata, `p8-*` completion alias catalog, and probe-confirmed built-in glyph constants |
| `internal/assembly` | Top-level `#include` scanning/resolution, assembled flat buffer, source maps, contributor occurrence attribution, include diagnostics |
| `internal/luacats` | LuaCATS annotation parser and doc-block model |
| `internal/catalog` | Embedded PICO-8 0.2.7 API catalog/manifest and hover/signature data |
| `internal/types` | Type model, inference/checking, meta environments, diagnostic catalog |
| `internal/lint` | PICO-8-aware lint rule catalog, presets/options, token-saving and quick-fix planning/verification |
| `internal/analysis` | Pure per-unit analysis: assembled cart/standalone analysis snapshot, diagnostics/budget/breakdown, symbols, lint diagnostics, completion/hover/signatures/definitions/references, semantic tokens, inlay hints, folding, formatting/code-action models |
| `internal/editing` | Pure PICO-8-aware Enter/indent planner over parser/CST/layout facts for the optional smart-Enter helper |
| `internal/format` | Whitespace/indentation-only formatter, range planning, token-invariant and budget checks |
| `internal/config` | `.picolsp.json`/LSP settings validation, precedence/layering, POSIX-style glob matching |
| `internal/index` | Workspace-wide immutable symbol occurrence/reference index and queries (references, rename candidates, workspace symbols) |
| `internal/refactor` | Workspace rename planning, conflict checks, `#include` path rewrite planning |
| `internal/workspace` | Folders, discovery, overlays, include graph, immutable snapshots, caches, watchers, multi-root config |
| `internal/lsp` | LSP framing/transport, capabilities, handlers for diagnostics, budget feedback, navigation, completion, formatting, code actions, semantic tokens, inlay hints, folding, file operations; optional custom budget and editing-helper protocols (`picolsp/budget`, `picolsp/enter`) |
| `editors/neovim` | Redirect README; the Neovim 0.11+ Lua plugin lives in the standalone [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim) repository (filetype detection, setup/commands/statusline/breakdown, smart Enter/Indentation with local fallback, binary resolution, verified downloader, health check) |
| `editors/vscode` | Redirect README; the TypeScript VS Code 1.150+ extension lives in the standalone [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode) repository (settings bridge, status bar/breakdown, smart Enter with local fallback, binary resolution, six-target VSIX packaging) |

## Key invariants

- **PICO-8 0.2.7 only:** dialect, shorthand, limits (8192 tokens / 65535
  characters), cart structure, and API catalog target 0.2.7.
- **Text carts only:** `.p8.png`/`.p8.rom` are never parsed, decoded, or
  edited; they produce an unsupported-format warning at most.
- **Assembly/source maps:** top-level `#include`s are non-recursive, resolve
  relative to the root file, and map diagnostics/edits back to origin
  documents via contiguous source-map segments and contributor metadata.
  Repeated includes preserve per-contributor occurrence counts.
- **Immutability/snapshots:** workspace state is published as immutable
  snapshots; caches key on content/config/meta hashes; watchers coalesce
  events and refresh affected units.
- **Config precedence:** built-in defaults < workspace-root `.picolsp.json` <
  editor `picolsp` settings. Nested configs are not read.
- **Standard LSP first:** diagnostics, budget code lens, hover, navigation,
  completion, formatting, semantic tokens, and related features work without
  the optional custom protocols. Plugins negotiate the budget and
  editing-helper protocols by capability; disabling the budget protocol leaves
  standard LSP feedback intact, and the editing helper is optional with a
  synchronous local classifier fallback in the plugins.
- **Cross-platform release:** release builds cross-compile static
  `CGO_ENABLED=0` binaries for Linux/macOS/Windows on amd64/arm64 from Linux
  CI; CI tests run on Linux and `cross-build` verifies all release targets.

## Front-end details

- **Lexer/parser:** tokens preserve all bytes/trivia so counters and
  formatters can rely on exact positions; parser recovery allows diagnostics
  and tooling on incomplete/invalid code. PICO-8 shorthand (`?`, compound
  assignments, `!=`, `//`, memory operators, single-line `if`/`while`) is
  recognized as part of the dialect.
- **Counter:** counts the assembled flat program (all root cart tabs plus
  expanded top-level includes) using the same rules as PICO-8 `INFO`; counts
  work independently of parse success.
- **P8SCII glyphs:** `internal/p8scii` holds the canonical named glyph table
  cross-checked against the counting oracle. Standard-LSP completion returns
  `p8-*` aliases in code/string/comment contexts with full-alias replacement,
  and the type environment registers the probe-confirmed Shift+A..Z numeric
  constants without making them API catalog entries.
- **Cart/include model:** `-->8` tab splits, code regions, `.p8:N` include
  selection, nested-include diagnostics, and failed-include replacement bytes
  follow the quirks recorded in `docs/specs/quirks.md`.
- **Types/LuaCATS:** embedded catalog is lowest precedence, workspace meta
  stubs override it per folder, and inline cart annotations are highest.
  Shared `.lua` files are checked per parent cart context and diagnostics are
  aggregated on the `.lua` document.
- **Smart Enter:** `internal/editing` computes PICO-8-aware Enter plans
  (standard block closers `end`/`until`, clause indentation, shorthand
  same-indent/no-closer) from parser/CST/layout facts; `picolsp/enter` exposes
  an optional capability-negotiated helper for the plugins, which also ship
  local classifiers for indentation/fallback.
- **Linting/auto-fix:** `internal/lint` runs over the assembled unit using
  CST/symbol/type/catalog/counting facts; lint diagnostics join standard LSP
  and `picolsp check` (`lint.preset` defaults to `recommended`). Quick fixes
  and document-scoped `source.fixAll.picolsp` edits are verified and mapped
  to origin documents; Neovim `fix_on_save`/VS Code `editor.codeActionsOnSave`
  (language-scoped default for `[pico8]`/`[pico8-lua]`) compose lint auto-fix
  with formatting without changing non-code cart bytes.

## Testing and fixtures

- Unit/integration/golden tests live alongside each package; fixtures are
  under `testdata/` (`counting`, `parser`, `carts`, `includes`, `symbols`,
  `types`, `meta`, `workspace`, `formatting`, `semantic-tokens`, `inlay-hints`,
  `folding`, `code-actions`, `byte-invariants`, `probes`, and `quirks`).
- Raw PICO-8 oracle fixtures protect byte counts and probe behavior; see
  `docs/specs/quirks.md` and domain specs under `docs/specs/`.
- Fuzz targets cover lexer, parser, counting, cart parsing, assembly, and
  LuaCATS; benchmarks cover max-size cart analysis and workspace operations.
- CI runs formatting/vet, lint, race tests, plugin tests/packaging smoke,
  manual benchmarks, fuzzing smoke (main/schedule), and vulnerability
  scanning; see [`docs/RELEASING.md`](RELEASING.md) and `mise.toml`.

## Contributor references

- [`CONTRIBUTING.md`](../CONTRIBUTING.md) — development setup, fixtures/probes,
  PR expectations
- [`docs/IDEA.md`](IDEA.md) — vision and locked high-level decisions
- [`docs/ROADMAP.md`](ROADMAP.md) — phase decisions and open items
- [`docs/RELEASING.md`](RELEASING.md) — versioning, release process, CI gates,
  PICO-8 update checklist
- [`docs/PROTOCOL.md`](PROTOCOL.md) — optional custom budget protocol v1
- [`docs/specs/`](specs/) — phase and domain specifications
