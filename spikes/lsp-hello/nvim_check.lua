-- Headless Neovim verification for the lsp-hello spike.
-- Usage: nvim --headless -u NONE -l nvim_check.lua /path/to/lsp-hello

local binary = arg[1]
if not binary or binary == "" then
  io.stderr:write("usage: nvim --headless -u NONE -l nvim_check.lua /path/to/lsp-hello\n")
  os.exit(2)
end

local dir = vim.fn.tempname()
vim.fn.mkdir(dir, "p")
local cart = dir .. "/main.p8"
local f = assert(io.open(cart, "w"))
f:write("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nprint(\"hello\")\n")
f:close()

vim.cmd("edit " .. vim.fn.fnameescape(cart))
vim.bo.filetype = "pico8"
local bufnr = vim.api.nvim_get_current_buf()
local uri = vim.uri_from_bufnr(bufnr)

local diagnostics = {}
local orig = vim.lsp.handlers["textDocument/publishDiagnostics"]
vim.lsp.handlers["textDocument/publishDiagnostics"] = function(err, params, ctx)
  table.insert(diagnostics, { err = err, params = params })
  if orig then
    orig(err, params, ctx)
  end
end

-- Wrap the server so the check can verify the real process exit status even
-- after Neovim stops tracking the client.
local status_file = dir .. "/exit_code"
local log_file = dir .. "/server.log"
local wrapper = '"$1" 2>"$3"; code=$?; printf "%s" "$code" > "$2"'

local client_id = vim.lsp.start({
  name = "lsp-hello",
  cmd = { "/bin/sh", "-c", wrapper, "sh", binary, status_file, log_file },
  root_dir = dir,
})
assert(client_id, "vim.lsp.start returned nil client id")

local function fail(msg)
  io.stderr:write("NVIM_CHECK_FAIL: " .. msg .. "\n")
  os.exit(1)
end

local ready = vim.wait(5000, function()
  local c = vim.lsp.get_client_by_id(client_id)
  return c ~= nil and c.initialized == true
end, 20)
if not ready then
  fail("client did not initialize")
end
print("NVIM_CHECK_PASS initialize")

local client = vim.lsp.get_client_by_id(client_id)
local lens = client:request_sync("textDocument/codeLens", {
  textDocument = { uri = uri },
}, 3000, bufnr)
if not lens or lens.err or type(lens.result) ~= "table" or #lens.result ~= 1 then
  fail("codeLens request failed: " .. vim.inspect(lens))
end
if lens.result[1].command.title == "" then
  fail("codeLens has empty title")
end
print("NVIM_CHECK_PASS codeLens")

local got_diag = vim.wait(3000, function()
  return #diagnostics > 0
end, 20)
if not got_diag then
  fail("no publishDiagnostics notification received")
end
local d = diagnostics[1].params
if d.uri ~= uri or #d.diagnostics ~= 1 then
  fail("unexpected diagnostics payload: " .. vim.inspect(d))
end
local src = d.diagnostics[1].source
if type(src) == "table" then
  src = src.value
end
if src ~= "picolsp-lsp-hello" then
  fail("unexpected diagnostic source: " .. tostring(src))
end
print("NVIM_CHECK_PASS publishDiagnostics")

-- Cancellation path: start a picolsp/sleep request and cancel it. Neovim
-- suppresses RequestCancelled responses from user callbacks, so verify the
-- server observed the cancellation via its stderr log.
local req_ok, req_id = client:request("picolsp/sleep", {}, function() end, bufnr)
if not req_ok or not req_id then
  fail("failed to start cancellation request: " .. vim.inspect(req_ok) .. " " .. vim.inspect(req_id))
end
client:cancel_request(req_id)
local function server_log()
  local lf = io.open(log_file, "r")
  if not lf then
    return ""
  end
  local content = lf:read("*a") or ""
  lf:close()
  return content
end
if not vim.wait(2000, function()
  return server_log():find("picolsp/sleep cancelled", 1, true) ~= nil
end, 20) then
  fail("server did not observe cancellation of picolsp/sleep: " .. server_log())
end
print("NVIM_CHECK_PASS cancellation")

local shutdown = client:request_sync("shutdown", nil, 3000, bufnr)
if not shutdown or shutdown.err then
  fail("shutdown failed: " .. vim.inspect(shutdown))
end
local notified = client:notify("exit", nil)
if notified == false then
  fail("failed to send exit notification")
end

local exited = vim.wait(3000, function()
  local sf = io.open(status_file, "r")
  if not sf then
    return false
  end
  local content = sf:read("*a") or ""
  sf:close()
  return content ~= ""
end, 20)
if not exited then
  fail("server process did not exit promptly after exit notification")
end
local sf = assert(io.open(status_file, "r"))
local exit_code = vim.trim(sf:read("*a") or "")
sf:close()
if exit_code ~= "0" then
  fail("server exit code = " .. exit_code .. ", want 0")
end
print("NVIM_CHECK_PASS shutdown/exit (exit code 0)")
os.exit(0)
