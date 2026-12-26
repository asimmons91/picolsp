# Troubleshooting

This page covers common installation, editor, configuration, and CLI issues.
For support scope and issue reporting, see [SUPPORT.md](../SUPPORT.md); report
security problems privately as described in [SECURITY.md](../SECURITY.md).

## Quick checks

Run these first:

```sh
picolsp version --json
picolsp check path/to/file.p8
```

Expected `version --json` fields are `schemaVersion: 1`, a `serverVersion`
(`dev` for unstamped source builds), `pico8Version` (`0.2.7`), and
`budgetProtocolVersions` containing `1`.

In editors:

- **Neovim:** `:checkhealth picolsp`, `:PicoLSPInfo`, `:PicoLSPLog`
- **VS Code:** **PicoLSP: Show Version Info**, **PicoLSP: Show Logs**

## Logs and diagnostics collection

- **Server logs:** stderr by default; use `--log-file <path>` to append to a
  file and `--log-level error|warn|info|debug` (default `warn`) for more
  detail.
- **Neovim plugin:** the standalone
  [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  plugin's default log is `stdpath('cache')/picolsp/picolsp.log` (override
  with `log_file` in `setup()`); `:PicoLSPLog` opens it. Check
  `:PicoLSPInfo` for plugin/server/PICO-8 versions and `:checkhealth picolsp`
  for setup status, filetype detection registration, LSP config/enabled
  state, resolved binary, and active clients.
- **VS Code extension:** the standalone
  [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  extension writes to the **`PicoLSP`** output channel; open **PicoLSP: Show
  Logs**. `picolsp.trace.server` controls language-client tracing. **Show
  Version Info** reports extension, server, PICO-8, and protocol versions.
- When reporting an issue, include the server `version --json` output,
  plugin/editor versions, PICO-8 version/platform, OS/arch, a minimal `.p8`
  cart and any included/config files, exact steps, and relevant logs/traces
  with secrets removed.

## Server not found, fails to start, or wrong version

- Verify the binary directly: `picolsp version --json` (or run the path
  configured in the plugin with that argument).
- **Neovim binary resolution order:** `opts.cmd` → `picolsp` on `PATH` →
  cached `stdpath('data')/picolsp/<version>/picolsp[.exe]` (default
  `latest-patch` selects the highest compatible `0.6.x` patch; exact SemVer
  pins stay exact) → `auto_download = true` GitHub Release download/update
  (enabled by default; set `auto_download = false` to disable checks and
  downloads). If `opts.cmd` is set, `:PicoLSPUpdate` refuses to overwrite it.
  Check `:checkhealth picolsp`.
- **VS Code binary resolution:** `picolsp.binaryPath` (if non-empty) → bundled
  `bin/<target>/picolsp[.exe]` in the standalone `picolsp-vscode` extension.
  The extension does not download binaries at runtime; install the VSIX
  matching your OS/architecture or set `picolsp.binaryPath`.
- **Version compatibility:** bundled plugins require server `MIN_SERVER_VERSION`
  `0.6.0` and budget protocol `[1]`. A server older than the minimum or
  without a common custom budget protocol version shows an error and disables
  custom budget/status-bar features; standard LSP features (diagnostics, code
  lens, hover, completion, etc.) remain available if initialization succeeds.
  Upgrade the server or use a matching plugin/server release.
- **Missing/unparseable server version:** the plugin warns once and proceeds
  cautiously, enabling custom features only if capabilities negotiate.
- **Unsupported platform:** server binaries and VSIXs support Linux, macOS, and
  Windows on `amd64`/`arm64`. On another platform, build a compatible server
  and point `picolsp.binaryPath`/`cmd` at it.

## Diagnostics, hover, completion, or budget feedback missing

- **`.p8` files** should open with language ID `pico8`. Opening a `.p8.png`
  or `.p8.rom` file intentionally produces an `unsupported-cart-format`
  warning instead of analysis; convert/export to text `.p8` to edit.
- **Standalone `.lua` files are opt-in.** In Neovim, the default
  `lua_attachment = 'auto'` detects `.lua` files inside a `.p8` workspace as
  `pico8-lua` (so PicoLSP attaches and `lua_ls` stays out); `.lua` files
  outside PICO-8 workspaces remain plain `lua` for `lua_ls`. Plain `lua`
  buffers attach only when a Pico-8 project context (`.p8` or `.picolsp.json`)
  is present (Neovim `lua_attachment = 'auto'`; VS Code
  `picolsp.files.attachToLua` default true). Outside those contexts use
  language ID `pico8-lua`, the **Enable for this Lua File** command /
  `:PicoLSPEnableLua`, or configure `files.standaloneLuaGlobs` in the
  workspace-root `.picolsp.json`.
- **LazyVim / `lua_ls`:** `.lua` files in a workspace containing a `.p8` cart
  should use filetype `pico8-lua`; check `:checkhealth picolsp` and see the
  [standalone plugin's LazyVim section](https://github.com/asimmons91/picolsp.nvim#lazyvim-and-lazynvim)
  for the plugin spec, lualine component, and LuaLS notes. A Lua-only project
  with `.picolsp.json` but no `.p8` cart keeps `.lua` as `lua`, so configure
  `lua_ls` or add a `pico8-lua` filetype rule if its diagnostics conflict.
- `.lua` files included by a discovered cart are analyzed in each parent cart
  context; cart inclusion takes precedence over standalone mode.
- Files in hidden directories, outside workspace folders, or matching
  `workspace.exclude` are not discovered as workspace units. Explicit
  `#include` targets are still followed read-only even outside
  roots/excludes.
- Budget code lenses/status bar are controlled by `budget.codeLens`,
  `budget.warnings`, and `experimental.budgetNotifications`. With custom
  budget notifications disabled (editor setting or workspace-root
  `.picolsp.json`), bundled-plugin status bars/snapshots are disabled, but
  standard LSP code lens/diagnostics/hover still provide complete budget
  feedback. Hover breakdown remains available even when `budget.codeLens =
  false`.
- Check that the cart has a `__lua__` section; missing/invalid structure
  produces a warning and no budget lens/hover for that cart.

## Includes and cart analysis

- `#include` directives are recognized only as lowercase `#include` followed
  by one or more ASCII spaces and a non-empty filename through end of line
  (trailing spaces/tabs trimmed). Uppercase/mixed case, tab separators, or
  `# include` are ordinary Lua code and not includes.
- Include targets resolve relative to the root cart/standalone file directory.
  `.p8:N` selects a 0-based tab; `#include` inside included content is not
  expanded (`include-nested`) and self-includes are not recursive.
- Repeated top-level includes expand each time. Missing/unreadable targets,
  directories, `.p8.png`/`.p8.rom` targets, and invalid tab selectors produce
  include diagnostics on the root; run `picolsp check file.p8` to inspect.
- Use `picolsp tokens file.p8` to see per-tab/per-file contributions and
  structural/include warnings; use `picolsp check` for the complete
  diagnostic set.

## Configuration and meta files

- Only the workspace-root `.picolsp.json` is read by the server; nested
  configs are ignored. In CLI commands, config is found by walking up to the
  nearest `.git` boundary and using the outermost `.picolsp.json` in that
  range.
- Invalid JSON ignores the whole file (defaults/editor settings apply);
  invalid individual keys warn and fall back per key. Unknown keys are
  reported in warnings. Compare against
  [`docs/schemas/picolsp.schema.json`](schemas/picolsp.schema.json) and the
  [configuration reference](CONFIGURATION.md).
- Editor settings (`picolsp` section) override `.picolsp.json` keys; arrays
  replace lower layers while `diagnostics.severities` merges key-wise.
- Meta stubs require `metaFiles` globs in the workspace-root config (or editor
  settings). Globs are POSIX-style and relative to the workspace folder;
  hidden/excluded directories are skipped; configured meta files are loaded
  even without `---@meta`, never count toward cart budgets, and report their
  own diagnostics on the meta file document. Precedence is embedded catalog <
  meta files < inline cart declarations.
- Severity overrides only accept known budget/type/annotation codes; use
  `---@diagnostic disable-next-line: <code>` (or `disable`/`enable`/
  `disable-line`) for type/annotation/lint diagnostics. Directives do not
  suppress syntax, budget, cart, or include diagnostics. Lint rules are
  controlled by `lint.preset` (default `recommended`; use `off` to disable) and
  `diagnostics.severities`; quick fixes/auto-fix are available from editors
  and `source.fixAll.picolsp` on save (Neovim `fix_on_save`; VS Code
  contributes an `editor.codeActionsOnSave` default for `[pico8]`/
  `[pico8-lua]`, overridable/disableable with `"never"` in language-scoped
  settings).

## Formatting and quick fixes

- Formatting changes whitespace/indentation only; it never rewrites
  identifiers, comments, PICO-8 shorthand, header/non-code cart bytes,
  `#include` lines, or `-->8` markers, and preserves line endings/BOM.
- If formatting would make an in-limit cart exceed the PICO-8 character limit,
  the request fails with
  `formatting would exceed PICO-8 character limit: <newUsed> / <limit>` and no
  edits are applied. Already-over-limit units may be formatted.
- Quick fixes are conservative: suppress type diagnostics with
  `---@diagnostic`, replace unique typo candidates for `undefined-global`/
  `unknown-field`, and remove malformed annotation-only lines. There are no
  extract-include or meta-stub refactor actions.

## CLI issues

- `tokens` rejects `.p8.png`/`.p8.rom` and tracks cart/include structural
  diagnostics only; `check` reports the full diagnostic set and treats an
  existing binary cart as a warning while missing/unreadable files are I/O
  errors.
- Both commands exit `1` on usage/I/O errors or error-severity diagnostics;
  warnings/information/hints alone exit `0`. Use `--json` for machine-readable
  output; diagnostics report origin byte offsets and human mode prints
  1-based line/column.
- Include `--` before paths that start with `-`; stdin `-` can only be read
  once per invocation.
- `stdout` is reserved for LSP frames in server mode; use `--log-file` if your
  client needs clean output and capture server logs separately.
- The `--tcp` flag is a debug-only listener with no authentication/TLS and one
  sequential session per connection; keep it on loopback and do not expose it
  to untrusted networks.
