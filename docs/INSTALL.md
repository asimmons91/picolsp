# Installing PicoLSP

PicoLSP ships as a single static `picolsp` server binary (Linux, macOS, and
Windows on `amd64`/`arm64`) plus thin standalone editor plugins:
[`picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim) for Neovim and
[`picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode) for VS Code.
The server works with any LSP client over stdio; the plugins are optional.

> **Current release:** server `v0.6.2`, standalone VS Code extension
> [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
> `v0.6.1`, and standalone Neovim plugin
> [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
> `v0.6.1`. Server examples below use version `0.6.2`; plugin examples use
> their current release (`0.6.1`); use the matching version for later releases.

## Choose an installation path

| You use | Install |
|---|---|
| Neovim 0.11+ (including LazyVim) | [Standalone `picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim), with `picolsp` on `PATH`, `cmd`, or verified downloads enabled by default |
| VS Code 1.150+ | Platform-specific VSIX from the standalone `picolsp-vscode` `v0.6.1` release |
| Another LSP client | Manual `picolsp` binary over stdio |
| CLI only (`tokens`/`check`) | Manual binary or `go install` |
| Source checkout | `go build ./cmd/picolsp` or `go run ./cmd/picolsp` |

## Server release assets

The server release (`v0.6.2`) provides six static `CGO_ENABLED=0` archives:

- `picolsp_0.6.2_linux_amd64.tar.gz`
- `picolsp_0.6.2_linux_arm64.tar.gz`
- `picolsp_0.6.2_darwin_amd64.tar.gz`
- `picolsp_0.6.2_darwin_arm64.tar.gz`
- `picolsp_0.6.2_windows_amd64.zip`
- `picolsp_0.6.2_windows_arm64.zip`

Plus:

- `checksums.txt` — SHA-256 lines covering all archives and the SBOM
- `picolsp_0.6.2_sbom.cdx.json` — CycloneDX JSON SBOM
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
grep ' picolsp_0.6.2_linux_amd64.tar.gz$' checksums.txt | sha256sum -c -
```

On Windows PowerShell, compare the archive hash printed by
`Get-FileHash .\picolsp_0.6.2_windows_amd64.zip -Algorithm SHA256` with the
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
tar -xzf picolsp_0.6.2_linux_amd64.tar.gz -C /tmp/picolsp-unpack
install -m 755 /tmp/picolsp-unpack/picolsp ~/.local/bin/picolsp
picolsp version --json
```

Use the matching `linux_arm64`/`darwin_amd64`/`darwin_arm64` archive on those
platforms. Ensure the install directory (for example `~/.local/bin`) is on
`PATH`.

Windows PowerShell:

```powershell
Expand-Archive .\picolsp_0.6.2_windows_amd64.zip -DestinationPath "$env:LOCALAPPDATA\picolsp"
& "$env:LOCALAPPDATA\picolsp\picolsp.exe" version --json
```

Add `%LOCALAPPDATA%\picolsp` to `PATH` to run `picolsp` from other
directories.

### `go install` and local builds

Install the released server:

```sh
go install github.com/asimmons91/picolsp/cmd/picolsp@v0.6.2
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

Requirements: Neovim **0.11+** and a PicoLSP server binary (or `curl` plus
`tar`/`unzip` for verified downloads).

The plugin lives in the standalone
[`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
repository. Install it with lazy.nvim (or your plugin manager):

```lua
{
  'asimmons91/picolsp.nvim',
  main = 'picolsp',
  ft = { 'pico8', 'pico8-lua' },
  opts = {},
}
```

For manual `runtimepath` installation, clone the standalone repository, add
it to `runtimepath`, and call `setup()`; see the
[plugin README](https://github.com/asimmons91/picolsp.nvim#readme) for setup
options, commands, statusline/breakdown snippets, download security, version
compatibility, and the LazyVim/lazy.nvim recipe. The old `editors/neovim/`
directory in this repository is a redirect note only.

Server resolution order:

1. `opts.cmd` (explicit executable path)
2. `picolsp` on `PATH`
3. Cached download under `stdpath('data')/picolsp/<version>/picolsp[.exe]`
   (default `latest-patch` selects the highest compatible `0.6.x` patch;
   exact SemVer pins remain exact and `auto_download = false` uses the
   pinned baseline/exact cache without network checks)
4. If `auto_download` is `true` (default), resolve and download
   checksum/version-verified compatible server release assets via the public
   GitHub Releases API and cache the binary; set `auto_download = false` to
   disable checks/downloads and require a local or cached binary

`:PicoLSPUpdate` explicitly re-downloads the configured server version when
downloads are enabled. The plugin also provides `:PicoLSPRestart`,
`:PicoLSPLog`, `:PicoLSPBudget`, `:PicoLSPInfo`, `:PicoLSPEnableLua`, and
`:checkhealth picolsp`.

`pico8` filetype is registered for `.p8` buffers. By default
(`lua_attachment = 'auto'`), `.lua` buffers inside a `.p8` workspace are
detected as `pico8-lua`, while `.lua` files outside PICO-8 workspaces remain
`lua` for LuaLS and other Lua tools. Standalone PICO-8 `.lua` files can also
use `:PicoLSPEnableLua` or an explicit `pico8-lua` filetype rule; plain `lua`
buffers attach only in a Pico-8 project context by default.

## VS Code extension

Requirements: VS Code **1.150+** (`engines.vscode: ^1.150.0`) and one of the
six platform VSIXs (or a custom `picolsp.binaryPath`).

The extension lives in the standalone
[`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
repository. Download the matching VSIX from its
[`v0.6.1` release](https://github.com/asimmons91/picolsp-vscode/releases/tag/v0.6.1):

| Platform/architecture | VSIX target |
|---|---|
| Linux x64 / arm64 | `linux-x64`, `linux-arm64` |
| macOS Intel / Apple Silicon | `darwin-x64`, `darwin-arm64` |
| Windows x64 / arm64 | `win32-x64`, `win32-arm64` |

The VSIX filename is `picolsp-0.6.1-<target>.vsix`. Install it with VS
Code (**Extensions: Install from VSIX...**) or the CLI:

```sh
code --install-extension picolsp-0.6.1-linux-x64.vsix
```

Reload VS Code. Each VSIX bundles only the matching `bin/<target>/picolsp`
(`picolsp.exe` on Windows). If you need a different server binary, set
`picolsp.binaryPath` in settings. Marketplace and Open VSX publishing are not
configured; GitHub Releases are the release channel for VSIX assets. See the
[extension README](https://github.com/asimmons91/picolsp-vscode#readme) for
settings, commands, status-bar behavior, packaging, and verification. The old
`editors/vscode/` directory in this repository is a redirect note only.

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
# {"schemaVersion":1,"serverVersion":"0.6.2","pico8Version":"0.2.7","budgetProtocolVersions":[1]}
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
- **Neovim plugin:** update the standalone
  [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  plugin through your plugin manager or from a new plugin release tag; use
  `:PicoLSPUpdate` to refresh a cached downloaded server binary. Remove the
  plugin from your plugin manager/`runtimepath`; optional server cache lives
  under `stdpath('data')/picolsp/`.
- **VS Code extension:** update the standalone
  [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  extension by installing the new VSIX (or uninstall it from the Extensions
  view). `binaryPath` overrides are user-managed.
- **CLI/go install:** replace the binary or rerun `go install` with the new
  tag.
