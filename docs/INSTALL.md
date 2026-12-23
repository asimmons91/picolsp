# Installing PicoLSP

PicoLSP ships as a single static `picolsp` server binary (Linux, macOS, and
Windows on `amd64`/`arm64`) plus thin editor plugins for Neovim and VS Code.
The server works with any LSP client over stdio; the plugins are optional.

> **Pre-release note:** Public tags and GitHub Releases have not been
> published yet. Replace `<version>` and `v<X.Y.Z>` with the release version
> once the maintainer publishes the first release. Until then, use a local
> build (`go build ./cmd/picolsp`) with plugin `cmd`/`picolsp.binaryPath`
> overrides or build VSIXs locally.

## Choose an installation path

| You use | Install |
|---|---|
| Neovim 0.11+ (including LazyVim) | [`editors/neovim/`](../editors/neovim/README.md), with `picolsp` on `PATH`, `cmd`, or opt-in verified downloads |
| VS Code 1.150+ | Platform-specific VSIX from the `vscode/v<X.Y.Z>` release |
| Another LSP client | Manual `picolsp` binary over stdio |
| CLI only (`tokens`/`check`) | Manual binary or `go install` |
| Source checkout | `go build ./cmd/picolsp` or `go run ./cmd/picolsp` |

## Server release assets

Each server release (`v<X.Y.Z>`) provides six static `CGO_ENABLED=0` archives:

- `picolsp_<version>_linux_amd64.tar.gz`
- `picolsp_<version>_linux_arm64.tar.gz`
- `picolsp_<version>_darwin_amd64.tar.gz`
- `picolsp_<version>_darwin_arm64.tar.gz`
- `picolsp_<version>_windows_amd64.zip`
- `picolsp_<version>_windows_arm64.zip`

Plus:

- `checksums.txt` — SHA-256 lines covering all archives and the SBOM
- `picolsp_<version>_sbom.cdx.json` — CycloneDX JSON SBOM
- `checksums.txt.sigstore.json` — optional keyless cosign signature bundle

Each archive contains `picolsp` (or `picolsp.exe` on Windows), `LICENSE`, and
`README.md` at its root.

### Download and verify

Download the archive for your OS/architecture and `checksums.txt` (and
optionally the SBOM/signature) from the server release page. From the download
directory:

```sh
# Linux
sha256sum -c checksums.txt

# macOS (or Linux if sha256sum is unavailable)
shasum -a 256 -c checksums.txt
```

`sha256sum -c` checks every entry listed in `checksums.txt`; download all
assets first, or check one archive at a time:

```sh
grep ' picolsp_<version>_linux_amd64.tar.gz$' checksums.txt | sha256sum -c -
```

On Windows PowerShell, compare the archive hash printed by
`Get-FileHash .\picolsp_<version>_windows_amd64.zip -Algorithm SHA256` with the
matching line in `checksums.txt` (or use `sha256sum` from Git Bash).

Optional keyless signature verification with [cosign](https://docs.sigstore.dev/):

```sh
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/asimmons91/picolsp/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
```

Signature verification is optional for normal use; checksum verification is
recommended.

### Unpack and install the binary

Linux/macOS:

```sh
tar -xzf picolsp_<version>_linux_amd64.tar.gz -C /tmp/picolsp-unpack
install -m 755 /tmp/picolsp-unpack/picolsp ~/.local/bin/picolsp
picolsp version --json
```

Use the matching `linux_arm64`/`darwin_amd64`/`darwin_arm64` archive on those
platforms. Ensure the install directory (for example `~/.local/bin`) is on
`PATH`.

Windows PowerShell:

```powershell
Expand-Archive .\picolsp_<version>_windows_amd64.zip -DestinationPath "$env:LOCALAPPDATA\picolsp"
& "$env:LOCALAPPDATA\picolsp\picolsp.exe" version --json
```

Add `%LOCALAPPDATA%\picolsp` to `PATH` to run `picolsp` from other
directories.

### `go install` and local builds

Once a server tag is published:

```sh
go install github.com/asimmons91/picolsp/cmd/picolsp@v<X.Y.Z>
```

The Go toolchain pinned in `mise.toml` is Go 1.27.5; use a compatible Go
version. `go install` and `go build` compile from source without the release
`-ldflags` version stamp, so development source builds report `dev` instead of
the tag version; release archives and the bundled plugin binaries carry the
stamped version. To build from a checkout:

```sh
go build ./cmd/picolsp
./picolsp version --json
```

See [`CONTRIBUTING.md`](../CONTRIBUTING.md) for repository setup and tasks.

## Neovim plugin

Requirements: Neovim **0.11+** and a server binary (or `curl` plus `tar`/`unzip`
for opt-in verified downloads).

The plugin lives at [`editors/neovim/`](../editors/neovim/README.md). Add it to
`runtimepath` and call `setup()`:

```lua
vim.opt.rtp:prepend('/path/to/picolsp/editors/neovim')
require('picolsp').setup({})
```

With a local plugin manager (for example lazy.nvim or LazyVim), use the
checkout path (the plugin lives in the `editors/neovim/` monorepo subdirectory;
point `dir` at it):

```lua
{
  dir = '/path/to/picolsp/editors/neovim',
  name = 'picolsp',
  main = 'picolsp',
  lazy = false,
  opts = {},
}
```

For a LazyVim recipe including `opts`, suggested keymaps, lualine, lazy
filetype loading, and LuaLS coexistence, see the
[LazyVim section](../editors/neovim/README.md#lazyvim-and-lazynvim).

Server resolution order:

1. `opts.cmd` (explicit executable path)
2. `picolsp` on `PATH`
3. Cached download under `stdpath('data')/picolsp/<version>/picolsp[.exe]`
4. If `auto_download = true`, download checksum-verified server release assets
   for the plugin's pinned/configured `server_version` and cache the binary

For a local server binary, either put it on `PATH` or pass
`cmd = '/absolute/path/to/picolsp'`. `auto_download = true` needs a published
server release; `:PicoLSPUpdate` explicitly re-downloads the configured
version when downloads are enabled. The plugin also provides
`:PicoLSPRestart`, `:PicoLSPLog`, `:PicoLSPBudget`, `:PicoLSPInfo`,
`:PicoLSPEnableLua`, and `:checkhealth picolsp`. See the
[Neovim README](../editors/neovim/README.md) for settings, statusline
components, download verification, and version compatibility.

`pico8` filetype is registered for `.p8` buffers. By default
(`lua_attachment = 'auto'`), `.lua` buffers inside a `.p8` workspace are
detected as `pico8-lua`, while `.lua` files outside PICO-8 workspaces remain
`lua` for LuaLS and other Lua tools. Standalone PICO-8 `.lua` files can also
use `:PicoLSPEnableLua` or an explicit `pico8-lua` filetype rule; plain `lua`
buffers attach only in a Pico-8 project context by default.

## VS Code extension

Requirements: VS Code **1.150+** (`engines.vscode: ^1.150.0`) and one of the
six platform VSIXs (or a custom `picolsp.binaryPath`).

Download the matching VSIX from the `vscode/v<X.Y.Z>` release:

| Platform/architecture | VSIX target |
|---|---|
| Linux x64 / arm64 | `linux-x64`, `linux-arm64` |
| macOS Intel / Apple Silicon | `darwin-x64`, `darwin-arm64` |
| Windows x64 / arm64 | `win32-x64`, `win32-arm64` |

The VSIX filename is `picolsp-<version>-<target>.vsix`. Install it with VS
Code (**Extensions: Install from VSIX...**) or the CLI:

```sh
code --install-extension picolsp-<version>-linux-x64.vsix
```

Reload VS Code. Each VSIX bundles only the matching `bin/<target>/picolsp`
(`picolsp.exe` on Windows). If you need a different server binary, set
`picolsp.binaryPath` in settings. Marketplace and Open VSX publishing are not
configured; GitHub Releases are the release channel for VSIX assets. See the
[VS Code README](../editors/vscode/README.md) for settings, commands,
status-bar behavior, packaging, and verification.

Commands include **PicoLSP: Show Version Info**, **Show Budget Breakdown**,
**Show Logs**, **Restart Language Server**, **Open Documentation**, and
**Pico-8: Enable for this Lua File**.

## Manual LSP client setup

Start the server with no arguments (or `--stdio`); it speaks LSP over
stdin/stdout and writes logs to stderr or `--log-file`:

```sh
picolsp --stdio --log-level info --log-file /tmp/picolsp.log
```

Configure your client to launch that command with the workspace root. Use:

- language ID `pico8` for `.p8` text cartridges;
- language ID `pico8-lua` for opted-in standalone PICO-8 `.lua` files;
- plain Lua files only when they are included by a discovered cart or project
  context opts them in.

Put a `.picolsp.json` at the workspace root for shared configuration
([configuration reference](CONFIGURATION.md)). Standard LSP diagnostic, budget
code lens, hover, completion, navigation, formatting, semantic-token, inlay
hint, and folding features work without plugins. The optional structured
budget/status-bar protocol (`picolsp/budget`, `picolsp.getBudget`) is
negotiated by capability and is documented in [`PROTOCOL.md`](PROTOCOL.md).

## Verify the installation

```sh
picolsp version --json
# {"schemaVersion":1,"serverVersion":"<version>","pico8Version":"0.2.7","budgetProtocolVersions":[1]}
```

From a repository checkout (or substitute any `.p8` file):

```sh
picolsp tokens examples/quickstart/main.p8
picolsp check examples/quickstart/main.p8
```

The `version --json` `serverVersion` is `dev` for an unstamped development
build and matches the release version for archives/plugin-bundled binaries.

## Updating and removing

- **Server binary:** download and verify the new release archive, replace the
  binary, and restart your editor/client.
- **Neovim plugin:** update the plugin through your plugin manager or from the
  new tag; use `:PicoLSPUpdate` to refresh a cached downloaded binary. Remove
  the plugin from your plugin manager/`runtimepath`; optional cache lives under
  `stdpath('data')/picolsp/`.
- **VS Code extension:** install the new VSIX (or uninstall the extension from
  the Extensions view). `binaryPath` overrides are user-managed.
- **CLI/go install:** replace the binary or rerun `go install` with the new
  tag.
