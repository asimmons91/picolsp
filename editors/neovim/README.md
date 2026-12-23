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
  -- server_log_level = 'warn',
  -- log_file = nil,                      -- default: stdpath('cache')/picolsp/picolsp.log
  settings = {
    -- Mirrors the server's picolsp settings section; .picolsp.json remains
    -- the repo-shared configuration.
    -- budget = { warningThreshold = 90 },
  },
})
```

For lazy plugin managers, `plugin/picolsp.lua` is only a load guard; user
commands are registered by `setup()`.

At least one of these must be true to attach the language client to Pico-8
buffers:

- `.p8` buffers use filetype `pico8` (registered automatically by `setup()`).
- Standalone PICO-8 `.lua` buffers use filetype `pico8-lua` (via filetype
  rules, `vim.filetype.add`, or `:PicoLSPEnableLua`).
- `lua_attachment = "auto"` attaches plain `lua` buffers when the nearest
  project root contains `.picolsp.json` or any `.p8` file; `"always"` attaches
  all `lua` buffers (the server remains inert for unrelated files); `"never"`
  only attaches `pico8`/`pico8-lua`.

Plain `lua` buffers that are included by a discovered cart are analyzed in the
parent cart context. Opening a plain `lua` buffer never opts it into standalone
mode; use `:PicoLSPEnableLua` or `files.standaloneLuaGlobs` for standalone
units.

## Binary resolution

1. `opts.cmd` explicit server binary path.
2. `picolsp` executable on `PATH` (covers Mason or system installs).
3. Cached `stdpath('data')/picolsp/<version>/picolsp[.exe]`.
4. If `auto_download = true`, download and verify the pinned/configured
   version from GitHub Releases (see below); otherwise show an error with
   install instructions. Discovery/download failure never prevents Neovim
   from starting.

### Download contract and security

Downloads use HTTPS from
`https://github.com/asimmons91/picolsp/releases/download/v<version>/`:

- `picolsp_<version>_<goos>_<goarch>.tar.gz` on Linux/Darwin, `.zip` on
  Windows (`goos` = `linux|darwin|windows`, `goarch` = `amd64|arm64`).
- `checksums.txt` lists `<64-hex-sha256>  <asset-filename>` lines.
- The archive SHA-256 is verified with `vim.fn.sha256` against `checksums.txt`
  before extraction. Missing checksum entries or mismatches fail closed and
  delete temporary files.
- The archive is extracted into a temporary directory under the cache with
  `tar`/`unzip`; the extracted `picolsp[.exe]` is optionally checked against a
  published binary checksum line, marked executable, and atomically swapped
  into `<cache>/<version>/picolsp[.exe]`. A failed check or extraction leaves
  any previous binary intact.
- Old cached versions are removed after a successful swap.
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
        color = function()
          local hl = require('picolsp').statusline_highlight()
          local link = vim.api.nvim_get_hl(0, { name = hl, link = false })
          return { fg = link.fg and string.format('#%06x', link.fg) or nil }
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

`:checkhealth picolsp` reports the resolved binary, server version, active
clients, log path, and stored snapshot count.

Run the headless test suite from this directory:

```sh
nvim --headless -u tests/minimal_init.lua -l tests/run.lua
```

The tests cover configuration/SemVer helpers, downloader and checksum
verification (using a fake archive and mocked downloader), PATH/cmd/cache
binary resolution, statusline formatting/selection, breakdown Markdown, and
real-server integration over stdio (filetype detection, settings,
statusline, commands, opt-in, restart, and version mismatch handling).

## Suggested configuration schema association

The repository configuration schema lives at
`docs/schemas/picolsp.schema.json`. Add a `$schema` line to `.picolsp.json`
for editor completion:

```json
{ "$schema": "../docs/schemas/picolsp.schema.json" }
```
