-- PicoLSP Neovim plugin entry point (Neovim 0.11+ built-in LSP).
local config = require("picolsp.config")
local binary = require("picolsp.binary")
local download = require("picolsp.download")
local filetype = require("picolsp.filetype")
local statusline = require("picolsp.statusline")
local uri_util = require("picolsp.uri")

local existing = package.loaded["picolsp"] or package.loaded["picolsp.init"]
if type(existing) == "table" and existing._state then
  return existing
end

local M = {}

local state = {
  opts = config.resolve({}),
  setup_done = false,
  deps = nil, -- injectable in tests
  compat = {}, -- client_id -> { custom_enabled, protocol_version, server_version, reason }
  client_info = {}, -- client_id -> { server_version, server_info, budget_versions }
  version_warned = false,
  binary_error_notified = false,
  binary = nil,
  binary_override = nil,
  format_group = nil,
}

M._state = state
M.PLUGIN_VERSION = config.PLUGIN_VERSION
M.MIN_SERVER_VERSION = config.MIN_SERVER_VERSION
M.PINNED_SERVER_VERSION = config.PINNED_SERVER_VERSION
M.SUPPORTED_BUDGET_PROTOCOL_VERSIONS = config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS

function M.get_options()
  return state.opts
end

function M._set_deps_for_tests(deps)
  state.deps = deps
end

local function notify(level, message)
  vim.notify(message, level)
end

local function notify_error(message)
  notify(vim.log.levels.ERROR, "PicoLSP: " .. message)
end

local function notify_warn(message)
  notify(vim.log.levels.WARN, "PicoLSP: " .. message)
end

local function filetypes_for(opts)
  local fts = { "pico8", "pico8-lua" }
  if opts.lua_attachment ~= "never" then
    fts[#fts + 1] = "lua"
  end
  return fts
end

local function root_dir_for(bufnr, on_dir)
  local bufname = vim.api.nvim_buf_get_name(bufnr)
  if not bufname or bufname == "" then
    return
  end
  local dir = vim.fs.dirname(bufname)
  if not dir or dir == "" or dir == "." then
    dir = vim.fn.getcwd()
  end
  local found = vim.fs.find(function(name)
    return name == ".picolsp.json" or name:lower():match("%.p8$") ~= nil
  end, { upward = true, path = dir, type = "file", limit = 1 })
  local root = nil
  if found and found[1] then
    root = vim.fs.dirname(found[1])
  end
  if not root then
    local ft = vim.bo[bufnr].filetype
    if ft == "pico8" or ft == "pico8-lua" or (ft == "lua" and state.opts.lua_attachment == "always") then
      root = dir
    end
  end
  if root then
    on_dir(root)
  end
end

local function client_capabilities(opts)
  local caps = { experimental = {} }
  if config.budget_protocol_enabled(opts) then
    caps.experimental.picolsp = {
      budget = {
        versions = vim.deepcopy(config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS),
        notifications = true,
      },
    }
  end
  return caps
end

local function usable_binary_override()
  if not state.binary_override then
    return nil
  end
  local usable = true
  if state.deps and state.deps.executable then
    usable = state.deps.executable(state.binary_override) and true or false
  else
    usable = vim.fn.executable(state.binary_override) == 1
  end
  if usable then
    return state.binary_override
  end
  state.binary_override = nil
  return nil
end

local function cmd_builder(dispatchers, lsp_config)
  local path, err = usable_binary_override(), nil
  if not path then
    path, err = binary.resolve(state.opts, state.deps)
  end
  if not path then
    if not state.binary_error_notified then
      state.binary_error_notified = true
      notify_error(err or "could not resolve PicoLSP server binary")
    end
    return nil
  end
  state.binary = path
  local log = binary.log_path(state.opts, state.deps)
  local hok, herr = binary.append_log_header(log, state.opts, state.deps)
  if not hok then
    notify_warn("could not write log file " .. tostring(log) .. ": " .. tostring(herr))
    log = nil
  end
  local cmd = binary.server_command(path, state.opts, log, state.deps)
  local rpc_ok, rpc_or_err = pcall(vim.lsp.rpc.start, cmd, dispatchers, { cwd = lsp_config and lsp_config.root_dir or nil })
  if not rpc_ok then
    notify_error("failed to start server: " .. tostring(rpc_or_err))
    return nil
  end
  return rpc_or_err
end

local function server_budget_versions(init_result)
  local exp = init_result and init_result.capabilities and init_result.capabilities.experimental
  if type(exp) ~= "table" then
    return nil
  end
  local p = exp.picolsp
  if type(p) ~= "table" or type(p.budget) ~= "table" or type(p.budget.versions) ~= "table" then
    return nil
  end
  local out = {}
  for _, v in ipairs(p.budget.versions) do
    if type(v) == "number" then
      out[#out + 1] = v
    end
  end
  return out
end

--- Evaluate server compatibility from initialize result; exported for tests.
function M.evaluate_compatibility(init_result, opts, notify_fn)
  opts = opts or state.opts
  notify_fn = notify_fn or notify
  local raw_version = nil
  if type(init_result) == "table" and type(init_result.serverInfo) == "table" then
    raw_version = init_result.serverInfo.version
  end
  local parsed = config.parse_semver(raw_version)
  local advertised = server_budget_versions(init_result)
  local result = {
    server_version = raw_version,
    budget_versions = advertised or {},
    custom_enabled = false,
    protocol_version = nil,
    reason = nil,
  }
  if not config.budget_protocol_enabled(opts) then
    result.reason = "config-disabled"
    return result
  end
  if raw_version == nil or parsed == nil then
    notify_fn(
      vim.log.levels.WARN,
      string.format(
        "PicoLSP: could not determine server version (%s); proceeding cautiously. Plugin %s requires server >= %s.",
        tostring(raw_version),
        config.PLUGIN_VERSION,
        config.MIN_SERVER_VERSION
      )
    )
    -- Proceed cautiously: only enable custom features if capabilities negotiate.
    local common = config.highest_common_version(config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS, advertised or {})
    if common then
      result.custom_enabled = true
      result.protocol_version = common
      result.reason = "unparseable-version-negotiated"
    else
      result.reason = "unparseable-version-no-protocol"
    end
    return result
  end
  if not config.version_at_least(parsed, config.MIN_SERVER_VERSION) then
    result.reason = "server-too-old"
    notify_fn(
      vim.log.levels.ERROR,
      string.format(
        "PicoLSP: server version %s is older than required minimum %s (Neovim plugin %s). Upgrade the PicoLSP server (for example :PicoLSPUpdate or install a newer release). Custom budget features are disabled; standard LSP features remain available.",
        tostring(raw_version),
        config.MIN_SERVER_VERSION,
        config.PLUGIN_VERSION
      )
    )
    return result
  end
  if advertised == nil then
    -- Server did not advertise the custom protocol (for example project
    -- config experimental.budgetNotifications=false). Standard LSP only.
    result.reason = "not-advertised"
    return result
  end
  local common = config.highest_common_version(config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS, advertised)
  if not common then
    result.reason = "no-common-protocol"
    notify_fn(
      vim.log.levels.ERROR,
      string.format(
        "PicoLSP: no common budget protocol version (plugin %s supports [%s]; server %s advertises [%s]; required server >= %s). Upgrade PicoLSP so plugin and server versions match. Custom budget features are disabled; standard LSP features remain available.",
        config.PLUGIN_VERSION,
        table.concat(config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS, ","),
        tostring(raw_version),
        table.concat(advertised, ","),
        config.MIN_SERVER_VERSION
      )
    )
    return result
  end
  result.custom_enabled = true
  result.protocol_version = common
  result.reason = "negotiated"
  return result
end

local function on_init(client, init_result)
  local raw_version = init_result and init_result.serverInfo and init_result.serverInfo.version or nil
  state.client_info[client.id] = {
    server_version = raw_version,
    budget_versions = server_budget_versions(init_result) or {},
  }
  local compat
  if not config.budget_protocol_enabled(state.opts) then
    compat = M.evaluate_compatibility(init_result, state.opts, function() end)
  elseif raw_version == nil or config.parse_semver(raw_version) == nil then
    if not state.version_warned then
      state.version_warned = true
      compat = M.evaluate_compatibility(init_result, state.opts, notify)
    else
      compat = M.evaluate_compatibility(init_result, state.opts, function() end)
    end
  else
    compat = M.evaluate_compatibility(init_result, state.opts, notify)
  end
  state.compat[client.id] = compat
end

local function on_budget_notification(_, params, ctx)
  local client_id = ctx and ctx.client_id
  if not client_id then
    return
  end
  local compat = state.compat[client_id]
  if not compat or compat.custom_enabled ~= true then
    return
  end
  statusline.store_snapshot(params, client_id)
  statusline.on_active_change(0, state.opts)
end

local function find_client_for_buffer(bufnr)
  local ok, clients = pcall(vim.lsp.get_clients, { name = "picolsp", bufnr = bufnr })
  if not ok or type(clients) ~= "table" then
    return nil
  end
  return clients[1]
end

local function client_custom_enabled(client)
  if not client then
    return false
  end
  local compat = state.compat[client.id]
  if compat then
    return compat.custom_enabled == true
  end
  return config.budget_protocol_enabled(state.opts)
end

--- Request the current budget snapshots for a buffer (pull model seed).
function M.pull_for_buffer(bufnr)
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  local uri = statusline.buffer_uri(bufnr)
  if not uri then
    return false
  end
  local client = find_client_for_buffer(bufnr)
  if not client or not client_custom_enabled(client) then
    return false
  end
  local owner = client.id
  local ok, sent = pcall(function()
    return client:request("workspace/executeCommand", {
      command = "picolsp.getBudget",
      arguments = { { uri = uri } },
    }, function(err, result)
      if err then
        local message = type(err) == "table" and tostring(err.message or "") or tostring(err)
        if message:find("disabled by configuration", 1, true) then
          statusline.reset()
          statusline.on_active_change(bufnr, state.opts)
        end
        return
      end
      if type(result) ~= "table" or type(result.snapshots) ~= "table" then
        return
      end
      statusline.store_snapshots(result.snapshots, owner)
      statusline.on_active_change(bufnr, state.opts)
    end, bufnr)
  end)
  return ok and sent == true
end

local FORMAT_TIMEOUT_MS = 1000
local install_format_autocmd

local function is_nil_result(value)
  return value == nil or value == vim.NIL
end

local function is_array_table(value)
  if type(value) ~= "table" then
    return false
  end
  local max_index = 0
  for key in pairs(value) do
    if type(key) ~= "number" or key < 1 or key % 1 ~= 0 then
      return false
    end
    if key > max_index then
      max_index = key
    end
  end
  for index = 1, max_index do
    if value[index] == nil then
      return false
    end
  end
  return true
end

local function valid_position(position)
  return type(position) == "table"
    and type(position.line) == "number"
    and type(position.character) == "number"
end

local function valid_range(range)
  return type(range) == "table"
    and valid_position(range.start)
    and valid_position(range["end"])
end

local function validate_text_edits(edits, label)
  if type(edits) ~= "table" or not is_array_table(edits) then
    return false, label .. " must be an edit array"
  end
  for index, edit in ipairs(edits) do
    if type(edit) ~= "table" or type(edit.newText) ~= "string" or not valid_range(edit.range) then
      return false, string.format("%s[%d] is malformed", label, index)
    end
  end
  return true, nil
end

local function apply_text_edits_checked(edits, bufnr, encoding, label)
  local ok, err = pcall(vim.lsp.util.apply_text_edits, edits, bufnr, encoding)
  if not ok then
    return false, string.format("%s apply failed: %s", label, tostring(err))
  end
  return true, nil
end

local function apply_workspace_edit_checked(edit, encoding, label)
  if type(vim.lsp.util.apply_workspace_edit) ~= "function" then
    return false, label .. " requires vim.lsp.util.apply_workspace_edit"
  end
  local ok, err = pcall(vim.lsp.util.apply_workspace_edit, edit, encoding)
  if not ok then
    return false, string.format("%s apply failed: %s", label, tostring(err))
  end
  return true, nil
end

local function canonical_uri(raw)
  return uri_util.canonical(raw or "")
end

local function apply_action_edit(edit, bufnr, client, current_uri)
  local has_document_changes = not is_nil_result(edit.documentChanges)
  local changes = edit.changes
  if not is_nil_result(changes) and type(changes) ~= "table" then
    return false, "code action edit.changes is malformed"
  end
  if has_document_changes then
    if type(edit.documentChanges) ~= "table" or not is_array_table(edit.documentChanges) then
      return false, "code action edit.documentChanges is malformed"
    end
  elseif is_nil_result(changes) then
    return true, nil
  end

  local function collect_changes(ch)
    local current = {}
    local has_other = false
    for edit_uri, edits in pairs(ch) do
      if type(edit_uri) ~= "string" then
        return nil, "code action change URI is malformed"
      end
      local valid, err = validate_text_edits(edits, "code action edits")
      if not valid then
        return nil, err
      end
      if canonical_uri(edit_uri) == current_uri then
        for _, text_edit in ipairs(edits) do
          current[#current + 1] = text_edit
        end
      else
        has_other = true
      end
    end
    return { current = current, has_other = has_other }, nil
  end

  if not has_document_changes then
    local info, err = collect_changes(changes)
    if not info then
      return false, err
    end
    if info.has_other then
      return apply_workspace_edit_checked(edit, client.offset_encoding, "code action edit")
    end
    if #info.current == 0 then
      return true, nil
    end
    return apply_text_edits_checked(info.current, bufnr, client.offset_encoding, "code action edit")
  end

  local current = {}
  local has_other = false
  local has_resource_op = false
  for index, change in ipairs(edit.documentChanges) do
    if type(change) ~= "table" then
      return false, string.format("code action documentChanges[%d] is malformed", index)
    end
    if not is_nil_result(change.kind) then
      has_resource_op = true
    elseif
      type(change.textDocument) ~= "table"
      or type(change.textDocument.uri) ~= "string"
    then
      return false, string.format("code action documentChanges[%d] is missing textDocument.uri", index)
    else
      local valid, err = validate_text_edits(change.edits, "code action edit")
      if not valid then
        return false, err
      end
      if canonical_uri(change.textDocument.uri) == current_uri then
        for _, text_edit in ipairs(change.edits) do
          current[#current + 1] = text_edit
        end
      else
        has_other = true
      end
    end
  end
  if has_resource_op or has_other then
    return apply_workspace_edit_checked(edit, client.offset_encoding, "code action edit")
  end
  if #current == 0 then
    return true, nil
  end
  return apply_text_edits_checked(current, bufnr, client.offset_encoding, "code action edit")
end

local function add_eventignore(current, event)
  if current == "all" then
    return current
  end
  local entries = {}
  for item in current:gmatch("[^,]+") do
    local trimmed = vim.trim(item)
    if trimmed ~= "" then
      if trimmed:lower() == event:lower() then
        return current
      end
      entries[#entries + 1] = trimmed
    end
  end
  entries[#entries + 1] = event
  return table.concat(entries, ",")
end

local function write_buffer(bufnr, file)
  local bang = vim.v.cmdbang == 1 and "!" or ""
  local cmd = "silent write" .. bang
  local target = file or ""
  local current = vim.api.nvim_buf_get_name(bufnr)
  local same = target ~= "" and current ~= "" and
    vim.fn.fnamemodify(target, ":p") == vim.fn.fnamemodify(current, ":p")
  if target ~= "" and not same then
    cmd = cmd .. " " .. vim.fn.fnameescape(target)
  end
  -- Suppress all BufWriteCmd handlers for the internal write only, then use
  -- the normal write path so user BufWritePre/Post/FileWrite autocmds still
  -- fire and other BufWriteCmd handlers are not re-entered.
  local ok, err = pcall(vim.api.nvim_buf_call, bufnr, function()
    local previous = vim.o.eventignore
    vim.o.eventignore = add_eventignore(previous, "BufWriteCmd")
    local write_ok, write_err = pcall(vim.cmd, cmd)
    vim.o.eventignore = previous
    if not write_ok then
      error(write_err)
    end
  end)
  if not ok then
    error(err)
  end
end

--- Request document formatting for a buffer; returns ok, err.
-- Exported for tests. Does not write the buffer.
function M._format_for_save(bufnr)
  local client = find_client_for_buffer(bufnr)
  if not client then
    return true, nil
  end
  local params
  vim.api.nvim_buf_call(bufnr, function()
    params = vim.lsp.util.make_formatting_params()
  end)
  local res, req_err = client:request_sync("textDocument/formatting", params, FORMAT_TIMEOUT_MS, bufnr)
  if not res then
    return false, tostring(req_err or "format request failed")
  end
  if type(res) ~= "table" then
    return false, "malformed formatting response"
  end
  if res.err then
    local msg = type(res.err) == "table" and (res.err.message or vim.inspect(res.err)) or tostring(res.err)
    return false, tostring(msg)
  end
  if is_nil_result(res.result) then
    return true, nil
  end
  if type(res.result) ~= "table" or not is_array_table(res.result) then
    return false, "malformed formatting result"
  end
  local valid, err = validate_text_edits(res.result, "formatting result")
  if not valid then
    return false, err
  end
  if #res.result == 0 then
    return true, nil
  end
  return apply_text_edits_checked(res.result, bufnr, client.offset_encoding, "format result")
end

--- Request document auto-fixes (source.fixAll.picolsp) for a buffer.
-- Exported for tests. Does not write the buffer.
function M._fix_for_save(bufnr)
  local client = find_client_for_buffer(bufnr)
  if not client then
    return true, nil
  end
  local line_count = vim.api.nvim_buf_line_count(bufnr)
  local last_line = line_count > 0 and vim.api.nvim_buf_get_lines(bufnr, line_count - 1, line_count, false)[1] or ""
  local current_uri = canonical_uri(vim.uri_from_bufnr(bufnr))
  local params = {
    textDocument = { uri = current_uri },
    range = {
      start = { line = 0, character = 0 },
      ["end"] = { line = math.max(line_count - 1, 0), character = #last_line },
    },
    context = {
      diagnostics = {},
      only = { "source.fixAll.picolsp" },
    },
  }
  local res, req_err = client:request_sync("textDocument/codeAction", params, FORMAT_TIMEOUT_MS, bufnr)
  if not res then
    return false, tostring(req_err or "code action request failed")
  end
  if type(res) ~= "table" then
    return false, "malformed code action response"
  end
  if res.err then
    local msg = type(res.err) == "table" and (res.err.message or vim.inspect(res.err)) or tostring(res.err)
    return false, tostring(msg)
  end
  if is_nil_result(res.result) then
    return true, nil
  end
  if type(res.result) ~= "table" or not is_array_table(res.result) then
    return false, "malformed code action result"
  end
  for index, action in ipairs(res.result) do
    if type(action) ~= "table" then
      return false, string.format("malformed code action[%d]", index)
    end
    local edit = action.edit
    if not is_nil_result(edit) then
      if type(edit) ~= "table" then
        return false, string.format("malformed code action[%d].edit", index)
      end
      local ok, err = apply_action_edit(edit, bufnr, client, current_uri)
      if not ok then
        return false, err
      end
    end
  end
  return true, nil
end

local function on_format_on_save(args)
  local bufnr = args.buf
  if not state.opts.format_on_save and not state.opts.fix_on_save then
    write_buffer(bufnr, args.file)
    return
  end
  local client = find_client_for_buffer(bufnr)
  if not client then
    write_buffer(bufnr, args.file)
    return
  end
  if state.opts.fix_on_save then
    local fixed, fix_err = M._fix_for_save(bufnr)
    if not fixed then
      local message = "fix on save failed: " .. tostring(fix_err or "unknown error")
      vim.schedule(function()
        notify_error(message)
      end)
      return
    end
  end
  if state.opts.format_on_save then
    local ok, err = M._format_for_save(bufnr)
    if not ok then
      local message = "format on save failed: " .. tostring(err or "unknown error")
      -- Notify outside the BufWriteCmd callback so Neovim does not turn the
      -- error notification into an autocmd exception/stack trace.
      vim.schedule(function()
        notify_error(message)
      end)
      return
    end
  end
  write_buffer(bufnr, args.file)
end

install_format_autocmd = function(bufnr)
  if not state.opts.format_on_save and not state.opts.fix_on_save then
    return
  end
  if not state.format_group then
    return
  end
  vim.api.nvim_clear_autocmds({ group = state.format_group, buffer = bufnr })
  vim.api.nvim_create_autocmd("BufWriteCmd", {
    group = state.format_group,
    buffer = bufnr,
    desc = "PicoLSP fix/format on save",
    nested = true,
    callback = on_format_on_save,
  })
end

local function on_attach(client, bufnr)
  install_format_autocmd(bufnr)
  vim.schedule(function()
    M.pull_for_buffer(bufnr)
    statusline.on_active_change(bufnr, state.opts)
  end)
end

local function on_exit(_code, _signal, client_id)
  state.compat[client_id] = nil
  state.client_info[client_id] = nil
  vim.schedule(function()
    statusline.remove_owner(client_id)
    local remaining = vim.lsp.get_clients({ name = "picolsp" })
    local bufnr = vim.api.nvim_get_current_buf()
    if #remaining == 0 then
      statusline.reset()
    else
      M.pull_for_buffer(bufnr)
    end
    statusline.on_active_change(bufnr, state.opts)
    pcall(vim.cmd, "redrawstatus")
  end)
end

local function register_autocmds()
  local group = vim.api.nvim_create_augroup("PicoLSP", { clear = true })
  vim.api.nvim_create_autocmd("FileType", {
    group = group,
    pattern = { "pico8", "pico8-lua" },
    callback = function(args)
      if vim.bo[args.buf].syntax == "" or vim.bo[args.buf].syntax == vim.bo[args.buf].filetype then
        vim.bo[args.buf].syntax = "lua"
      end
    end,
  })
  vim.api.nvim_create_autocmd({ "BufEnter", "BufWinEnter" }, {
    group = group,
    callback = function(args)
      local buf = args.buf ~= 0 and args.buf or vim.api.nvim_get_current_buf()
      M.pull_for_buffer(buf)
      statusline.on_active_change(buf, state.opts)
    end,
  })
  return group
end

local function stop_clients(timeout_ms)
  local clients = vim.lsp.get_clients({ name = "picolsp" })
  for _, client in ipairs(clients) do
    client:stop(true)
  end
  if #clients > 0 then
    vim.wait(timeout_ms or 1000, function()
      return #vim.lsp.get_clients({ name = "picolsp" }) == 0
    end, 10)
  end
  return #clients
end

local function clear_runtime_state()
  state.compat = {}
  state.client_info = {}
  state.version_warned = false
  state.binary_error_notified = false
  statusline.reset()
end

local function refresh_statusline()
  statusline.on_active_change(vim.api.nvim_get_current_buf(), state.opts)
  pcall(vim.cmd, "redrawstatus")
end

local function attach_loaded_buffers()
  local fts = {}
  for _, ft in ipairs(filetypes_for(state.opts)) do
    fts[ft] = true
  end
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(buf) and fts[vim.bo[buf].filetype] then
      vim.api.nvim_exec_autocmds("FileType", { buffer = buf, modeline = false })
    end
  end
end

--- Configure and enable the plugin.
function M.setup(opts)
  opts = config.resolve(opts)
  stop_clients(1000)
  state.opts = opts
  clear_runtime_state()
  state.binary = nil
  state.binary_override = nil
  statusline.setup_highlights()

  filetype.register()
  pcall(vim.treesitter.language.register, "lua", { "pico8", "pico8-lua" })
  state.format_group = vim.api.nvim_create_augroup("PicoLSPFormat", { clear = true })
  register_autocmds()

  -- Existing buffers opened before setup get the configured filetype. Under
  -- auto, detect workspace .lua files; under never/always, undo pre-setup
  -- ftdetect workspace detection so plain lua overrides still apply.
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(buf) then
      local name = vim.api.nvim_buf_get_name(buf)
      local ft = vim.bo[buf].filetype
      if name:lower():match("%.p8$") and (ft == "" or ft == "text") then
        vim.bo[buf].filetype = "pico8"
      elseif name:lower():match("%.lua$") then
        if opts.lua_attachment == "auto" and ft == "lua" and filetype.lua_filetype(name, buf) == "pico8-lua" then
          vim.bo[buf].filetype = "pico8-lua"
        elseif opts.lua_attachment ~= "auto" and ft == "pico8-lua" and filetype.is_pico8_workspace(name) then
          vim.bo[buf].filetype = "lua"
        end
      end
    end
  end

  -- Eager resolution/auto-download at setup/start; failures never abort setup.
  local path, err = binary.resolve(opts, state.deps)
  if path then
    state.binary = path
  else
    state.binary_error_notified = true
    notify_error(err or "could not resolve PicoLSP server binary")
  end

  -- Replace (not deep-merge) any prior registration so removed settings and
  -- capabilities do not persist across repeated setup() calls.
  vim.lsp.config["picolsp"] = {
    name = "picolsp",
    cmd = cmd_builder,
    root_dir = root_dir_for,
    filetypes = filetypes_for(opts),
    settings = { picolsp = opts.settings },
    capabilities = client_capabilities(opts),
    handlers = {
      ["picolsp/budget"] = on_budget_notification,
    },
    on_init = on_init,
    on_attach = on_attach,
    on_exit = on_exit,
  }
  vim.lsp.enable("picolsp")
  require("picolsp.commands").register()
  state.setup_done = true
  return M
end

function M.restart()
  stop_clients(1000)
  clear_runtime_state()
  state.binary = nil
  local path, err = usable_binary_override(), nil
  if not path then
    path, err = binary.resolve(state.opts, state.deps)
  end
  if path then
    state.binary = path
  else
    state.binary_error_notified = true
    notify_error(err or "could not resolve PicoLSP server binary")
  end
  attach_loaded_buffers()
  refresh_statusline()
  return path, err
end

--- Explicit update command implementation: refuses cmd override and swaps on success.
function M.update_server()
  if state.opts.cmd then
    local msg = string.format(
      "cannot update server while cmd override is set (%s); update the configured binary manually",
      state.opts.cmd
    )
    notify_error(msg)
    return nil, msg
  end
  local had_clients = stop_clients(1000) > 0
  local previous_binary = state.binary
  local previous_override = state.binary_override
  clear_runtime_state()
  local path, err = download.update(state.opts, state.deps)
  if not path then
    notify_error("server update failed: " .. tostring(err))
    state.binary_override = previous_override
    if had_clients then
      state.binary = previous_binary
      M.restart()
    else
      state.binary = previous_binary
      refresh_statusline()
    end
    return nil, err
  end
  state.binary = path
  state.binary_override = path
  notify(vim.log.levels.INFO, string.format("PicoLSP server updated to v%s", state.opts.server_version))
  -- Recreate clients against the new binary (the old process was stopped so
  -- Windows can replace the executable) and refresh statusline state.
  attach_loaded_buffers()
  refresh_statusline()
  return path
end

--- Structured version information lines for :PicoLSPInfo.
function M.info_lines()
  local lines = {
    string.format("PicoLSP plugin version: %s", config.PLUGIN_VERSION),
    string.format("Minimum server version: %s", config.MIN_SERVER_VERSION),
    string.format("Pinned/configured server version: %s", state.opts.server_version),
    string.format("Server binary: %s", state.binary or "not found"),
  }
  local server_version = nil
  local advertised = {}
  for _, client in ipairs(vim.lsp.get_clients({ name = "picolsp" })) do
    local info = state.client_info[client.id]
    if info and info.server_version then
      server_version = info.server_version
      advertised = info.budget_versions or {}
    end
    break
  end
  local pico8 = config.TARGET_PICO8_VERSION
  if state.binary then
    local vinfo = binary.version_info(state.binary, state.deps)
    if vinfo then
      server_version = server_version or vinfo.serverVersion
      pico8 = vinfo.pico8Version or pico8
    end
  end
  lines[#lines + 1] = string.format("Server version: %s", server_version or "unknown")
  lines[#lines + 1] = string.format("Target PICO-8 version: %s", pico8)
  lines[#lines + 1] = string.format(
    "Budget protocol versions: plugin [%s], server [%s]",
    table.concat(config.SUPPORTED_BUDGET_PROTOCOL_VERSIONS, ","),
    table.concat(advertised, ",")
  )
  return lines
end

function M.statusline(bufnr)
  return statusline.statusline(bufnr, state.opts)
end

function M.status(bufnr)
  return statusline.status(bufnr, state.opts)
end

function M.statusline_highlight(bufnr)
  local ctx = statusline.active_context(bufnr or vim.api.nvim_get_current_buf())
  if not ctx then
    return "PicoLSPBudgetOk"
  end
  return statusline.highlight_group(ctx.primary)
end

function M.filetypes()
  return filetypes_for(state.opts)
end

--- User event helper exported for docs/tests.
M.on_budget_notification = on_budget_notification

package.loaded["picolsp"] = M
package.loaded["picolsp.init"] = M
return M
