-- Load guard for PicoLSP. User commands are registered by require('picolsp').setup().
if vim.g.loaded_picolsp then
  return
end
vim.g.loaded_picolsp = 1
