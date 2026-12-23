-- :checkhealth picolsp support.
local M = {}

local function filetype_matches(filename, expected)
  local ok, matched = pcall(vim.filetype.match, { filename = filename })
  if not ok then
    return false
  end
  if matched == expected then
    return true
  end
  return type(matched) == "table" and vim.tbl_contains(matched, expected)
end

function M.check()
  vim.health.start("picolsp")
  local ok, init = pcall(require, "picolsp")
  if not ok then
    vim.health.error("picolsp plugin failed to load: " .. tostring(init))
    return
  end
  local opts = init.get_options()
  if not init._state.setup_done then
    vim.health.warn("run require('picolsp').setup() to enable PicoLSP")
  else
    vim.health.ok("plugin configured (setup called)")
  end
  if filetype_matches("picolsp-health-probe.p8", "pico8") then
    vim.health.ok("filetype detection registered: .p8 -> pico8")
  else
    vim.health.warn("filetype detection for .p8 is not registered; run require('picolsp').setup() or open a .p8 file")
  end
  if opts.lua_attachment == "auto" then
    vim.health.ok("Lua filetype detection: .lua in a .p8 workspace -> pico8-lua; otherwise lua")
  elseif opts.lua_attachment == "always" then
    vim.health.info("Lua filetype detection: plain lua (PicoLSP attaches to all lua buffers)")
  else
    vim.health.info("Lua filetype detection: plain lua (automatic .lua detection and attachment disabled)")
  end
  local config_registered = false
  local cok, cfg = pcall(function()
    return vim.lsp.config["picolsp"]
  end)
  if cok and type(cfg) == "table" then
    config_registered = true
  end
  local enabled = nil
  if type(vim.lsp.is_enabled) == "function" then
    local eok, value = pcall(vim.lsp.is_enabled, "picolsp")
    if eok then
      enabled = value
    end
  end
  if config_registered and enabled ~= false then
    vim.health.ok("LSP config registered and enabled: picolsp")
  elseif config_registered then
    vim.health.warn("LSP config registered but disabled: picolsp")
  else
    vim.health.warn("LSP config not registered; run require('picolsp').setup()")
  end
  local binary = require("picolsp.binary")
  local path, err, source = binary.resolve(opts, init._state.deps)
  if path then
    vim.health.ok(string.format("server binary resolved from %s: %s", source, path))
    local info, verr = binary.version_info(path, init._state.deps)
    if info then
      vim.health.ok(
        string.format(
          "server version %s (target PICO-8 %s, budget protocols [%s])",
          info.serverVersion,
          info.pico8Version,
          table.concat(info.budgetProtocolVersions or {}, ",")
        )
      )
    else
      vim.health.warn("could not read server version: " .. tostring(verr))
    end
  else
    vim.health.error("server binary not found: " .. tostring(err))
  end
  local clients = vim.lsp.get_clients({ name = "picolsp" })
  vim.health.info(string.format("active PicoLSP clients: %d", #clients))
  local log = binary.log_path(opts, init._state.deps)
  vim.health.info("server log: " .. log)
  local statusline = require("picolsp.statusline")
  local count = 0
  for _ in pairs(statusline.snapshots) do
    count = count + 1
  end
  vim.health.info(string.format("stored budget snapshots: %d", count))
end

return M
