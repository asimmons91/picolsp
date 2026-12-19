# PicoLSP

A Language Server Protocol (LSP) server tailored for PICO-8 development that
understands PICO-8 Lua's differences from standard Lua.

**Status:** Early development — Phases 0–1 implemented. The repository
currently contains specifications, bootstrap tooling, the pure-Go PICO-8
lexer/lossless CST/error-tolerant parser and token/character counters, the
flat-code `picolsp tokens` CLI, oracle fixtures, and LSP spike. The cart
model, LSP server, and editor plugins are not implemented yet.

- **Target PICO-8 version:** 0.2.7 (latest stable only)
- **Go module:** `github.com/asimmons91/picolsp`
- **License:** MIT

## Documentation

- [`docs/IDEA.md`](docs/IDEA.md) — vision and locked high-level decisions
- [`docs/ROADMAP.md`](docs/ROADMAP.md) — phased implementation roadmap
- [`docs/specs/`](docs/specs/) — detailed phase specs and living domain specs
- [`docs/PROTOCOL.md`](docs/PROTOCOL.md) — optional budget protocol outline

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

PicoLSP will ship as a single static `picolsp` binary that runs an LSP server
over stdio, plus thin editor plugins for Neovim and VS Code (Phase 7).

```sh
picolsp version                 # print server and supported PICO-8 versions
picolsp tokens [--json] FILE... # count flat PICO-8 Lua code (or - for stdin)
```

`picolsp tokens` accepts flat PICO-8 Lua code only (`.p8`/`.p8.png`/`.p8.rom`
arguments are rejected until cart-aware counting arrives in Phase 2). Running
`picolsp` with no arguments (the LSP server) and the `check` subcommand remain
placeholders until Phase 2.
