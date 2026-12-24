-- User commands for the PicoLSP Neovim plugin.
local statusline = require("picolsp.statusline")
local binary = require("picolsp.binary")

local M = {}

local function init()
  return require("picolsp")
end

function M.restart()
  return init().restart()
end

function M.log()
  local i = init()
  local opts = i.get_options()
  local path = binary.log_path(opts, i._state.deps)
  local dir = vim.fs.dirname(path)
  if dir and dir ~= "" and dir ~= "." then
    vim.fn.mkdir(dir, "p")
  end
  local f = io.open(path, "a")
  if not f then
    vim.notify("PicoLSP: could not open log file " .. path, vim.log.levels.ERROR)
    return path
  end
  f:close()
  vim.cmd("edit " .. vim.fn.fnameescape(path))
  return path
end

function M.budget()
  local i = init()
  local bufnr = vim.api.nvim_get_current_buf()
  local snapshots, uri = statusline.relevant_snapshots(bufnr)
  if #snapshots == 0 then
    vim.notify("PicoLSP: no PICO-8 budget context for this buffer", vim.log.levels.INFO)
    return nil
  end
  local md = statusline.breakdown_markdown(snapshots, uri)
  local buf = vim.api.nvim_create_buf(false, true)
  local lines = vim.split(md, "\n", { plain = true })
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
  vim.bo[buf].buftype = "nofile"
  vim.bo[buf].bufhidden = "wipe"
  vim.bo[buf].swapfile = false
  vim.bo[buf].filetype = "markdown"
  vim.bo[buf].modifiable = false
  vim.bo[buf].readonly = true
  vim.cmd("belowright split")
  local win = vim.api.nvim_get_current_win()
  vim.api.nvim_win_set_buf(win, buf)
  vim.wo[win].wrap = true
  return buf, md
end

function M.info()
  local lines = init().info_lines()
  vim.notify(table.concat(lines, "\n"), vim.log.levels.INFO)
  return lines
end

function M.update()
  return init().update_server()
end

function M.enable_lua()
  local bufnr = vim.api.nvim_get_current_buf()
  if vim.bo[bufnr].filetype ~= "pico8-lua" then
    vim.bo[bufnr].filetype = "pico8-lua"
  else
    vim.api.nvim_exec_autocmds("FileType", { buffer = bufnr, modeline = false })
  end
  return bufnr
end

local definitions = {
  { "PicoLSPRestart", "Restart the PicoLSP language server", M.restart },
  { "PicoLSPLog", "Open the PicoLSP server log file", M.log },
  { "PicoLSPBudget", "Show the PICO-8 budget breakdown for the current buffer", M.budget },
  { "PicoLSPInfo", "Show PicoLSP plugin/server/PICO-8/protocol version information", M.info },
  { "PicoLSPUpdate", "Download and verify the configured PicoLSP server version", M.update },
  { "PicoLSPEnableLua", "Opt the current Lua buffer into PicoLSP (filetype pico8-lua)", M.enable_lua },
}

function M.register()
  for _, def in ipairs(definitions) do
    vim.api.nvim_create_user_command(def[1], function()
      def[3]()
    end, { desc = def[2] })
  end
end

M.definitions = definitions

return M
