# PicoLSP for Neovim

A thin Neovim 0.11+ plugin for the PicoLSP language server. It uses Neovim's
built-in `vim.lsp.config()` / `vim.lsp.enable()` and has no dependency on
`nvim-lspconfig`, Mason, or a statusline plugin.

## Requirements

- Neovim **0.11+**
- `curl` for optional verified server downloads
- `tar` (Linux/Darwin) or `unzip` (Windows) for archive extraction
- A PicoLSP server binary (see [Binary resolution](#binary-resolution))

## Installation

Add this directory to Neovim's runtime path with your plugin manager (for
example a local `editors/neovim` path package), then call `setup()`:

```lua
require('picolsp').setup({
  -- cmd = '/absolute/path/to/picolsp', -- optional explicit override
  -- auto_download = false,              -- opt-in GitHub release download
  -- server_version = '0.4.0',           -- pinned release version
  -- lua_attachment = 'auto',            -- auto | always | never
  -- format_on_save = true,              -- format attached buffers before write
  -- fix_on_save = true,                 -- apply safe lint auto-fixes before formatting
  -- server_log_level = 'warn',
  -- log_file = nil,                      -- default: stdpath('cache')/picolsp/picolsp.log
  settings = {
    -- Mirrors the server's picolsp settings section; .picolsp.json remains
    -- the repo-shared configuration.
    -- budget = { warningThreshold = 90 },
    -- lint = { preset = 'recommended' },
  },
})
```

`plugin/picolsp.lua` is only a load guard; `ftdetect/picolsp.lua` registers
filetype detection and `setup()` registers commands and enables the LSP
client.

### Filetypes and LuaLS coexistence

- `.p8` buffers use filetype `pico8`.
- With the default `lua_attachment = "auto"`, `.lua` buffers inside a `.p8`
  workspace (a `.p8` cart in the same directory or an ancestor) are detected
  as `pico8-lua`. PicoLSP attaches to them; plain `lua` servers such as
  `lua_ls` (including LazyVim's default `lua_ls` setup) do not attach there.
- `.lua` files outside a PICO-8 workspace stay filetype `lua` and are left to
  `lua_ls`/other Lua tooling. Plain `lua` buffers in a project context
  (`.picolsp.json` or `.p8` marker) are also attached by `"auto"` as a
  fallback and remain visible to `lua_ls`.
- Included `.lua` files are still analyzed in parent cart context even when
  detected as `pico8-lua`; `.lua` files not included by a cart use standalone
  mode. Opening a plain `lua` buffer never opts it into standalone mode; use
  `:PicoLSPEnableLua` or `files.standaloneLuaGlobs` for standalone units.
- `lua_attachment = "never"` keeps `.lua` as plain `lua`, disables automatic
  `.lua` detection/attachment, and only attaches `pico8`/`pico8-lua` (use
  `:PicoLSPEnableLua` or an explicit filetype rule to opt in).
- `lua_attachment = "always"` keeps `.lua` as plain `lua` and attaches
  PicoLSP to all `lua` buffers (the server remains inert outside PICO-8
  contexts). Use it only if you do not also need `lua_ls` on those buffers.

## LazyVim and lazy.nvim

PicoLSP uses Neovim 0.11's built-in LSP APIs, so LazyVim's `nvim-lspconfig`
setup and default LSP keymaps work without changes. Because the plugin lives
in the monorepo subdirectory `editors/neovim/`, a lazy.nvim `owner/repo` URL
would not find `lua/picolsp/`; point `dir` at a local checkout (a future
standalone plugin repository could enable URL installs).

Add `~/.config/nvim/lua/plugins/picolsp.lua`:

```lua
return {
  {
    dir = vim.fn.expand('~/src/picolsp/editors/neovim'),
    name = 'picolsp',
    main = 'picolsp',
    lazy = false, -- setup() registers commands, filetypes, and the LSP client
    opts = {
      -- cmd = vim.fn.expand('~/.local/bin/picolsp'),
      -- auto_download = true,
      settings = {
        budget = { warningThreshold = 85 },
        formatter = { columnWidth = 80, quoteStyle = 'autoPreferDouble' },
      },
    },
    keys = {
      { '<leader>cpb', '<cmd>PicoLSPBudget<cr>', desc = 'PICO-8 budget breakdown' },
      { '<leader>cpi', '<cmd>PicoLSPInfo<cr>', desc = 'PICO-8 server info' },
      { '<leader>cpl', '<cmd>PicoLSPLog<cr>', desc = 'PICO-8 server log' },
      { '<leader>cpr', '<cmd>PicoLSPRestart<cr>', desc = 'PICO-8 restart server' },
      { '<leader>cpf', '<cmd>lua vim.lsp.buf.format({ async = false })<cr>', desc = 'PICO-8 format buffer' },
    },
  },
}
```

- `opts` is passed to `require('picolsp').setup(opts)`; `main = 'picolsp'`
  selects the module because the plugin directory is not named `picolsp`.
- `lazy = false` is recommended so setup, filetype detection, and LSP
  attachment are ready before the first buffer. If you prefer filetype
  lazy-loading, use `ft = { 'pico8', 'pico8-lua' }` (both are needed because
  workspace `.lua` files are detected as `pico8-lua`); `ftdetect/picolsp.lua`
  makes that work. Add `cmd` or `keys` triggers if you want to load the plugin
  from non-PICO-8 buffers too.
- Mason does not package `picolsp`; install the server on `PATH`, set `cmd`,
  or enable `auto_download = true` (requires a published release).
- LazyVim's default LSP mappings (`K`, `gd`, `<leader>ca`, `<leader>cr`, ...)
  attach through its normal `LspAttach` hook; no PicoLSP-specific LSP setup is
  needed. The keys above avoid LazyVim defaults.
- LazyVim's `lua_ls` only runs on plain `lua` buffers. In PICO-8 projects
  with a `.p8` cart, `.lua` files are `pico8-lua`, so `lua_ls` stays out of
  the way without disabling LazyVim's Lua LSP; outside PICO-8 projects `.lua`
  remains `lua`. Included `.lua` files keep parent-cart analysis. For a
  Lua-only PICO-8 project with `.picolsp.json` and no `.p8` cart, plain `lua`
  stays `lua`; configure `lua_ls` globals or add a `pico8-lua` filetype rule
  for those files.

LazyVim lualine component:

```lua
return {
  'nvim-lualine/lualine.nvim',
  opts = function(_, opts)
    table.insert(opts.sections.lualine_x, {
      function() return require('picolsp').statusline() end,
      cond = function() return require('picolsp').statusline() ~= '' end,
      color = function()
        local hl = require('picolsp').statusline_highlight()
        local resolved = vim.api.nvim_get_hl(0, { name = hl, link = false })
        return { fg = resolved.fg and string.format('#%06x', resolved.fg) or nil }
      end,
    })
  end,
}
```

Run `:checkhealth picolsp` to verify filetype registration, LSP config/enabled
state, binary resolution, and active clients when tuning a LazyVim setup.

## Binary resolution

1. `opts.cmd` explicit server binary path.
2. `picolsp` executable on `PATH` (covers Mason or system installs).
3. Cached `stdpath('data')/picolsp/0.4.0/picolsp[.exe]`.
4. If `auto_download = true`, download and verify the pinned/configured
   version from GitHub Releases (see below); otherwise show an error with
   install instructions. Discovery/download failure never prevents Neovim
   from starting.

### Download contract and security

Downloads use HTTPS from
`https://github.com/asimmons91/picolsp/releases/download/v0.4.0/`:

- `picolsp_0.4.0_<goos>_<goarch>.tar.gz` on Linux/Darwin, `.zip` on
  Windows (`goos` = `linux|darwin|windows`, `goarch` = `amd64|arm64`).
- `checksums.txt` lists `<64-hex-sha256>  <asset-filename>` lines.
- The archive SHA-256 is verified with `vim.fn.sha256` against `checksums.txt`
  before extraction. Missing checksum entries or mismatches fail closed and
  delete temporary files.
- The archive is extracted into a temporary directory under the cache with
  `tar`/`unzip`; the extracted `picolsp[.exe]` is optionally checked against a
  published binary checksum line, marked executable, and atomically swapped
  into `<cache>/0.4.0/picolsp[.exe]`. A failed check or extraction leaves
  any previous binary intact.
- Other cached versions and unrelated temporary directories are left intact;
  only this install's temporary download/extract directory and lock are cleaned.
- `auto_download` runs only during setup/start when no binary exists; there
  are no background loops or silent self-updates. `:PicoLSPUpdate`
  explicitly re-downloads the configured/pinned version with verification. If
  `opts.cmd` is set, update refuses and reports the override.

Server stderr/logs are appended to `opts.log_file` or
`stdpath('cache')/picolsp/picolsp.log`; each session starts with a timestamped
plugin/server version header.

## Commands and default mappings

No default keybindings are installed. User commands:

| Command | Purpose |
|---|---|
| `:PicoLSPRestart` | Restart the PicoLSP language client. |
| `:PicoLSPLog` | Open the server log file. |
| `:PicoLSPBudget` | Open the Markdown budget breakdown for the active buffer. |
| `:PicoLSPInfo` | Show plugin, server, PICO-8, and budget protocol versions. |
| `:PicoLSPUpdate` | Download/verify and swap the configured server version. |
| `:PicoLSPEnableLua` | Switch the current buffer to filetype `pico8-lua` and attach. |

Suggested mappings:

```lua
vim.keymap.set('n', '<leader>pr', '<cmd>PicoLSPRestart<cr>', { desc = 'PicoLSP restart' })
vim.keymap.set('n', '<leader>pb', '<cmd>PicoLSPBudget<cr>', { desc = 'PicoLSP budget breakdown' })
vim.keymap.set('n', '<leader>pl', '<cmd>PicoLSPLog<cr>', { desc = 'PicoLSP log' })
```

## Linting, quick fixes, and fix/format on save

Lint diagnostics come from the server using its standard LSP diagnostics;
`lint.preset` defaults to `recommended` (`off` disables, `strict` adds
stricter checks). Use Neovim's built-in quick-fix UI
(`vim.lsp.buf.code_action()`, or LazyVim's default quick-fix mapping) to
apply a single lint quick fix or suppress a diagnostic with
`---@diagnostic`. The server advertises `source.fixAll.picolsp` for
document-scoped auto-fix all.

The save hook runs **both** lint auto-fix and formatting by default:
`fix_on_save = true` requests `source.fixAll.picolsp` and applies its edits
first, then `format_on_save = true` requests document formatting, then writes.
Newly added lint-fix code is therefore formatted before writing. Disable
either independently:

```lua
require('picolsp').setup({
  fix_on_save = false,     -- keep formatting, skip lint auto-fix
  -- format_on_save = false, -- skip formatting
})
```

If either step fails (for example a server error, verification/budget
refusal, timeout, or edit-application failure), the write is aborted: the
file is not modified, the buffer stays modified, and an error notification
names the failure. Buffers without an attached PicoLSP client write normally;
with both options `false` no save hook is installed.

## Formatting

Formatting uses the PicoLSP server's standard LSP document/range formatting
providers; the plugin does not add formatting commands or default keymaps.
Use Neovim's built-in `vim.lsp.buf.format()` for whole-buffer formatting and
`vim.lsp.buf.format({ range = { start, ['end'] } })` (or visual selection) for
range formatting. Suggested manual mapping:

```lua
vim.keymap.set('n', '<leader>pf', '<cmd>lua vim.lsp.buf.format({ async = false })<cr>', { desc = 'PICO-8 format buffer' })
```

Format on save is **enabled by default** for PicoLSP-attached buffers
(`pico8`, `pico8-lua`, and opted-in `lua` buffers according to
`lua_attachment`), together with `fix_on_save`. Before writing, the plugin
synchronously requests `source.fixAll.picolsp` (when `fix_on_save` is true),
applies the edits, then requests `textDocument/formatting` using the buffer's
`tabstop`/`expandtab` formatting options (when `format_on_save` is true), and
writes the file. Formatting behavior on failure matches the save hook above.

Formatter style options use the existing `settings` pass-through table and
the server's `picolsp` configuration section (`.picolsp.json` remains the
repo-shared config). For example:

```lua
require('picolsp').setup({
  settings = {
    formatter = {
      columnWidth = 80,
      lineEndings = 'preserve',
      quoteStyle = 'autoPreferDouble',
      callParentheses = 'none',
      spaceAfterFunctionNames = 'never',
      blockNewlineGaps = 'never',
      collapseSimpleStatement = 'never',
      sortRequires = false,
    },
  },
})
```

## Statusline and budget snapshots

```lua
local budget = require('picolsp').statusline(bufnr) -- compact text or ""
local status = require('picolsp').status(bufnr)
-- status = { text, snapshots, primary } or nil
local hl = require('picolsp').statusline_highlight(bufnr)
-- 'PicoLSPBudgetOk' | 'PicoLSPBudgetWarn' | 'PicoLSPBudgetOver'
```

The compact format is shared with the VS Code extension:

```text
<prefix> <tokenUsed>/<tokenLimit> tok · <charUsed>/<charLimit> ch<flags><parents>
```

- `prefix`: `PICO-8` for carts, `PICO-8 (standalone)` for standalone units.
- `flags`: ` !` for warning level, ` !!` for over-limit.
- `parents`: ` (+N)` for an included `.lua` with multiple parent carts; parent
  snapshots are sorted by `unit.uri` ascending and the first is `primary`.

Active buffer selection follows the cart/standalone snapshot for that buffer,
or the parent cart snapshots for an included `.lua`; unrelated buffers return
`""` / `nil`. Multiple open carts follow the active buffer (no workspace
aggregation).

Default statusline item:

```lua
vim.o.statusline = "%<%f %h%m%r%=[PicoLSP] " .. "%{require('picolsp').statusline()}"
```

lualine component:

```lua
require('lualine').setup({
  sections = {
    lualine_x = {
      {
        function() return require('picolsp').statusline() end,
        cond = function() return require('picolsp').statusline() ~= '' end,
        color = function()
          local hl = require('picolsp').statusline_highlight()
          local resolved = vim.api.nvim_get_hl(0, { name = hl, link = false })
          return { fg = resolved.fg and string.format('#%06x', resolved.fg) or nil }
        end,
      },
    },
  },
})
```

heirline component:

```lua
local Budget = {
  provider = function() return require('picolsp').statusline() end,
  hl = function()
    return { fg = nil, bg = nil } -- apply require('picolsp').statusline_highlight() linkage in your theme
  end,
}
```

Highlight groups `PicoLSPBudgetOk`, `PicoLSPBudgetWarn`, and
`PicoLSPBudgetOver` default-link to `Normal`, `DiagnosticWarn`, and
`DiagnosticError`. The `PicoLSPBudget` `User` event fires on snapshot and
active-context changes with `data.uri`.

`opts.statusline = { enabled = true, format = function(snapshot, state)
return ... end }` can override the compact text; `state` contains `snapshots`,
`primary`, `uri`, `bufnr`, and `parents`.

## Budget breakdown

`:PicoLSPBudget` opens a Markdown scratch buffer with one section per relevant
snapshot (a parent section per cart for an included `.lua`), totals, the
contribution table, and `This file contributes: ... (occurrences: N)` for
included files. Breakdown data comes from stored protocol snapshots only.

## Version compatibility and fallback

On server initialization the plugin checks `serverInfo.version` and the
server's `experimental.picolsp.budget.versions` capability:

- A server older than `MIN_SERVER_VERSION` (`0.4.0`) or with no common
  budget protocol version shows a clear error naming the plugin version,
  required minimum server version, and detected version, and disables custom
  budget features. Standard LSP features (code lens, diagnostics, hover)
  remain enabled and provide complete budget feedback.
- A newer server is allowed; features are negotiated by capabilities.
- A missing or unparseable version warns once and proceeds cautiously,
  enabling the custom protocol only if capabilities negotiate.
- Unknown JSON fields are ignored for forward compatibility.

## Health check and tests

`:checkhealth picolsp` reports setup status, `.p8` filetype detection
registration, the `.lua` detection policy, PicoLSP LSP config/enabled state,
the resolved binary and server version, active clients, log path, and stored
snapshot count.

Run the headless test suite from this directory:

```sh
nvim --headless -u tests/minimal_init.lua -l tests/run.lua
```

The tests cover configuration/SemVer helpers, downloader and checksum
verification (using a fake archive and mocked downloader), PATH/cmd/cache
binary resolution, statusline formatting/selection, breakdown Markdown,
filetype/ftdetect detection (`pico8-lua` versus `lua`), health-check output,
and real-server integration over stdio (filetype detection, settings,
statusline, commands, opt-in, restart, version mismatch handling, and
format-on-save success/disable/error-abort behavior).

## Suggested configuration schema association

The repository configuration schema lives at
`docs/schemas/picolsp.schema.json`. Add a `$schema` line to `.picolsp.json`
for editor completion:

```json
{ "$schema": "../docs/schemas/picolsp.schema.json" }
```
