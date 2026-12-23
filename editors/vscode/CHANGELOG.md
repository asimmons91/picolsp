# Changelog

## Unreleased

- Raised the minimum supported VS Code version to 1.150
  (`engines.vscode: ^1.150.0`) and updated extension dev dependencies.

## 0.4.0

- Initial VS Code extension release for PicoLSP 0.4.0.
- Adds `pico8` language support for `.p8` text cartridges and explicit
  `pico8-lua` opt-in for standalone PICO-8 Lua files.
- Starts the bundled or user-configured PicoLSP server and bridges `picolsp.*`
  settings to the server's `picolsp` configuration section.
- Adds a status bar budget item, Markdown budget breakdown, logs, version
  info, restart, documentation, and Lua opt-in commands.
- Supports optional custom budget protocol snapshots with standard LSP code
  lens/diagnostics/hover fallback.
