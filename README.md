# PicoLSP

A Language Server Protocol (LSP) server tailored for PICO-8 development that
understands PICO-8 Lua's differences from standard Lua.

**Status:** Early development — Phases 0–7 implemented. The repository
currently contains specifications, bootstrap tooling, the pure-Go PICO-8
lexer/lossless CST/error-tolerant parser and token/character counters, the
lossless `.p8` cart model, include assembly/source maps, budget analysis,
configuration/workspace snapshots, the embedded PICO-8 0.2.7 API catalog and
symbol analysis, the Phase 4 LuaCATS annotation/type system with meta files,
shared-`.lua` diagnostics, and type-aware tooling, the Phase 5 workspace-wide
index, references, rename, workspace symbols, `#include` file operations,
multi-root configuration, watchers, and background indexing, the Phase 6
editor-experience features (whitespace/indentation-only formatting and range
formatting, conservative quick-fix code actions, PICO-8-aware semantic
tokens, configurable inlay hints, and folding ranges), a stdio LSP server
(cart/type/workspace diagnostics, budget code lens, hover, completion,
signature help, go-to-definition, references, rename, document/workspace
symbols, formatting, code actions, semantic tokens, inlay hints, folding,
config pull/watch, file operations, Phase 7 custom budget protocol
notifications/pull), the cart-aware `picolsp tokens` CLI and
`picolsp check`, oracle/probe/workspace/formatting/semantic-token/inlay-hint/
folding/code-action golden fixtures, the Phase 0 LSP spike, and the Phase 7
Neovim plugin, VS Code extension, and optional custom budget protocol
(`picolsp version --json`, `picolsp/budget` notifications,
`picolsp.getBudget`). Release tooling is Phase 8.

- **Target PICO-8 version:** 0.2.7 (latest stable only)
- **Go module:** `github.com/asimmons91/picolsp`
- **License:** MIT

## Documentation

- [`docs/IDEA.md`](docs/IDEA.md) — vision and locked high-level decisions
- [`docs/ROADMAP.md`](docs/ROADMAP.md) — phased implementation roadmap
- [`docs/specs/`](docs/specs/) — detailed phase specs and living domain specs
- [`docs/schemas/picolsp.schema.json`](docs/schemas/picolsp.schema.json) — `.picolsp.json` / LSP settings schema
- [`docs/PROTOCOL.md`](docs/PROTOCOL.md) — optional custom budget protocol v1
- [`docs/schemas/picolsp-budget.schema.json`](docs/schemas/picolsp-budget.schema.json) — budget protocol schema
- [`editors/neovim/README.md`](editors/neovim/README.md) — Neovim plugin (0.11+)
- [`editors/vscode/README.md`](editors/vscode/README.md) — VS Code extension
- [`docs/specs/catalog-workflow.md`](docs/specs/catalog-workflow.md) — API catalog authoring, pinned LuaCATS subset, validation/update workflow

## Development

Requires [mise](https://mise.jdx.dev/) (the Go toolchain is pinned in
`mise.toml`).

```sh
mise install
mise run check   # fmt-check, vet, race tests, build, spike tests, and CLI smoke test
mise run test    # go test ./...
mise run build   # build ./picolsp
```

## Usage

PicoLSP ships as a single static `picolsp` binary that runs an LSP server over
stdio, plus thin editor plugins for Neovim (`editors/neovim/`) and VS Code
(`editors/vscode/`). The server remains fully usable without either plugin.

```sh
picolsp version                 # print server and supported PICO-8 versions
picolsp version --json          # machine-readable version/compatibility info
picolsp tokens [--json] FILE... # count flat Lua or text .p8 carts (or - for stdin)
picolsp check [--json] FILE...  # report cart/include/syntax/budget diagnostics
picolsp                          # LSP server over stdio (same as --stdio)
```

Server flags: `--stdio` (default), `--log-level error|warn|info|debug`
(default `warn`), `--log-file <path>`, and `--tcp <host:port>` for a debug-only
TCP listener (one session per connection, handled sequentially; loopback
recommended, no auth). stdout carries only LSP frames; logs go to stderr or the
log file.

`picolsp tokens` accepts text `.p8` carts (assembled totals, per-tab/per-file
breakdown, include/structural diagnostics) and flat `.lua`/text files or `-`
stdin (Phase 1 flat counting); `.p8.png`/`.p8.rom` are rejected with a clear
error. `picolsp check` reports cart/include/syntax/budget/type diagnostics for
carts and standalone `.lua`/flat files (walking upward from the checked
file's directory to the nearest `.git` boundary or filesystem root and
resolving the outermost `.picolsp.json` in that range as the workspace root
for `metaFiles`/severity overrides, validating configured meta stubs directly
as meta files without body checks, and reporting the unsupported-format
warning for binary cart paths), exiting non-zero on error-severity diagnostics
or I/O/usage errors. For a quick editor dogfood setup, point an LSP client at `picolsp`
(stdio) with workspace root containing `.p8` carts and optional
`.picolsp.json` configuration.

The server advertises completion (`.`/`:`), signature help (`(`/`,`), hover,
go-to-definition, references, prepareRename/rename, workspace symbols,
document symbols, workspace file operations (`willRenameFiles` include-path
rewrites), dynamic watchers, background indexing progress, document/range
formatting, quick-fix code actions, semantic tokens (full/range), inlay hints,
and folding ranges alongside the Phase 2 budget surfaces. Type-aware
completion/hover/signature help/definition, LuaCATS annotations, diagnostics
on by default, and `metaFiles` user stubs are included from Phase 4; Phase 5
adds cross-cart references/rename (with shared-`.lua` conflict refusals),
workspace symbols, configured standalone `.lua` globs, multi-root workspaces,
content-hash caching, and 150 ms debounced watched-file invalidation; Phase 6
adds code-region-only formatting and quick fixes, semantic token
classification, inlay hints (`inlayHints.types`/`inlayHints.parameterNames`
settings), and folding for blocks, long tokens, tabs, cart sections, and
`#region` markers. API documentation/signatures come from the embedded PICO-8
0.2.7 catalog and user symbols resolve across cart tabs and `#include`d files.

For quick setup, use the bundled plugins:

- Neovim 0.11+: add `editors/neovim/` to `runtimepath` and call
  `require('picolsp').setup({})`. See
  [`editors/neovim/README.md`](editors/neovim/README.md) for options, verified
  downloads/updates, commands, and statusline snippets.
- VS Code 1.91+: install the platform-specific VSIX from
  `editors/vscode/` (see
  [`editors/vscode/README.md`](editors/vscode/README.md) for packaging,
  settings, commands, and logs).

Manual LSP client setup remains possible: `.p8` carts use language ID
`pico8`; standalone PICO-8 `.lua` uses explicit `pico8-lua` (or
`files.standaloneLuaGlobs`), and plain `lua` files attach only in Pico-8
project contexts. Standard LSP budget code lens/diagnostics/hover work
without the optional custom budget protocol; `experimental.budgetNotifications`
controls the custom notifications/pull command.
