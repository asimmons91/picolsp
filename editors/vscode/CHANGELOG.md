# Changelog

## Unreleased

## 0.5.0

- Bundles PicoLSP server 0.5.0.
- Added `picolsp.lint.preset`/`picolsp.lint.options` settings, documented
  built-in quick-fix UI, and contributed language-scoped
  `editor.codeActionsOnSave` defaults enabling `source.fixAll.picolsp`
  (`"explicit"`) for `[pico8]`/`[pico8-lua]` (overridable/disableable with
  language-scoped VS Code settings).
- Added `picolsp.formatter.*` settings bridged to the server's `formatter`
  configuration section with client-side validation and explicit override
  semantics. Updated `formatter.callParentheses` default to `none`.
- Documented and tested standard LSP document/range formatting and VS Code's
  built-in `editor.formatOnSave` support for PicoLSP languages.

## 0.4.0

- Initial VS Code extension release for PicoLSP 0.4.0.
- Requires VS Code 1.150+ (`engines.vscode: ^1.150.0`) and updated extension
  dev dependencies.
- Adds `pico8` language support for `.p8` text cartridges and explicit
  `pico8-lua` opt-in for standalone PICO-8 Lua files.
- Starts the bundled or user-configured PicoLSP server and bridges `picolsp.*`
  settings to the server's `picolsp` configuration section.
- Adds a status bar budget item, Markdown budget breakdown, logs, version
  info, restart, documentation, and Lua opt-in commands.
- Supports optional custom budget protocol snapshots with standard LSP code
  lens/diagnostics/hover fallback.
