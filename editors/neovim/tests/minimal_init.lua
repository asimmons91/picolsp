-- Minimal headless test init for the PicoLSP Neovim plugin.
local source = debug.getinfo(1, "S").source:sub(2)
local tests_dir = vim.fn.fnamemodify(source, ":h")
local root = vim.fn.fnamemodify(tests_dir, ":h")
vim.opt.rtp:prepend(root)
vim.opt.swapfile = false
vim.o.hidden = true
vim.g.picolsp_plugin_root = root
vim.g.picolsp_repo_root = vim.fn.fnamemodify(root, ":h:h")
package.path = tests_dir .. "/?.lua;" .. tests_dir .. "/?/init.lua;" .. package.path

-- Running `nvim --headless -u tests/minimal_init.lua` with no explicit script
-- or command runs the full headless test suite; -l tests/run.lua also works.
local explicit = false
for _, arg in ipairs(vim.v.argv or {}) do
  if arg == "-l" or arg == "-c" or arg == "--cmd" or arg == "-S" or arg:sub(1, 1) == "+" then
    explicit = true
    break
  end
end
if not explicit then
  vim.api.nvim_create_autocmd("VimEnter", {
    once = true,
    callback = function()
      vim.schedule(function()
        require("tests.run")
      end)
    end,
  })
end
