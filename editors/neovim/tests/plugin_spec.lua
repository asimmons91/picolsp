local t = require("tests.harness")
local statusline = require("picolsp.statusline")
local uri_util = require("picolsp.uri")

local function write_file(path, data)
  local f = assert(io.open(path, "w"))
  f:write(data)
  f:close()
end

local function valid_edit(text)
  return {
    range = { start = { line = 0, character = 0 }, ["end"] = { line = 0, character = 0 } },
    newText = text,
  }
end

local function make_buffer(name, lines)
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_buf_set_name(buf, name)
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines or { "x=1" })
  return buf
end

t.test("repeated setup replaces stale settings and capabilities", function()
  local pico = require("picolsp")
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local exe = dir .. "/picolsp"
  write_file(exe, "#!/bin/sh\nexit 0\n")
  vim.uv.fs_chmod(exe, 493)
  pico.setup({
    cmd = exe,
    log_file = dir .. "/log/picolsp.log",
    settings = { budget = { warningThreshold = 95 } },
  })
  local first = vim.lsp.config["picolsp"]
  t.eq(first.settings.picolsp.budget.warningThreshold, 95)
  t.ok(first.capabilities.experimental.picolsp ~= nil, "budget capability advertised")
  pico.setup({
    cmd = exe,
    log_file = dir .. "/log/picolsp.log",
    settings = { experimental = { budgetNotifications = false }, budget = {} },
  })
  local second = vim.lsp.config["picolsp"]
  t.eq(second.settings.picolsp.budget.warningThreshold, nil, "old setting removed on setup")
  t.eq(second.settings.picolsp.experimental.budgetNotifications, false)
  t.eq(second.capabilities.experimental.picolsp, nil, "old capability removed on setup")
  -- Restore defaults for following tests.
  pico.setup({ cmd = exe, log_file = dir .. "/log/picolsp.log" })
end)

t.test("root_dir_for falls back to buffer directory for new pico8 buffers", function()
  local pico = require("picolsp")
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local buf = make_buffer(dir .. "/new.p8", { "" })
  vim.bo[buf].filetype = "pico8"
  local root_dir = vim.lsp.config["picolsp"].root_dir
  local captured = nil
  root_dir(buf, function(root)
    captured = root
  end)
  t.eq(vim.fs.normalize(captured or ""), vim.fs.normalize(dir))
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
end)

t.test("save hook preserves user BufWrite and FileWrite autocmds", function()
  local pico = require("picolsp")
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local exe = dir .. "/picolsp"
  write_file(exe, "#!/bin/sh\nexit 0\n")
  vim.uv.fs_chmod(exe, 493)
  pico.setup({ cmd = exe, log_file = dir .. "/picolsp.log" })
  local path = dir .. "/game.p8"
  local buf = make_buffer(path, { "x=1", "y=2" })
  vim.bo[buf].filetype = "pico8"
  vim.bo[buf].modified = true
  vim.lsp.config["picolsp"].on_attach({}, buf)
  local counts = { BufWritePre = 0, BufWritePost = 0 }
  local group = vim.api.nvim_create_augroup("PicoLSPTestWriteAutocmds", { clear = true })
  for event in pairs(counts) do
    vim.api.nvim_create_autocmd(event, {
      group = group,
      buffer = buf,
      callback = function()
        counts[event] = counts[event] + 1
      end,
    })
  end
  vim.api.nvim_buf_call(buf, function()
    vim.cmd("write")
  end)
  for event, count in pairs(counts) do
    t.ok(count > 0, "expected user " .. event .. " autocmd to fire")
  end
  local file_events = { FileWritePre = 0, FileWritePost = 0 }
  for event in pairs(file_events) do
    vim.api.nvim_create_autocmd(event, {
      group = group,
      callback = function()
        file_events[event] = file_events[event] + 1
      end,
    })
  end
  local partial = dir .. "/partial.txt"
  vim.api.nvim_buf_call(buf, function()
    vim.cmd("1write! " .. vim.fn.fnameescape(partial))
  end)
  vim.api.nvim_del_augroup_by_id(group)
  for event, count in pairs(file_events) do
    t.ok(count > 0, "expected user " .. event .. " autocmd to fire")
  end
  local f = assert(io.open(path, "r"))
  local data = f:read("*a")
  f:close()
  t.contains(data, "x=1")
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
end)

t.test("save hook does not re-enter another BufWriteCmd handler", function()
  local pico = require("picolsp")
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local exe = dir .. "/picolsp"
  write_file(exe, "#!/bin/sh\nexit 0\n")
  vim.uv.fs_chmod(exe, 493)
  pico.setup({ cmd = exe, log_file = dir .. "/picolsp.log" })
  local path = dir .. "/game.p8"
  local buf = make_buffer(path, { "x=1" })
  vim.bo[buf].filetype = "pico8"
  vim.bo[buf].modified = true
  vim.lsp.config["picolsp"].on_attach({}, buf)
  local calls = { other = 0, pre = 0, post = 0 }
  local group = vim.api.nvim_create_augroup("PicoLSPTestOtherWriteCmd", { clear = true })
  vim.api.nvim_create_autocmd("BufWriteCmd", {
    group = group,
    buffer = buf,
    callback = function()
      calls.other = calls.other + 1
    end,
  })
  for _, event in ipairs({ "BufWritePre", "BufWritePost" }) do
    vim.api.nvim_create_autocmd(event, {
      group = group,
      buffer = buf,
      callback = function()
        calls[event == "BufWritePre" and "pre" or "post"] = calls[event == "BufWritePre" and "pre" or "post"] + 1
      end,
    })
  end
  vim.api.nvim_buf_call(buf, function()
    vim.cmd("write")
  end)
  vim.api.nvim_del_augroup_by_id(group)
  t.eq(calls.other, 1, "other BufWriteCmd handler runs once for the outer write")
  t.ok(calls.pre > 0 and calls.post > 0, "user write events still fire")
  t.eq(vim.bo[buf].modified, false, "buffer clean after save")
  local f = assert(io.open(path, "r"))
  local data = f:read("*a")
  f:close()
  t.contains(data, "x=1", "save hook wrote the buffer")
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
end)

t.test("format and code action save hooks validate results and apply edits once", function()
  local pico = require("picolsp")
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  local buf = make_buffer(dir .. "/a@b,c'dé.p8", { "x=1" })
  local nvim_uri = vim.uri_from_bufnr(buf)
  local server_uri = uri_util.canonical(nvim_uri)
  local calls = { text = 0, workspace = 0 }
  local response = { result = vim.NIL }
  local client = {
    offset_encoding = "utf-8",
    request_sync = function()
      return response
    end,
  }
  local old_get_clients = vim.lsp.get_clients
  vim.lsp.get_clients = function()
    return { client }
  end
  local old_text = vim.lsp.util.apply_text_edits
  local old_workspace = vim.lsp.util.apply_workspace_edit
  local function reset_error()
    vim.lsp.util.apply_text_edits = function()
      calls.text = calls.text + 1
    end
    vim.lsp.util.apply_workspace_edit = function()
      calls.workspace = calls.workspace + 1
    end
  end
  local ok, err = pcall(function()
    -- Formatting: malformed result, nil/NIL/empty no-op, and apply errors.
    reset_error()
    response = { result = "not-an-array" }
    local formatted, ferr = pico._format_for_save(buf)
    t.eq(formatted, false)
    t.match(ferr, "malformed formatting result")
    response = { result = vim.NIL }
    formatted = pico._format_for_save(buf)
    t.eq(formatted, true)
    response = { result = {} }
    formatted = pico._format_for_save(buf)
    t.eq(formatted, true)
    response = { result = { valid_edit("y") } }
    formatted = pico._format_for_save(buf)
    t.eq(formatted, true)
    t.eq(calls.text, 1)
    reset_error()
    vim.lsp.util.apply_text_edits = function()
      error("apply boom")
    end
    formatted, ferr = pico._format_for_save(buf)
    t.eq(formatted, false)
    t.match(ferr, "apply failed")
    t.contains(ferr, "apply boom")

    -- Code actions: malformed result, no-op, current-only, and multi-URI once.
    reset_error()
    response = { result = "bad" }
    local fixed, caerr = pico._fix_for_save(buf)
    t.eq(fixed, false)
    t.match(caerr, "malformed code action result")
    response = { result = vim.NIL }
    fixed = pico._fix_for_save(buf)
    t.eq(fixed, true)
    response = { result = {} }
    fixed = pico._fix_for_save(buf)
    t.eq(fixed, true)

    reset_error()
    calls.text, calls.workspace = 0, 0
    response = {
      result = {
        {
          edit = {
            changes = {
              [server_uri] = { valid_edit("?x\n") },
            },
          },
        },
      },
    }
    fixed, caerr = pico._fix_for_save(buf)
    t.eq(fixed, true, tostring(caerr))
    t.eq(calls.text, 1, "canonical current URI applies text edits once")
    t.eq(calls.workspace, 0)

    reset_error()
    calls.text, calls.workspace = 0, 0
    response = {
      result = {
        {
          edit = {
            changes = {
              [server_uri] = { valid_edit("?x\n") },
              ["file:///tmp/other.lua"] = { valid_edit("y=2\n") },
            },
          },
        },
      },
    }
    fixed, caerr = pico._fix_for_save(buf)
    t.eq(fixed, true, tostring(caerr))
    t.eq(calls.workspace, 1, "multi-URI workspace edit applied once")
    t.eq(calls.text, 0, "current buffer not double-applied")

    reset_error()
    vim.lsp.util.apply_workspace_edit = function()
      error("workspace boom")
    end
    fixed, caerr = pico._fix_for_save(buf)
    t.eq(fixed, false)
    t.match(caerr, "apply failed")
    t.contains(caerr, "workspace boom")

    reset_error()
    response = {
      result = {
        {
          edit = {
            changes = {
              [server_uri] = { "malformed-edit" },
            },
          },
        },
      },
    }
    fixed, caerr = pico._fix_for_save(buf)
    t.eq(fixed, false)
    t.match(caerr, "malformed")
  end)
  vim.lsp.get_clients = old_get_clients
  vim.lsp.util.apply_text_edits = old_text
  vim.lsp.util.apply_workspace_edit = old_workspace
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
  if not ok then
    error(err)
  end
end)

t.test("budget notifications require negotiated compatibility", function()
  local pico = require("picolsp")
  statusline.reset()
  pico._state.compat = {}
  local snapshot = {
    protocolVersion = 1,
    state = "updated",
    unit = { uri = "file:///tmp/game.p8", name = "game.p8", kind = "cart" },
    tokens = { used = 1, limit = 8192, remaining = 8191, over = 0, level = "ok" },
    characters = { used = 2, limit = 65535, remaining = 65533, over = 0, level = "ok" },
  }
  pico.on_budget_notification("picolsp/budget", snapshot, { client_id = 99 })
  t.eq(next(statusline.snapshots), nil, "unknown client notification ignored")
  pico.on_budget_notification("picolsp/budget", snapshot, nil)
  t.eq(next(statusline.snapshots), nil, "missing ctx notification ignored")
  pico._state.compat[99] = { custom_enabled = false }
  pico.on_budget_notification("picolsp/budget", snapshot, { client_id = 99 })
  t.eq(next(statusline.snapshots), nil, "disabled compat notification ignored")
  pico._state.compat[99] = { custom_enabled = true }
  pico.on_budget_notification("picolsp/budget", snapshot, { client_id = 99 })
  t.ok(statusline.snapshots["file:///tmp/game.p8"] ~= nil, "enabled compat notification stored")
  pico._state.compat = {}
  statusline.reset()
end)
