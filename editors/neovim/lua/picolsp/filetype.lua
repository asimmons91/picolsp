-- Filetype detection for PICO-8 carts and workspace Lua files.
local M = {}

local function plugin_opts()
  local init = package.loaded["picolsp"] or package.loaded["picolsp.init"]
  if type(init) == "table" and type(init._state) == "table" then
    return init._state.opts
  end
  return nil
end

--- True when `path` is inside a directory tree containing a .p8 cart.
function M.is_pico8_workspace(path)
  if type(path) ~= "string" or path == "" then
    return false
  end
  if path:match("^%a[%w+.-]*://") then
    return false
  end
  local dir = vim.fs.dirname(vim.fn.fnamemodify(path, ":p"))
  if not dir or dir == "" then
    return false
  end
  local found = vim.fs.find(function(name)
    return name:lower():match("%.p8$") ~= nil
  end, { upward = true, path = dir, type = "file", limit = 1 })
  return found ~= nil and found[1] ~= nil
end

--- Filetype callback for `.lua` files.
function M.lua_filetype(path, _bufnr)
  if type(path) ~= "string" or path:lower():match("%.lua$") == nil then
    return "lua"
  end
  local opts = plugin_opts()
  if opts and opts.lua_attachment ~= "auto" then
    return "lua"
  end
  if M.is_pico8_workspace(path) then
    return "pico8-lua"
  end
  return "lua"
end

--- Register `.p8` and workspace-aware `.lua` filetype detection.
function M.register()
  vim.filetype.add({
    extension = {
      p8 = "pico8",
      lua = M.lua_filetype,
    },
  })
end

return M
