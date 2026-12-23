# Getting Support

PicoLSP is a hobby side project maintained on a best-effort basis. There are
no guaranteed response times, SLAs, or timelines. See
[CONTRIBUTING.md](CONTRIBUTING.md) for development and contribution
expectations.

## Supported versions

- **PICO-8:** latest stable release only, currently **0.2.7**. Pre-release/beta
  PICO-8 builds are not targeted or supported; report a new stable release via
  the **New stable PICO-8 release** issue form.
- **PicoLSP server/plugins:** latest published release of the server, Neovim
  plugin, and VS Code extension. Older releases remain available for pinned
  users but are not actively patched.
- **Carts/formats:** text `.p8` cartridges only. `.p8.png` and `.p8.rom` are
  not parsed, decoded, or edited.
- **Editors/platforms:** Neovim 0.11+, VS Code 1.150+, and manual LSP clients
  over stdio. Server binaries and VSIXs target Linux, macOS, and Windows on
  `amd64`/`arm64`.

> Note: public tags/releases are still being prepared for the initial release;
> commands and asset names in the docs use `<version>`/`v<X.Y.Z>` placeholders
> until the first tag is published.

## Where to get help

- **Bugs/incorrect behavior:** open a **Bug report** issue with the PICO-8
  version/build, PicoLSP server version (`picolsp version --json`),
  plugin/editor versions, OS/platform, minimal reproduction, and logs.
- **Feature ideas:** open a **Feature request** issue; check
  [docs/BACKLOG.md](docs/BACKLOG.md) and existing issues first. Requests are
  considered by demand and fit with project scope.
- **PICO-8 release updates:** open a **New stable PICO-8 release** issue with
  version/build/platform, official release notes/source, and affected
  behavior.
- **Questions and setup help:** first check
  [docs/INSTALL.md](docs/INSTALL.md),
  [docs/CONFIGURATION.md](docs/CONFIGURATION.md), and
  [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md). If you open an issue,
  include the troubleshooting details above.

## Security reports

Do **not** open a public issue for security problems. Use GitHub private
vulnerability reporting as described in [SECURITY.md](SECURITY.md).

## Scope and non-goals

PicoLSP is not a general-purpose Lua language server, does not run/debug
PICO-8 carts, and does not write binary cart formats. See
[docs/BACKLOG.md](docs/BACKLOG.md) for deferred ideas and non-goals, and
[docs/RELEASING.md](docs/RELEASING.md) for release/maintenance policy.
