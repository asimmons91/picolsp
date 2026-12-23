-- :checkhealth picolsp support.
local M = {}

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
