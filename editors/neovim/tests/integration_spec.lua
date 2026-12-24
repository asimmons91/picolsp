local t = require("tests.harness")

local built = {}

local function write_file(path, data)
  local f = assert(io.open(path, "w"))
  f:write(data)
  f:close()
end

local function repo_root()
  return vim.g.picolsp_repo_root
end

local function build_server(version)
  if built[version] then
    return built[version]
  end
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local bin = dir .. "/picolsp"
  local res = vim.system({
    "go",
    "build",
    "-ldflags",
    "-X github.com/asimmons91/picolsp/internal/version.Version=" .. version,
    "-o",
    bin,
    "./cmd/picolsp",
  }, { cwd = repo_root() }):wait()
  assert(res.code == 0, "go build failed: " .. tostring(res.stderr))
  built[version] = bin
  return bin
end

local function stop_clients()
  for _, client in ipairs(vim.lsp.get_clients({ name = "picolsp" })) do
    client:stop(true)
  end
  vim.wait(1500, function()
    return #vim.lsp.get_clients({ name = "picolsp" }) == 0
  end, 10)
end

local function clean_ui()
  pcall(vim.cmd, "silent! only!")
  local scratch = vim.api.nvim_create_buf(false, true)
  vim.api.nvim_set_current_buf(scratch)
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_valid(buf) and buf ~= scratch then
      pcall(vim.api.nvim_buf_delete, buf, { force = true })
    end
  end
end

local function wait_for(timeout, pred, message)
  local ok = vim.wait(timeout, pred, 25)
  if not ok then
    error("timed out waiting for " .. message, 2)
  end
end

local function cart_text(code)
  return "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" .. code
end

local function current_client()
  local clients = vim.lsp.get_clients({ name = "picolsp" })
  return clients[1]
end

t.test("compatibility checks for unparseable, no-common, and disabled modes", function()
  local init = require("picolsp.init")
  local config = require("picolsp.config")
  local opts = config.resolve({})
  local notes = {}
  local function capture(level, msg)
    notes[#notes + 1] = { level = level, msg = msg }
  end
  local ok = init.evaluate_compatibility({
    serverInfo = { version = "dev" },
    capabilities = { experimental = { picolsp = { budget = { versions = { 1 } } } } },
  }, opts, capture)
  t.eq(ok.custom_enabled, true)
  t.eq(ok.protocol_version, 1)
  t.eq(notes[1].level, vim.log.levels.WARN)
  t.match(notes[1].msg, "could not determine server version", "unparseable warning")
  t.match(notes[1].msg, "0%.5%.0", "minimum in warning")

  notes = {}
  ok = init.evaluate_compatibility({
    serverInfo = { version = "0.4.0" },
    capabilities = { experimental = { picolsp = { budget = { versions = { 1 } } } } },
  }, opts, capture)
  t.eq(ok.custom_enabled, false)
  t.eq(ok.reason, "server-too-old")
  t.eq(notes[1].level, vim.log.levels.ERROR)
  t.contains(notes[1].msg, "0.4.0")
  t.contains(notes[1].msg, "0.5.0")
  t.contains(notes[1].msg, "Neovim plugin 0.5.0")
  t.contains(notes[1].msg, "standard LSP features remain available")

  notes = {}
  ok = init.evaluate_compatibility({
    serverInfo = { version = "0.5.0" },
    capabilities = { experimental = { picolsp = { budget = { versions = { 2 } } } } },
  }, opts, capture)
  t.eq(ok.custom_enabled, false)
  t.eq(ok.reason, "no-common-protocol")
  t.eq(notes[1].level, vim.log.levels.ERROR)
  t.contains(notes[1].msg, "no common budget protocol version")
  t.contains(notes[1].msg, "0.5.0")
  t.contains(notes[1].msg, "standard LSP features remain available")

  notes = {}
  local disabled_opts = config.resolve({ settings = { experimental = { budgetNotifications = false } } })
  ok = init.evaluate_compatibility({
    serverInfo = { version = "0.5.0" },
    capabilities = { experimental = { picolsp = { budget = { versions = { 2 } } } } },
  }, disabled_opts, capture)
  t.eq(ok.custom_enabled, false)
  t.eq(ok.reason, "config-disabled")
  t.eq(#notes, 0, "config-disabled should not error")
end)

t.test("real server integration: attach, settings, statusline, commands, opt-in", function()
  local bin = build_server("0.5.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local lib = project .. "/lib.lua"
  local log_path = project .. "/picolsp.log"
  write_file(game, cart_text("x=1\n#include lib.lua\n"))
  write_file(lib, "function helper()\n  return 1\nend\n")
  clean_ui()
  stop_clients()
  local statusline = require("picolsp.statusline")
  local pico = require("picolsp")
  pico.setup({
    cmd = bin,
    log_file = log_path,
    settings = { budget = { warningThreshold = 95 }, formatter = { quoteStyle = "forceSingle" } },
  })
  for _, cmd in ipairs({
    "PicoLSPRestart",
    "PicoLSPLog",
    "PicoLSPBudget",
    "PicoLSPInfo",
    "PicoLSPUpdate",
    "PicoLSPEnableLua",
  }) do
    t.eq(vim.fn.exists(":" .. cmd), 2, "command :" .. cmd)
  end
  vim.cmd("edit " .. vim.fn.fnameescape(game))
  t.eq(vim.bo.filetype, "pico8")
  wait_for(10000, function()
    return statusline.statusline(0) ~= ""
  end, "cart statusline snapshot")
  local game_uri = vim.uri_from_bufnr(0)
  local client = current_client()
  t.ok(client ~= nil, "client attached")
  local compat = pico._state.compat[client.id]
  t.ok(compat ~= nil and compat.custom_enabled == true, "custom protocol negotiated")
  t.eq(compat.protocol_version, 1)
  t.eq(client.settings.picolsp.budget.warningThreshold, 95)
  t.eq(client.settings.picolsp.formatter.quoteStyle, "forceSingle")
  local st = pico.status(0)
  t.ok(st ~= nil)
  t.eq(st.primary.unit.uri, game_uri)
  t.eq(st.primary.warningThreshold, 95, "settings pulled by server")
  t.match(st.text, "^PICO%-8 %d+/8192 tok · %d+/65535 ch$")
  t.eq(pico.statusline(0), st.text)
  -- Log file has plugin session header and server log path.
  wait_for(2000, function()
    local f = io.open(log_path, "r")
    if not f then
      return false
    end
    local data = f:read("*a")
    f:close()
    return data:find("PicoLSP Neovim plugin 0.5.0", 1, true) ~= nil
  end, "log header")
  -- :PicoLSPBudget creates a Markdown scratch buffer with canonical content.
  local budget_buf, md = require("picolsp.commands").budget()
  t.ok(budget_buf ~= nil)
  t.contains(md, "# PICO-8 Budget — game.p8")
  t.contains(md, "**Warning threshold:** 95%")
  t.contains(md, "| **Total** | |")
  t.eq(vim.bo[budget_buf].filetype, "markdown")
  pcall(vim.cmd, "close")
  pcall(vim.api.nvim_buf_delete, budget_buf, { force = true })
  -- :PicoLSPLog opens the log file.
  local log_cmd_path = require("picolsp.commands").log()
  t.eq(log_cmd_path, log_path)
  t.eq(vim.api.nvim_buf_get_name(0), log_path)
  vim.cmd("buffer " .. vim.api.nvim_get_current_buf()) -- no-op; switch back below
  -- Find the original game buffer and return to it.
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_get_name(buf) == game then
      vim.api.nvim_set_current_buf(buf)
      break
    end
  end
  -- Info includes plugin/server/PICO-8/protocol versions.
  local lines = table.concat(pico.info_lines(), "\n")
  t.contains(lines, "PicoLSP plugin version: 0.5.0")
  t.contains(lines, "Server version: 0.5.0")
  t.contains(lines, "Target PICO-8 version: 0.2.7")
  t.contains(lines, "plugin [1], server [1]")
  -- Health check reports filetype detection, LSP config/enabled state, and binary.
  local health_messages = {}
  local old_health = vim.health
  local function record(kind)
    return function(msg)
      health_messages[#health_messages + 1] = { kind = kind, msg = tostring(msg) }
    end
  end
  vim.health = {
    start = record("start"),
    ok = record("ok"),
    warn = record("warn"),
    error = record("error"),
    info = record("info"),
  }
  local health_ok, health_err = pcall(require("picolsp.health").check)
  vim.health = old_health
  t.ok(health_ok, "health check: " .. tostring(health_err))
  local health_text = {}
  for _, message in ipairs(health_messages) do
    health_text[#health_text + 1] = message.msg
  end
  health_text = table.concat(health_text, "\n")
  t.contains(health_text, "filetype detection registered: .p8 -> pico8")
  t.contains(health_text, "Lua filetype detection: .lua in a .p8 workspace -> pico8-lua; otherwise lua")
  t.contains(health_text, "LSP config registered and enabled: picolsp")
  t.contains(health_text, "server binary resolved from cmd:")
  -- Included .lua is detected as pico8-lua inside a .p8 workspace; the server
  -- still analyzes included files in parent cart context.
  vim.cmd("edit " .. vim.fn.fnameescape(lib))
  t.eq(vim.bo.filetype, "pico8-lua")
  wait_for(10000, function()
    local s = pico.status(0)
    return s ~= nil and s.primary.unit.uri == game_uri
  end, "included lua parent snapshot")
  local lst = pico.status(0)
  t.eq(#lst.snapshots, 1)
  t.contains(lst.text, "PICO-8 ")
  local lib_md = statusline.breakdown_markdown(lst.snapshots, vim.uri_from_bufnr(0))
  t.contains(lib_md, "This file contributes:")
  t.contains(lib_md, "(occurrences: 1)")
  local inc_buf, inc_md = require("picolsp.commands").budget()
  t.contains(inc_md, "This file contributes:")
  pcall(vim.cmd, "close")
  pcall(vim.api.nvim_buf_delete, inc_buf, { force = true })
  -- Explicit pico8-lua opt-in works without workspace markers.
  local solo_dir = vim.fn.tempname()
  vim.fn.mkdir(solo_dir, "p")
  local solo = solo_dir .. "/solo.lua"
  write_file(solo, "q=2\n")
  clean_ui()
  vim.cmd("edit " .. vim.fn.fnameescape(solo))
  wait_for(500, function()
    return vim.bo.filetype == "lua"
  end, "plain lua filetype")
  t.eq(#vim.lsp.get_clients({ name = "picolsp", bufnr = vim.api.nvim_get_current_buf() }), 0, "no client on non-PICO-8 lua")
  vim.cmd("PicoLSPEnableLua")
  t.eq(vim.bo.filetype, "pico8-lua")
  wait_for(10000, function()
    return statusline.statusline(0) ~= ""
  end, "standalone pico8-lua statusline")
  local solo_status = pico.status(0)
  t.eq(solo_status.primary.unit.kind, "standalone")
  t.match(solo_status.text, "^PICO%-8 %(standalone%) ")
  -- Update command refuses when cmd override is set.
  local up_path, up_err = require("picolsp.commands").update()
  t.eq(up_path, nil)
  t.match(up_err, "cmd override", "update refusal with cmd override")
  -- Restart recreates the client and restores status.
  pico.restart()
  wait_for(10000, function()
    local c = current_client()
    return c ~= nil and statusline.statusline(0) ~= ""
  end, "restart reattach")
  stop_clients()
  clean_ui()
end)

t.test("real server integration: default empty settings are sent as an object", function()
  local bin = build_server("0.5.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local log_path = project .. "/picolsp.log"
  write_file(game, cart_text("a=1\n"))
  clean_ui()
  stop_clients()
  local statusline = require("picolsp.statusline")
  local pico = require("picolsp")
  pico.setup({ cmd = bin, log_file = log_path })
  vim.cmd("edit " .. vim.fn.fnameescape(game))
  wait_for(10000, function()
    return statusline.statusline(0) ~= ""
  end, "default-settings statusline snapshot")
  local client = current_client()
  t.ok(client ~= nil and client.settings.picolsp ~= nil, "client settings applied")
  local f = io.open(log_path, "r")
  t.ok(f ~= nil, "server log exists")
  local log = f and f:read("*a") or ""
  if f then
    f:close()
  end
  t.eq(log:find("invalid workspace/configuration settings", 1, true), nil, "no invalid settings warning")
  t.eq(log:find("configuration must be a JSON object", 1, true), nil, "empty settings are JSON object")
  stop_clients()
  clean_ui()
end)

t.test("real server integration: old server version disables custom features", function()
  local bin = build_server("0.4.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local log_path = project .. "/picolsp.log"
  write_file(game, cart_text("a=1\n"))
  clean_ui()
  stop_clients()
  local notifications = {}
  local old_notify = vim.notify
  vim.notify = function(msg, level, opts)
    notifications[#notifications + 1] = { msg = tostring(msg), level = level }
    return old_notify(msg, level, opts)
  end
  local statusline = require("picolsp.statusline")
  local pico = require("picolsp")
  pico.setup({ cmd = bin, log_file = log_path })
  vim.cmd("edit " .. vim.fn.fnameescape(game))
  wait_for(10000, function()
    local c = current_client()
    if not c or not c.initialized then
      return false
    end
    local compat = pico._state.compat[c.id]
    return compat ~= nil
  end, "old server compatibility evaluation")
  local client = current_client()
  local compat = pico._state.compat[client.id]
  t.eq(compat.custom_enabled, false)
  t.eq(compat.reason, "server-too-old")
  local found = false
  for _, n in ipairs(notifications) do
    if n.level == vim.log.levels.ERROR and n.msg:find("older than required minimum 0.5.0", 1, true) then
      t.contains(n.msg, "0.4.0")
      t.contains(n.msg, "Neovim plugin 0.5.0")
      t.contains(n.msg, "standard LSP features remain available")
      found = true
      break
    end
  end
  vim.notify = old_notify
  t.ok(found, "clear version mismatch error notification")
  t.ok(client.server_capabilities ~= nil and client.server_capabilities.hoverProvider ~= nil, "standard LSP stays enabled")
  t.eq(pico.pull_for_buffer(0), false, "pull disabled on incompatible server")
  vim.wait(300, function()
    return false
  end)
  t.eq(#vim.lsp.get_clients({ name = "picolsp" }), 1, "client still running")
  -- Custom notifications sent by the newer server are ignored by plugin compat.
  t.eq(statusline.statusline(0), "", "no custom statusline on incompatible server")
  stop_clients()
  clean_ui()
end)

t.test("real server integration: custom hook disabled keeps standard LSP", function()
  local bin = build_server("0.5.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local log_path = project .. "/picolsp.log"
  write_file(game, cart_text("a=1\n"))
  clean_ui()
  stop_clients()
  local statusline = require("picolsp.statusline")
  local pico = require("picolsp")
  pico.setup({
    cmd = bin,
    log_file = log_path,
    settings = { experimental = { budgetNotifications = false } },
  })
  vim.cmd("edit " .. vim.fn.fnameescape(game))
  t.eq(vim.bo.filetype, "pico8")
  wait_for(10000, function()
    local c = current_client()
    if not c or not c.initialized then
      return false
    end
    return pico._state.compat[c.id] ~= nil
  end, "disabled-custom client initialized")
  local client = current_client()
  local compat = pico._state.compat[client.id]
  t.eq(compat.custom_enabled, false)
  t.eq(compat.reason, "config-disabled")
  t.eq(client.server_capabilities ~= nil, true)
  t.eq(client.server_capabilities.hoverProvider ~= nil, true)
  vim.wait(250, function()
    return false
  end)
  t.eq(statusline.statusline(0), "", "no custom status when disabled")
  local req = client:request_sync("textDocument/codeLens", {
    textDocument = { uri = vim.uri_from_bufnr(0) },
  }, 5000)
  t.ok(req and req.err == nil, "standard code lens request error")
  t.ok(type(req.result) == "table" and #req.result > 0, "standard code lens budget fallback")
  t.eq(#vim.lsp.get_clients({ name = "picolsp" }), 1)
  stop_clients()
  clean_ui()
end)

t.test("real server integration: lua_attachment overrides pre-setup workspace lua detection", function()
  local bin = build_server("0.5.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local lib = project .. "/lib.lua"
  write_file(game, cart_text("x=1\n#include lib.lua\n"))
  write_file(lib, "x=1\n")
  clean_ui()
  stop_clients()
  vim.lsp.enable("picolsp", false)
  vim.cmd("edit " .. vim.fn.fnameescape(lib))
  t.eq(vim.bo.filetype, "pico8-lua", "pre-setup workspace detection")
  local pico = require("picolsp")
  pico.setup({ cmd = bin, log_file = project .. "/picolsp.log", lua_attachment = "never" })
  t.eq(vim.bo.filetype, "lua", "never resets automatic pico8-lua detection")
  vim.wait(300, function()
    return false
  end)
  t.eq(#vim.lsp.get_clients({ name = "picolsp" }), 0, "never avoids attaching workspace lua")
  stop_clients()
  clean_ui()
end)

t.test("real server integration: fix and format on save default, disable, and error abort", function()
  local bin = build_server("0.5.0")
  local project = vim.fn.tempname()
  vim.fn.mkdir(project, "p")
  local game = project .. "/game.p8"
  local log_path = project .. "/picolsp.log"
  write_file(game, cart_text("x=1\nprint(x)\n"))
  clean_ui()
  stop_clients()
  local pico = require("picolsp")
  pico.setup({ cmd = bin, log_file = log_path })
  vim.cmd("edit " .. vim.fn.fnameescape(game))
  wait_for(10000, function()
    local c = current_client()
    return c ~= nil and c.initialized and c.server_capabilities ~= nil and
      c.server_capabilities.documentFormattingProvider ~= nil
  end, "format on save client ready")
  local write_events = { BufWritePre = 0, BufWritePost = 0 }
  local write_aug = vim.api.nvim_create_augroup("PicoLSPTestWriteEvents", { clear = true })
  for event_name in pairs(write_events) do
    vim.api.nvim_create_autocmd(event_name, {
      group = write_aug,
      buffer = 0,
      callback = function()
        write_events[event_name] = write_events[event_name] + 1
      end,
    })
  end
  vim.cmd("write")
  vim.api.nvim_del_augroup_by_id(write_aug)
  for event_name, count in pairs(write_events) do
    t.ok(count > 0, "save hook must fire user " .. event_name .. " autocmds")
  end
  local f = assert(io.open(game, "r"))
  local data = f:read("*a")
  f:close()
  t.contains(data, "x = 1", "format on save formatted cart")
  t.contains(data, "?x\n", "fix on save applied token-saving shorthand")
  t.eq(vim.bo.modified, false, "buffer clean after formatted write")

  -- Disabled options write without fixing or formatting.
  local unformatted = project .. "/plain.lua"
  write_file(unformatted, "y=2\n")
  stop_clients()
  clean_ui()
  pico.setup({ cmd = bin, log_file = log_path, format_on_save = false, fix_on_save = false })
  vim.cmd("edit " .. vim.fn.fnameescape(unformatted))
  wait_for(10000, function()
    local c = current_client()
    return c ~= nil and c.initialized
  end, "format-disabled client ready")
  vim.cmd("write")
  f = assert(io.open(unformatted, "r"))
  data = f:read("*a")
  f:close()
  t.eq(data, "y=2\n", "format_on_save=false and fix_on_save=false leaves content unchanged")

  -- Formatting failure aborts the write and notifies.
  local near = project .. "/near.lua"
  local prefix = "local x=1\n--"
  local original = prefix .. string.rep("a", 65534 - #prefix)
  write_file(near, original)
  stop_clients()
  clean_ui()
  local notifications = {}
  local old_notify = vim.notify
  vim.notify = function(msg, level, opts)
    notifications[#notifications + 1] = { msg = tostring(msg), level = level }
    return old_notify(msg, level, opts)
  end
  pico.setup({ cmd = bin, log_file = log_path })
  vim.cmd("edit " .. vim.fn.fnameescape(near))
  wait_for(10000, function()
    local c = current_client()
    return c ~= nil and c.initialized and c.server_capabilities ~= nil and
      c.server_capabilities.documentFormattingProvider ~= nil
  end, "near-limit client ready")
  vim.api.nvim_buf_set_lines(0, 0, 1, false, { "local  x=1" })
  vim.cmd("write")
  vim.wait(200, function()
    return #notifications > 0
  end)
  vim.notify = old_notify
  f = assert(io.open(near, "r"))
  data = f:read("*a")
  f:close()
  t.eq(data, original, "failed format on save must not write the buffer")
  t.eq(vim.bo.modified, true, "buffer remains modified after aborted save")
  local found = false
  for _, n in ipairs(notifications) do
    if n.level == vim.log.levels.ERROR and n.msg:find("format on save failed", 1, true) then
      t.contains(n.msg, "character limit")
      found = true
      break
    end
  end
  t.ok(found, "format failure notification")
  stop_clients()
  clean_ui()
end)
