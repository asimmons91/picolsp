-- Register PicoLSP filetypes when Neovim or lazy.nvim loads ftdetect.
-- Kept bootstrap-safe because lazy.nvim sources ftdetect before adding the
-- plugin directory to 'runtimepath'.
local source = debug.getinfo(1, "S").source:sub(2)
local root = vim.fn.fnamemodify(source, ":p:h:h")
local ok, filetype = pcall(dofile, root .. "/lua/picolsp/filetype.lua")
if ok and type(filetype) == "table" and type(filetype.register) == "function" then
  filetype.register()
else
  vim.filetype.add({ extension = { p8 = "pico8" } })
end
