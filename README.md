# PicoLSP

A Language Server Protocol (LSP) server tailored for PICO-8 development that
understands PICO-8 Lua's differences from standard Lua.

**Status:** Phases 0–8 implemented. PicoLSP includes the pure-Go PICO-8
lexer/lossless CST/error-tolerant parser and exact token/character counters,
the lossless `.p8` cart model, include assembly/source maps, budget analysis,
configuration/workspace snapshots, the embedded PICO-8 0.2.7 API catalog and
symbol analysis, LuaCATS annotations/types with meta files, workspace-wide
index/references/rename/workspace symbols, formatting/code actions/semantic
tokens/inlay hints/folding, the optional custom budget protocol
(`picolsp/budget` and `picolsp.getBudget`), the Neovim plugin, the VS Code
extension, and release/CI/maintenance tooling.

- **Target PICO-8 version:** 0.2.7 (latest stable only; `SUPPORTED_PICO8`)
- **Go module:** `github.com/asimmons91/picolsp`
- **License:** MIT
- **Support:** hobby/best-effort project. No SLA or timelines; supported
  versions are the current server/plugin release and latest stable PICO-8.
  See [`SECURITY.md`](SECURITY.md) for private vulnerability reporting and
  [`CONTRIBUTING.md`](CONTRIBUTING.md) for development/review expectations.

## Quick start

### Manual binary (GitHub Releases)

Download `picolsp_<version>_<goos>_<goarch>.tar.gz` (Linux/Darwin) or `.zip`
(Windows) from the [server GitHub Releases](https://github.com/asimmons91/picolsp/releases),
verify it against `checksums.txt`, and unpack `picolsp`/`picolsp.exe`,
`LICENSE`, and `README.md`:

```sh
sha256sum -c checksums.txt
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/asimmons91/picolsp/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt   # optional keyless signature verification
picolsp version --json
```

`picolsp` runs the LSP server over stdio with no subcommand (or `--stdio`).

### Bonus `go install` channel

Once a server tag is published:

```sh
go install github.com/asimmons91/picolsp/cmd/picolsp@v<X.Y.Z>
```

### Editor plugins

- **Neovim 0.11+:** install `editors/neovim/` from a plugin release tag (or
  add it to `runtimepath`) and call `require('picolsp').setup({})`. It can use
  `picolsp` on `PATH`, an explicit `cmd`, or opt-in verified GitHub Release
  downloads (`auto_download = true`, `:PicoLSPUpdate`). See
  [`editors/neovim/README.md`](editors/neovim/README.md) for options,
  commands, logs, statusline snippets, and tests.
- **VS Code 1.150+:** download the platform-specific VSIX
  (`picolsp-<version>-<target>.vsix`) attached to the
  `vscode/v<X.Y.Z>` release and install it with VS Code, or build/package
  locally from `editors/vscode/`. The VSIX bundles the matching static server
  binary; `picolsp.binaryPath` overrides it. Marketplace/Open VSX publishing
  is not configured in the release workflow. See
  [`editors/vscode/README.md`](editors/vscode/README.md).

Manual LSP client setup remains possible: `.p8` carts use language ID
`pico8`; standalone PICO-8 `.lua` uses explicit `pico8-lua` (or
`files.standaloneLuaGlobs`); plain `lua` files attach only in Pico-8 project
contexts. Standard LSP budget code lens/diagnostics/hover work without the
optional custom budget protocol; `experimental.budgetNotifications` controls
the custom notifications/pull command.

## CLI usage

```sh
picolsp version                  # print server and supported PICO-8 versions
picolsp version --json           # machine-readable schema v1 version info
picolsp tokens [--json] FILE...  # count flat Lua or text .p8 carts (- stdin)
picolsp check [--json] FILE...   # report cart/include/syntax/budget/type diagnostics
picolsp                          # LSP server over stdio (same as --stdio)
```

Server flags: `--stdio` (default), `--log-level error|warn|info|debug`
(default `warn`), `--log-file <path>` (appended), and `--tcp <host:port>` for a
debug-only TCP listener (one session per connection, sequential; no auth).
stdout carries only LSP frames; logs go to stderr or the log file.

`picolsp tokens` accepts text `.p8` carts (assembled totals, per-tab/per-file
breakdown, include/structural diagnostics) and flat `.lua`/text files or `-`
stdin; `.p8.png`/`.p8.rom` are rejected. `picolsp check` reports
cart/include/syntax/budget/type diagnostics for carts and standalone
`.lua`/flat files (resolving the outermost workspace-root `.picolsp.json`
within the nearest `.git` boundary for `metaFiles`/severity overrides),
exiting non-zero on error-severity diagnostics or I/O/usage errors.

The server advertises completion (`.`/`:`), signature help (`(`/`,`), hover,
go-to-definition, references, prepareRename/rename, workspace symbols,
document symbols, workspace file operations (`willRenameFiles` include-path
rewrites), dynamic watchers, background indexing progress, document/range
formatting, quick-fix code actions, semantic tokens (full/range), inlay hints,
folding ranges, and the Phase 2 budget surfaces plus optional custom budget
protocol notifications/pull. Diagnostics are on by default for syntax,
budget threshold/limit, and LuaCATS types; `metaFiles` user stubs and
`experimental.budgetNotifications` are configurable via `.picolsp.json` and
your editor's `picolsp` settings section.

## Documentation map

- [`CHANGELOG.md`](CHANGELOG.md) — Keep a Changelog entries (`Server`,
  `Neovim`, `VS Code` sections)
- [`docs/IDEA.md`](docs/IDEA.md) — vision and locked high-level decisions
- [`docs/ROADMAP.md`](docs/ROADMAP.md) — phased implementation roadmap
- [`docs/RELEASING.md`](docs/RELEASING.md) — versioning, release process,
  verification, PICO-8 update checklist, dry-run record, CI gates
- [`docs/BACKLOG.md`](docs/BACKLOG.md) — deferred demand-driven candidates
- [`docs/PROTOCOL.md`](docs/PROTOCOL.md) — custom budget protocol v1
- [`docs/schemas/picolsp.schema.json`](docs/schemas/picolsp.schema.json) — `.picolsp.json` / LSP settings schema
- [`docs/schemas/picolsp-budget.schema.json`](docs/schemas/picolsp-budget.schema.json) — budget protocol schema
- [`docs/specs/`](docs/specs/) — phase specs and domain specs
- [`docs/specs/catalog-workflow.md`](docs/specs/catalog-workflow.md) — API catalog authoring/update workflow
- [`editors/neovim/README.md`](editors/neovim/README.md) — Neovim plugin
- [`editors/vscode/README.md`](editors/vscode/README.md) — VS Code extension
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — development, tests, fixtures/specs workflow, PRs
- [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md) — Contributor Covenant v2.1
- [`SECURITY.md`](SECURITY.md) — supported versions and private vulnerability reporting

## Development

Requires [mise](https://mise.jdx.dev/); `mise.toml` pins Go (`1.27.5`),
Node (`24.24.0`), Neovim (`0.13.0`), GoReleaser, golangci-lint, cosign, syft,
actionlint, govulncheck, and benchstat.

```sh
mise install
mise run check           # fmt-check, vet, lint, script tests, race, build, spike, CLI smoke
mise run test            # go test ./...
mise run lint            # golangci-lint + actionlint workflows
mise run vuln            # govulncheck ./...
mise run test-scripts    # Node unit tests for benchmark gate
mise run fuzz-smoke      # timed fuzz smoke (FUZZTIME=30s default)
mise run cross           # six-target CGO_ENABLED=0 compile check
mise run release-dry-run # local GoReleaser snapshot + verification (no tags/publishing)
```

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for plugin test commands, fixture/probe
conventions, and PR expectations.
