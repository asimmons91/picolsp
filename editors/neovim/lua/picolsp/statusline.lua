-- Snapshot storage, active-context selection, and shared budget formatting.
local uri_util = require("picolsp.uri")
local M = {}

M.canonical_uri = uri_util.canonical

M.snapshots = {}
M.snapshot_owners = {} -- uri -> { [owner] = true }
M.snapshot_provider_data = {} -- uri -> { [owner] = { snapshot, seq } }
M.snapshot_current_owner = {} -- uri -> owner that produced M.snapshots[uri]
M.snapshot_sequence = 0
M.last_active_key = nil

function M.reset()
  M.snapshots = {}
  M.snapshot_owners = {}
  M.snapshot_provider_data = {}
  M.snapshot_current_owner = {}
  M.snapshot_sequence = 0
  M.last_active_key = nil
end

function M.setup_highlights()
  vim.api.nvim_set_hl(0, "PicoLSPBudgetOk", { link = "Normal", default = true })
  vim.api.nvim_set_hl(0, "PicoLSPBudgetWarn", { link = "DiagnosticWarn", default = true })
  vim.api.nvim_set_hl(0, "PicoLSPBudgetOver", { link = "DiagnosticError", default = true })
end

function M.fire_event(uri)
  local function fire()
    pcall(vim.api.nvim_exec_autocmds, "User", {
      pattern = "PicoLSPBudget",
      modeline = false,
      data = { uri = uri or "" },
    })
  end
  if vim.in_fast_event and vim.in_fast_event() then
    vim.schedule(fire)
  else
    fire()
  end
end

function M.buffer_uri(bufnr)
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  if not vim.api.nvim_buf_is_valid(bufnr) then
    return nil
  end
  local name = vim.api.nvim_buf_get_name(bufnr)
  if name == nil or name == "" then
    return nil
  end
  local ok, u = pcall(vim.uri_from_bufnr, bufnr)
  if ok and u and u ~= "" then
    return uri_util.canonical(u)
  end
  return uri_util.canonical(vim.uri_from_fname(name))
end

--- Store a pushed snapshot; returns true when state changed.
local function latest_provider_snapshot(uri)
  local providers = M.snapshot_provider_data[uri]
  if not providers then
    return nil, nil, nil
  end
  local best_owner, best
  for owner, entry in pairs(providers) do
    if best == nil or (entry.seq or 0) > (best.seq or 0) then
      best_owner, best = owner, entry
    end
  end
  if best == nil then
    return nil, nil, nil
  end
  return best.snapshot, best_owner, best
end

function M.store_snapshot(snapshot, owner)
  if type(snapshot) ~= "table" or type(snapshot.unit) ~= "table" or type(snapshot.unit.uri) ~= "string" then
    return false
  end
  local uri = uri_util.canonical(snapshot.unit.uri)
  if snapshot.state == "removed" then
    if owner == nil then
      local existed = M.snapshots[uri] ~= nil
      M.snapshots[uri] = nil
      M.snapshot_owners[uri] = nil
      M.snapshot_provider_data[uri] = nil
      M.snapshot_current_owner[uri] = nil
      if existed then
        M.fire_event(uri)
      end
      return existed
    end
    local providers = M.snapshot_provider_data[uri]
    if providers then
      providers[owner] = nil
    end
    local owners = M.snapshot_owners[uri]
    if owners then
      owners[owner] = nil
    end
    local current = M.snapshot_current_owner[uri]
    if current ~= owner then
      return false
    end
    local replacement, replacement_owner = latest_provider_snapshot(uri)
    if replacement ~= nil then
      M.snapshots[uri] = vim.deepcopy(replacement)
      M.snapshot_current_owner[uri] = replacement_owner
      if owners and next(owners) == nil then
        M.snapshot_owners[uri] = nil
      end
      M.fire_event(uri)
      return true
    end
    if owners and next(owners) ~= nil then
      return false
    end
    local existed = M.snapshots[uri] ~= nil
    M.snapshots[uri] = nil
    M.snapshot_owners[uri] = nil
    M.snapshot_provider_data[uri] = nil
    M.snapshot_current_owner[uri] = nil
    if existed then
      M.fire_event(uri)
    end
    return existed
  end
  if snapshot.state ~= "updated" then
    return false
  end
  local copy = vim.deepcopy(snapshot)
  copy.unit.uri = uri
  if type(copy.contributors) == "table" then
    for _, contrib in ipairs(copy.contributors) do
      if type(contrib) == "table" and type(contrib.uri) == "string" then
        contrib.uri = uri_util.canonical(contrib.uri)
      end
    end
  end
  M.snapshots[uri] = copy
  if owner ~= nil then
    M.snapshot_sequence = M.snapshot_sequence + 1
    local owners = M.snapshot_owners[uri]
    if not owners then
      owners = {}
      M.snapshot_owners[uri] = owners
    end
    owners[owner] = true
    local providers = M.snapshot_provider_data[uri]
    if not providers then
      providers = {}
      M.snapshot_provider_data[uri] = providers
    end
    providers[owner] = { snapshot = vim.deepcopy(copy), seq = M.snapshot_sequence }
    M.snapshot_current_owner[uri] = owner
  else
    M.snapshot_current_owner[uri] = nil
  end
  M.fire_event(uri)
  return true
end

function M.store_snapshots(list, owner)
  local changed = false
  if type(list) ~= "table" then
    return false
  end
  for _, snapshot in ipairs(list) do
    if M.store_snapshot(snapshot, owner) then
      changed = true
    end
  end
  return changed
end

function M.remove_owner(owner)
  if owner == nil then
    return false
  end
  local changed = false
  local uris = {}
  for uri, owners in pairs(M.snapshot_owners) do
    if owners[owner] then
      uris[#uris + 1] = uri
    end
  end
  for _, uri in ipairs(uris) do
    local owners = M.snapshot_owners[uri]
    owners[owner] = nil
    local providers = M.snapshot_provider_data[uri]
    if providers then
      providers[owner] = nil
    end
    local current = M.snapshot_current_owner[uri]
    if current == owner then
      local replacement, replacement_owner = latest_provider_snapshot(uri)
      if replacement ~= nil then
        M.snapshots[uri] = vim.deepcopy(replacement)
        M.snapshot_current_owner[uri] = replacement_owner
        M.fire_event(uri)
        changed = true
      else
        if M.snapshots[uri] ~= nil then
          M.snapshots[uri] = nil
          M.fire_event(uri)
          changed = true
        end
        M.snapshot_current_owner[uri] = nil
      end
    end
    if next(owners) == nil then
      M.snapshot_owners[uri] = nil
      M.snapshot_provider_data[uri] = nil
      if M.snapshot_current_owner[uri] == owner then
        M.snapshot_current_owner[uri] = nil
      end
    end
  end
  return changed
end

local function sorted_updated()
  local out = {}
  for _, snapshot in pairs(M.snapshots) do
    if snapshot.state == "updated" and snapshot.unit then
      out[#out + 1] = snapshot
    end
  end
  table.sort(out, function(a, b)
    return tostring(a.unit.uri) < tostring(b.unit.uri)
  end)
  return out
end

function M.relevant_snapshots(bufnr)
  local uri = M.buffer_uri(bufnr)
  if not uri then
    return {}, nil
  end
  local own = M.snapshots[uri]
  if own and own.state == "updated" and own.unit and (own.unit.kind == "cart" or own.unit.kind == "standalone") then
    return { own }, uri
  end
  local parents = {}
  for _, snapshot in ipairs(sorted_updated()) do
    if snapshot.unit.uri ~= uri then
      for _, contrib in ipairs(snapshot.contributors or {}) do
        if contrib.uri == uri and contrib.kind == "file" then
          parents[#parents + 1] = snapshot
          break
        end
      end
    end
  end
  table.sort(parents, function(a, b)
    return a.unit.uri < b.unit.uri
  end)
  return parents, uri
end

function M.active_context(bufnr)
  local snapshots, uri = M.relevant_snapshots(bufnr)
  if #snapshots == 0 then
    return nil
  end
  return {
    snapshots = snapshots,
    primary = snapshots[1],
    uri = uri,
    bufnr = bufnr or vim.api.nvim_get_current_buf(),
    parents = #snapshots - 1,
  }
end

--- Shared compact status text (§6.2).
function M.compact_text(snapshot, ctx)
  local unit = snapshot.unit or {}
  local prefix = unit.kind == "standalone" and "PICO-8 (standalone)" or "PICO-8"
  local tokens = snapshot.tokens or {}
  local chars = snapshot.characters or {}
  local flags = ""
  if tokens.level == "limit" or chars.level == "limit" then
    flags = " !!"
  elseif tokens.level == "warning" or chars.level == "warning" then
    flags = " !"
  end
  local parents = ""
  if ctx and ctx.parents and ctx.parents > 0 then
    parents = string.format(" (+%d)", ctx.parents)
  end
  return string.format(
    "%s %d/%d tok · %d/%d ch%s%s",
    prefix,
    tokens.used or 0,
    tokens.limit or 0,
    chars.used or 0,
    chars.limit or 0,
    flags,
    parents
  )
end

function M.status(bufnr, opts)
  if not opts then
    local ok, init = pcall(require, "picolsp")
    opts = ok and init.get_options and init.get_options() or nil
  end
  if not opts then
    return nil
  end
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  local ctx = M.active_context(bufnr)
  if not ctx then
    return nil
  end
  local text
  local sl = opts.statusline or {}
  if sl.format then
    text = sl.format(ctx.primary, ctx)
  else
    text = M.compact_text(ctx.primary, ctx)
  end
  return {
    text = text,
    snapshots = ctx.snapshots,
    primary = ctx.primary,
  }
end

function M.statusline(bufnr, opts)
  if not opts then
    local ok, init = pcall(require, "picolsp")
    opts = ok and init.get_options and init.get_options() or nil
  end
  if opts and opts.statusline and opts.statusline.enabled == false then
    return ""
  end
  local st = M.status(bufnr, opts)
  if not st then
    return ""
  end
  return tostring(st.text or "")
end

--- Highlight group matching the primary snapshot's worst level.
function M.highlight_group(snapshot)
  if not snapshot then
    return "PicoLSPBudgetOk"
  end
  local tokens = snapshot.tokens or {}
  local chars = snapshot.characters or {}
  if tokens.level == "limit" or chars.level == "limit" then
    return "PicoLSPBudgetOver"
  elseif tokens.level == "warning" or chars.level == "warning" then
    return "PicoLSPBudgetWarn"
  end
  return "PicoLSPBudgetOk"
end

local function escape_cell(text)
  text = tostring(text or "")
  text = text:gsub("\r", " "):gsub("\n", " ")
  return text:gsub("|", "\\|")
end

local function metric_suffix(metric)
  local used = metric.used or 0
  local limit = metric.limit or 0
  local over = metric.over
  if over == nil then
    over = math.max(used - limit, 0)
  end
  if over > 0 then
    return string.format("%d over", over)
  end
  local remaining = metric.remaining
  if remaining == nil then
    remaining = math.max(limit - used, 0)
  end
  return string.format("%d remaining", remaining)
end

--- Shared canonical Markdown breakdown document (§6.3).
function M.breakdown_markdown(snapshots, active_uri)
  if type(snapshots) ~= "table" or #snapshots == 0 then
    return ""
  end
  local sections = {}
  local active_key = active_uri and uri_util.canonical(active_uri) or nil
  for _, snapshot in ipairs(snapshots) do
    local unit = snapshot.unit or {}
    local tokens = snapshot.tokens or {}
    local chars = snapshot.characters or {}
    local title
    if unit.kind == "standalone" then
      title = string.format("# PICO-8 Budget — PICO-8 (standalone) — %s", unit.name or "")
    else
      title = string.format("# PICO-8 Budget — %s", unit.name or "")
    end
    local lines = { title, "" }
    lines[#lines + 1] = string.format(
      "**Tokens:** %d / %d (%s)",
      tokens.used or 0,
      tokens.limit or 0,
      metric_suffix(tokens)
    )
    lines[#lines + 1] = string.format(
      "**Characters:** %d / %d (%s)",
      chars.used or 0,
      chars.limit or 0,
      metric_suffix(chars)
    )
    lines[#lines + 1] = string.format("**Warning threshold:** %d%%", snapshot.warningThreshold or 90)
    local unit_key = type(unit.uri) == "string" and uri_util.canonical(unit.uri) or unit.uri
    if active_key and active_key ~= unit_key then
      local total_tokens, total_chars, total_occ, found = 0, 0, 0, false
      for _, contrib in ipairs(snapshot.contributors or {}) do
        local contrib_key = type(contrib.uri) == "string" and uri_util.canonical(contrib.uri) or contrib.uri
        if contrib_key == active_key then
          found = true
          total_tokens = total_tokens + (contrib.tokens or 0)
          total_chars = total_chars + (contrib.chars or 0)
          total_occ = total_occ + (contrib.occurrences or 1)
        end
      end
      if found then
        lines[#lines + 1] = string.format(
          "This file contributes: %d tokens, %d characters (occurrences: %d)",
          total_tokens,
          total_chars,
          total_occ
        )
      end
    end
    lines[#lines + 1] = ""
    lines[#lines + 1] = "| Contributor | Kind | Tokens | Characters |"
    lines[#lines + 1] = "|---|---|---:|---:|"
    for _, contrib in ipairs(snapshot.contributors or {}) do
      lines[#lines + 1] = string.format(
        "| %s | %s | %d | %d |",
        escape_cell(contrib.label),
        escape_cell(contrib.kind),
        contrib.tokens or 0,
        contrib.chars or 0
      )
    end
    lines[#lines + 1] = string.format(
      "| **Total** | | **%d** | **%d** |",
      tokens.used or 0,
      chars.used or 0
    )
    sections[#sections + 1] = table.concat(lines, "\n")
  end
  return table.concat(sections, "\n\n---\n\n")
end

--- Fire User PicoLSPBudget when the active buffer's context changes.
function M.on_active_change(bufnr, opts)
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  local status = M.status(bufnr, opts)
  local uri = M.buffer_uri(bufnr) or ""
  local key = uri .. "|" .. (status and tostring(status.primary.unit.uri) or "") .. "|" .. (status and tostring(status.text) or "")
  if key ~= M.last_active_key then
    M.last_active_key = key
    M.fire_event(uri)
  end
end

return M
