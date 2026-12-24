# Security Policy

## Supported Versions

Security fixes are provided for the latest released PicoLSP server and
standalone editor plugins ([`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
and [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)),
targeting the latest stable PICO-8 version (currently **0.2.7**). Older
releases remain available for pinned users but are not actively patched. This
is a hobby project with no bug bounty and no guaranteed response SLA.

## Reporting a Vulnerability

Do **not** open a public issue for security problems. Use GitHub private
vulnerability reporting:

1. Open the relevant repository's **Security** tab and choose **Report a
   vulnerability**:
   - Server/CLI:
     <https://github.com/asimmons91/picolsp/security/advisories/new>
   - Standalone VS Code extension:
     <https://github.com/asimmons91/picolsp-vscode/security/advisories/new>
   - Standalone Neovim plugin:
     <https://github.com/asimmons91/picolsp.nvim/security/advisories/new>

Please include:

- A minimal reproduction (cart/`.lua`/config files or exact steps)
- PicoLSP server version (`picolsp version --json`) and plugin/editor versions
  if relevant
- PICO-8 version and OS/platform
- Impact and any known workaround
- Relevant logs or traces, with secrets removed

The maintainer will review reports on a best-effort basis, coordinate a fix
and release, and credit reporters who wish to be acknowledged. No email
address is published for security reports.
