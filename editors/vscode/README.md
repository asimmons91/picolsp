# PicoLSP for VS Code

The VS Code extension has moved to its own repository:

- **Repository:** <https://github.com/asimmons91/picolsp-vscode>
- **Documentation:** <https://github.com/asimmons91/picolsp-vscode#readme>
- **Releases:** <https://github.com/asimmons91/picolsp-vscode/releases>

Install the platform-specific VSIX matching your OS/architecture from a
release (or set `picolsp.binaryPath` to a compatible server binary).

The extension implementation, tests, and packaging scripts formerly under
`editors/vscode/` were removed from this monorepo. The PicoLSP language server
remains here; the standalone extension bundles a matching server release in
its VSIXs or uses `picolsp.binaryPath`. See [docs/INSTALL.md](../../docs/INSTALL.md)
for server installation and verification.
