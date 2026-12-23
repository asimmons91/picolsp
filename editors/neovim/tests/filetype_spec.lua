local t = require("tests.harness")
local config = require("picolsp.config")
local filetype = require("picolsp.filetype")

local function write_file(path, data)
  local f = assert(io.open(path, "w"))
  f:write(data)
  f:close()
end

local function match(path)
  return vim.filetype.match({ filename = path })
end

t.test("ftdetect registers .p8 and workspace-aware .lua filetypes", function()
  local root = vim.fn.tempname()
  local plain = root .. "/plain"
  local project = root .. "/project"
  local nested = project .. "/src/deep"
  vim.fn.mkdir(plain, "p")
  vim.fn.mkdir(nested, "p")
  write_file(project .. "/game.p8", "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nx=1\n")
  write_file(project .. "/lib.lua", "function helper()\n  return 1\nend\n")
  write_file(nested .. "/deep.lua", "x=1\n")
  write_file(plain .. "/outside.lua", "x=1\n")

  dofile(vim.g.picolsp_plugin_root .. "/ftdetect/picolsp.lua")
  t.eq(match(project .. "/game.p8"), "pico8")
  t.eq(match(project .. "/lib.lua"), "pico8-lua", "workspace lua")
  t.eq(match(nested .. "/deep.lua"), "pico8-lua", "nested workspace lua")
  t.eq(match(plain .. "/outside.lua"), "lua", "non-PICO-8 lua")

  t.eq(filetype.is_pico8_workspace(project .. "/src/new.lua"), true)
  t.eq(filetype.is_pico8_workspace(plain .. "/new.lua"), false)
  t.eq(filetype.is_pico8_workspace("untitled://buffer"), false)
  t.eq(filetype.lua_filetype("", 0), "lua")
end)

t.test("lua_attachment overrides automatic workspace detection", function()
  local root = vim.fn.tempname()
  vim.fn.mkdir(root, "p")
  write_file(root .. "/game.p8", "pico-8 cartridge\n__lua__\nx=1\n")
  local lib = root .. "/lib.lua"
  write_file(lib, "x=1\n")
  local pico = require("picolsp")
  local previous = pico._state.opts
  local ok, err = pcall(function()
    pico._state.opts = config.resolve({ lua_attachment = "never" })
    t.eq(match(lib), "lua", "never keeps plain lua")
    pico._state.opts = config.resolve({ lua_attachment = "always" })
    t.eq(match(lib), "lua", "always keeps plain lua")
    pico._state.opts = config.resolve({ lua_attachment = "auto" })
    t.eq(match(lib), "pico8-lua", "auto detects workspace lua")
  end)
  pico._state.opts = previous
  if not ok then
    error(err)
  end
end)
