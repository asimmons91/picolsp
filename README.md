# PicoLSP

PICO-8-aware language support for Neovim and VS Code, powered by a
pure-Go Language Server Protocol (LSP) server. PicoLSP understands PICO-8
Lua's dialect, `.p8` carts, `#include`s, token/character budgets, and the
embedded PICO-8 0.2.7 API catalog.

> **Current release:** server **v0.7.0**, standalone VS Code extension
> **[`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
> v0.7.0**, and standalone Neovim plugin
> **[`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
> v0.7.0**.

## What PicoLSP gives you

- **Exact PICO-8 budget feedback:** token and character counts match PICO-8
  `INFO` on the assembled program, with diagnostics at the warning threshold
  and over-limit, plus code lens/hover breakdowns in the editor.
- **Cart-aware analysis:** text `.p8` carts with `__lua__` sections, `-->8`
  tabs, multi-tab `.p8:N` includes, and nested/repeated `#include` handling.
- **PICO-8 dialect support:** PICO-8 shorthand (`?`, `+=`, `!=`, `//`, memory
  operators, single-line `if`/`while`), error-tolerant parsing, and
  PICO-8-specific syntax diagnostics.
- **PICO-8 0.2.7 API catalog:** completion, hover documentation, signature
  help, go-to-definition, references, rename, and workspace symbols.
- **LuaCATS types:** annotations, classes/aliases/enums, type checking,
  annotation completion inside `---@` doc comments, user `metaFiles` stubs,
  and shared included-`.lua` diagnostics.
- **PICO-8-aware linter:** default `recommended` preset with selene-inspired
  correctness/dead-code checks, PICO-8 callback/catalog rules, and
  token-saving quick fixes/auto-fix on save (`source.fixAll.picolsp`);
  `strict` opt-in checks. See [docs/specs/linting.md](docs/specs/linting.md).
- **Editor features:** opinionated formatter (token-saving call-parentheses
  default, unary sign-folding invariant), lint quick fixes and save-time
  auto-fix, semantic tokens, inlay hints, folding ranges, workspace
  file-rename `#include` rewrites, P8SCII `p8-*` glyph completion and built-in
  button/Shift glyph constants, and smart Enter/PICO-8-aware indentation in
  the Neovim and VS Code plugins (matching `end`/`until` insertion, shorthand
  same-indent behavior, local fallback plus optional `picolsp/enter` helper).
- **CLI tools:** `picolsp tokens`, `picolsp check`, and `picolsp format` for
  scripts and CI.

## Supported versions and platforms

| Component | Supported |
|---|---|
| PICO-8 | **0.2.7** (latest stable only) |
| Server binaries | Linux, macOS, Windows; `amd64` and `arm64` static archives |
| Neovim plugin | Neovim **0.11+** |
| VS Code extension | VS Code **1.150+**; target-specific VSIXs |
| Manual LSP clients | Any client that starts `picolsp` over stdio |

PicoLSP supports **text `.p8` cartridges only** for carts. `.p8.png` and
`.p8.rom` files are never parsed, decoded, or edited; opening one reports an
unsupported-format warning. Standalone PICO-8 `.lua` files can be analyzed
when explicitly configured or opened as `pico8-lua`; the Neovim plugin also
detects `.lua` files in a `.p8` workspace as `pico8-lua` by default, leaving
non-PICO-8 `.lua` files to `lua_ls`.

PicoLSP is a hobby/best-effort project with no SLA or guaranteed timelines.
See [SUPPORT.md](SUPPORT.md) for support expectations and
[SECURITY.md](SECURITY.md) for private vulnerability reporting.

## Demo

PicoLSP in VS Code — budget code lens, inferred type/parameter inlay hints,
and the budget status bar:

![PicoLSP in VS Code showing the budget code lens, inlay hints, and budget status bar](docs/images/vscode-quickstart.png)

PicoLSP in Neovim — syntax highlighting, inlay hints, and the budget
status line:

![PicoLSP in Neovim showing syntax highlighting, inlay hints, and budget statusline](docs/images/neovim-quickstart.png)

Screenshots show the runnable [`examples/quickstart/`](examples/quickstart/)
project.

From a checkout, count the example cart and its included `lib.lua`:

```sh
go run ./cmd/picolsp tokens examples/quickstart/main.p8
```

```text
examples/quickstart/main.p8: 55 tokens, 351 chars
  Tab 1: 43 tokens, 241 chars
  lib.lua: 12 tokens, 110 chars
```

`picolsp check` reports cart/include/syntax/budget/type/lint diagnostics and
exits non-zero on error-severity diagnostics (lint warnings/hints are
advisory):

```sh
go run ./cmd/picolsp check examples/quickstart/main.p8
```

In Neovim or VS Code, open `examples/quickstart/main.p8` with PicoLSP
installed to see the budget code lens/status bar, diagnostics, hover, and
completion. Try `:PicoLSPBudget` / `:PicoLSPInfo` in Neovim, or **Show Budget
Breakdown** / **Show Version Info** in VS Code.

## Install

Choose the channel that matches your editor; see
[`docs/INSTALL.md`](docs/INSTALL.md) for verification, upgrade, and
manual-LSP details.

- **Neovim 0.11+:** install the standalone
  [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  plugin from its release tag with lazy.nvim or another plugin manager and
  call its `setup()` (lazy.nvim `opts = {}` does this automatically). It can
  use `picolsp` on `PATH`, an explicit `cmd`, or verified GitHub Release
  downloads (enabled by default; `auto_download = false` disables them,
  `:PicoLSPUpdate` refreshes the server binary). See the
  [plugin README](https://github.com/asimmons91/picolsp.nvim#readme) for
  install, configuration, commands, statusline, and LazyVim/lazy.nvim setup.
  The old `editors/neovim/` path in this repository is a redirect only.
- **VS Code 1.150+:** install the standalone
  [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  extension from its `v0.7.0` release (download the platform-specific
  `picolsp-0.7.0-<target>.vsix` and install it with VS Code, or build/package
  locally from that repository). The VSIX bundles the matching static server
  baseline; by default the extension also verifies/downloads compatible
  `0.7.x` patch updates at runtime, and `picolsp.binaryPath` overrides it.
  Marketplace/Open VSX publishing is not configured. The old `editors/vscode/`
  path in this repository is a redirect only.
- **Manual server binary:** download
  `picolsp_0.7.0_<goos>_<goarch>.tar.gz` (Linux/macOS) or `.zip`
  (Windows) from the server GitHub Releases, verify it against
  `checksums.txt`, unpack `picolsp`/`picolsp.exe`, and check
  `picolsp version --json`.
- **`go install`:**

  ```sh
  go install github.com/asimmons91/picolsp/cmd/picolsp@v0.7.0
  ```

- **From source:** `go build ./cmd/picolsp` (requires the Go toolchain in
  `mise.toml`; see [CONTRIBUTING.md](CONTRIBUTING.md)).

## Quick start

1. Install PicoLSP for your editor (or put `picolsp` on `PATH`).
2. Open a text `.p8` cart or the example `examples/quickstart/main.p8`.
   `.p8` files use language ID `pico8`.
3. In Neovim, `.lua` files inside a `.p8` workspace are detected as
   `pico8-lua` automatically; other `.lua` files stay `lua` for `lua_ls`.
   For standalone PICO-8 `.lua` files outside a `.p8` workspace, use language
   ID `pico8-lua`, run **Pico-8: Enable for this Lua File** /
   `:PicoLSPEnableLua`, or configure `files.standaloneLuaGlobs` in
   `.picolsp.json`.
4. Check budget feedback:
   - Neovim: `:PicoLSPBudget`, `:PicoLSPInfo`, `:checkhealth picolsp`
   - VS Code: **PicoLSP: Show Budget Breakdown**, **Show Version Info**,
     **Show Logs**
5. Run the CLI checks:

   ```sh
   picolsp tokens game.p8
   picolsp check game.p8
   picolsp version --json
   ```

## Configuration

PicoLSP reads one workspace-root `.picolsp.json` per workspace folder.
Editor `picolsp` settings override file keys; built-in defaults are lowest.
Only the workspace-root file is read (no nested project configs).

Minimal example:

```json
{
  "files": {
    "standaloneLuaGlobs": ["src/**/*.lua"]
  },
  "workspace": {
    "exclude": ["vendor/**", "build"]
  },
  "metaFiles": ["*.meta.lua"],
  "budget": {
    "warningThreshold": 85,
    "warnings": true,
    "codeLens": true
  },
  "inlayHints": {
    "types": true,
    "parameterNames": false
  }
}
```

Key options include `workspace.exclude`, `metaFiles`,
`files.standaloneLuaGlobs`, `budget.*`, `diagnostics.severities`,
`inlayHints.*`, `formatter.*`, `lint.*`, and
`experimental.budgetNotifications`. Full reference,
examples, and severity codes are in
[`docs/CONFIGURATION.md`](docs/CONFIGURATION.md) and the
[JSON schema](docs/schemas/picolsp.schema.json).

## CLI

```sh
picolsp version [--json]          # server and supported PICO-8 versions
picolsp tokens [--json] FILE...   # count tokens/chars; .p8 carts use includes
picolsp check [--json] FILE...    # cart/include/syntax/budget/type/lint diagnostics
picolsp format [OPTIONS] PATH...  # format .p8 carts and .lua files
picolsp                           # LSP server over stdio (same as --stdio)
```

Server flags: `--stdio` (default), `--log-level error|warn|info|debug`
(default `warn`), `--log-file <path>` (appended), and `--tcp <host:port>` for a
debug-only TCP listener (one sequential session per connection; no auth;
loopback recommended). stdout carries only LSP frames; logs go to stderr or
the log file. See [`docs/CLI.md`](docs/CLI.md) for JSON fields, exit codes,
stdin handling, and examples.

## Troubleshooting

- **No diagnostics or budget feedback:** confirm the file uses `pico8` (or
  explicit `pico8-lua`) language mode and that the server starts cleanly.
- **Server not found / wrong version:** check `picolsp version --json`, the
  plugin binary resolution order, and the PicoLSP log output. Bundled plugins
  require server version `0.7.0` or newer for optional custom budget features;
  standard LSP features still work when custom budget features are disabled.
- **Standalone `.lua` is inert:** outside a `.p8` workspace plain `lua` files
  need `pico8-lua`, **Enable for this Lua File** / `:PicoLSPEnableLua`, or
  `files.standaloneLuaGlobs` (Neovim detects `.lua` files under a `.p8`
  workspace as `pico8-lua` by default).
- **`.p8.png` / `.p8.rom` warning:** binary carts are intentionally
  unsupported; use a text `.p8` cartridge.
- **Config warnings:** unknown keys/invalid values warn and fall back to
  defaults; run `picolsp check` or check the editor log for messages.

See [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md) for logs, health
checks, and detailed fixes.

## Acknowledgments

Formatter rules/options are inspired by
[StyLua](https://github.com/JohnnyMorganz/StyLua); lint rule design is
inspired by [selene](https://github.com/Kampfkarren/selene). PicoLSP contains
independent PICO-8-specific implementations and does not copy code or fixtures
from either project; see [docs/specs/formatting.md](docs/specs/formatting.md)
and [docs/specs/linting.md](docs/specs/linting.md).

## Documentation

**Using PicoLSP**

- [`docs/INSTALL.md`](docs/INSTALL.md) — server archives, checksum/cosign
  verification, plugin install/update, manual LSP setup
- [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md) — `.picolsp.json` and
  editor settings reference, globs, meta files, severity codes
- [`docs/specs/linting.md`](docs/specs/linting.md) — lint rule catalog,
  presets, quick fixes, and token-saving/formatter interaction
- [`docs/CLI.md`](docs/CLI.md) — `tokens`, `check`, `format`, `version`,
  server flags, JSON/diff outputs, exit codes
- [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md) — common problems and
  diagnostics collection
- [Neovim plugin README](https://github.com/asimmons91/picolsp.nvim#readme) —
  standalone plugin install, commands, statusline, download security, health
  check
- [VS Code extension README](https://github.com/asimmons91/picolsp-vscode#readme) —
  standalone extension settings, commands, status bar, packaging
- [`examples/quickstart/`](examples/quickstart/) — runnable cart/include/meta
  example
- [`SUPPORT.md`](SUPPORT.md) — support scope and issue reporting
- [`SECURITY.md`](SECURITY.md) — private vulnerability reporting

**Developing and maintaining PicoLSP**

- [`CONTRIBUTING.md`](CONTRIBUTING.md) — development setup, tests, fixtures,
  PR expectations
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — package layout and data flow
- [`CHANGELOG.md`](CHANGELOG.md) — release history
- [`docs/RELEASING.md`](docs/RELEASING.md) — versioning, release/verification
  process, CI gates, PICO-8 update checklist
- [`docs/ROADMAP.md`](docs/ROADMAP.md) — phased implementation plan and
  decisions
- [`docs/IDEA.md`](docs/IDEA.md) — vision and locked high-level decisions
- [`docs/BACKLOG.md`](docs/BACKLOG.md) — deferred candidates
- [`docs/PROTOCOL.md`](docs/PROTOCOL.md) — optional custom budget protocol v1
- [`docs/schemas/`](docs/schemas/) — configuration and budget protocol schemas
- [`docs/specs/`](docs/specs/) — phase specs and domain specs
- [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md) — Contributor Covenant v2.1

## License

MIT — see [LICENSE](LICENSE).
