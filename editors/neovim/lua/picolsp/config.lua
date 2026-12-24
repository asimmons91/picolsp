-- Shared constants, defaults, and SemVer helpers for the PicoLSP Neovim plugin.
local M = {}

M.PLUGIN_VERSION = "0.4.0"
M.MIN_SERVER_VERSION = "0.4.0"
M.PINNED_SERVER_VERSION = "0.4.0"
M.SUPPORTED_BUDGET_PROTOCOL_VERSIONS = { 1 }
M.TARGET_PICO8_VERSION = "0.2.7"

M.defaults = {
  cmd = nil,
  settings = {},
  auto_download = false,
  server_version = M.PINNED_SERVER_VERSION,
  lua_attachment = "auto",
  format_on_save = true,
  fix_on_save = true,
  statusline = { enabled = true, format = nil },
  server_log_level = "warn",
  log_file = nil,
}

local function is_string(v)
  return type(v) == "string"
end

local ARRAY_SETTING_KEYS = {
  standaloneLuaGlobs = true,
  exclude = true,
  metaFiles = true,
}

-- Neovim encodes empty Lua tables as JSON arrays. Server settings contain
-- nested objects (budget, diagnostics.severities, lint.options, ...), so mark
-- empty object tables recursively while leaving known array settings as arrays.
local function mark_empty_objects(value, key)
  if type(value) ~= "table" then
    return value
  end
  if next(value) == nil then
    if ARRAY_SETTING_KEYS[key] then
      return value
    end
    return vim.empty_dict()
  end
  for k, v in pairs(value) do
    if type(v) == "table" then
      value[k] = mark_empty_objects(v, k)
    end
  end
  return value
end

--- Merge and validate setup options with defaults.
function M.resolve(opts)
  opts = opts or {}
  if type(opts) ~= "table" then
    error("picolsp.setup expected an options table")
  end
  local out = vim.deepcopy(M.defaults)
  if opts.cmd ~= nil then
    if not is_string(opts.cmd) or opts.cmd == "" then
      error("picolsp.setup: cmd must be a non-empty string path")
    end
    out.cmd = opts.cmd
  end
  if opts.settings ~= nil then
    if type(opts.settings) ~= "table" then
      error("picolsp.setup: settings must be a table")
    end
    out.settings = vim.deepcopy(opts.settings)
  end
  out.settings = mark_empty_objects(out.settings, "settings")
  if opts.auto_download ~= nil then
    if type(opts.auto_download) ~= "boolean" then
      error("picolsp.setup: auto_download must be a boolean")
    end
    out.auto_download = opts.auto_download
  end
  if opts.server_version ~= nil then
    if not is_string(opts.server_version) or opts.server_version == "" then
      error("picolsp.setup: server_version must be a non-empty string")
    end
    out.server_version = opts.server_version
  end
  if opts.lua_attachment ~= nil then
    local valid = { auto = true, always = true, never = true }
    if not valid[opts.lua_attachment] then
      error("picolsp.setup: lua_attachment must be 'auto', 'always', or 'never'")
    end
    out.lua_attachment = opts.lua_attachment
  end
  if opts.format_on_save ~= nil then
    if type(opts.format_on_save) ~= "boolean" then
      error("picolsp.setup: format_on_save must be a boolean")
    end
    out.format_on_save = opts.format_on_save
  end
  if opts.fix_on_save ~= nil then
    if type(opts.fix_on_save) ~= "boolean" then
      error("picolsp.setup: fix_on_save must be a boolean")
    end
    out.fix_on_save = opts.fix_on_save
  end
  if opts.statusline ~= nil then
    if type(opts.statusline) ~= "table" then
      error("picolsp.setup: statusline must be a table")
    end
    if opts.statusline.enabled ~= nil then
      if type(opts.statusline.enabled) ~= "boolean" then
        error("picolsp.setup: statusline.enabled must be a boolean")
      end
      out.statusline.enabled = opts.statusline.enabled
    end
    if opts.statusline.format ~= nil then
      if type(opts.statusline.format) ~= "function" then
        error("picolsp.setup: statusline.format must be a function")
      end
      out.statusline.format = opts.statusline.format
    end
  end
  if opts.server_log_level ~= nil then
    local levels = { error = true, warn = true, info = true, debug = true }
    if not is_string(opts.server_log_level) or not levels[opts.server_log_level] then
      error("picolsp.setup: server_log_level must be error, warn, info, or debug")
    end
    out.server_log_level = opts.server_log_level
  end
  if opts.log_file ~= nil then
    if not is_string(opts.log_file) or opts.log_file == "" then
      error("picolsp.setup: log_file must be a non-empty string path")
    end
    out.log_file = opts.log_file
  end
  return out
end

--- True when the plugin should advertise/use the optional budget protocol.
function M.budget_protocol_enabled(opts)
  local exp = opts and opts.settings and opts.settings.experimental
  if type(exp) == "table" and exp.budgetNotifications == false then
    return false
  end
  return true
end

--- Parse a SemVer string (optional leading `v`, optional prerelease/build).
-- Returns { major, minor, patch, prerelease } or nil when unparseable.
function M.parse_semver(raw)
  if type(raw) ~= "string" then
    return nil
  end
  local trimmed = raw:match("^%s*(.-)%s*$")
  trimmed = trimmed:gsub("^v", "", 1)
  local major, minor, patch, rest = trimmed:match("^(%d+)%.(%d+)%.(%d+)(.*)$")
  if not major then
    return nil
  end
  local prerelease = nil
  if rest ~= "" then
    local pre, build = rest:match("^%-([%w%.%-]+)(%+[%w%.%-]+)$")
    if not pre then
      pre = rest:match("^%-([%w%.%-]+)$")
    end
    if not pre then
      if rest:match("^%+[%w%.%-]+$") then
        pre = ""
      else
        return nil
      end
    end
    if pre ~= "" then
      prerelease = {}
      for part in pre:gmatch("[^%.]+") do
        if part == "" then
          return nil
        end
        prerelease[#prerelease + 1] = part
      end
    end
  end
  return {
    major = tonumber(major),
    minor = tonumber(minor),
    patch = tonumber(patch),
    prerelease = prerelease,
  }
end

local function compare_prerelease(a, b)
  if a == nil and b == nil then
    return 0
  end
  if a == nil then
    return 1 -- release > prerelease
  end
  if b == nil then
    return -1
  end
  local n = math.max(#a, #b)
  for i = 1, n do
    local x, y = a[i], b[i]
    if x == nil then
      return -1
    end
    if y == nil then
      return 1
    end
    local xn, yn = tonumber(x), tonumber(y)
    if xn and yn then
      if xn ~= yn then
        return xn < yn and -1 or 1
      end
    elseif xn then
      return -1
    elseif yn then
      return 1
    elseif x ~= y then
      return x < y and -1 or 1
    end
  end
  return 0
end

--- Compare two parsed or raw SemVer versions. Returns -1, 0, 1 or nil if invalid.
function M.compare_versions(a, b)
  local pa = type(a) == "table" and a or M.parse_semver(a)
  local pb = type(b) == "table" and b or M.parse_semver(b)
  if not pa or not pb then
    return nil
  end
  for _, key in ipairs({ "major", "minor", "patch" }) do
    if pa[key] ~= pb[key] then
      return pa[key] < pb[key] and -1 or 1
    end
  end
  return compare_prerelease(pa.prerelease, pb.prerelease)
end

--- True when version `a` is >= `b`; nil if either is unparseable.
function M.version_at_least(a, b)
  local cmp = M.compare_versions(a, b)
  if cmp == nil then
    return nil
  end
  return cmp >= 0
end

--- Pick the highest common budget protocol version (or nil).
function M.highest_common_version(client_versions, server_versions)
  local best = nil
  if type(client_versions) ~= "table" or type(server_versions) ~= "table" then
    return nil
  end
  for _, cv in ipairs(client_versions) do
    for _, sv in ipairs(server_versions) do
      if type(cv) == "number" and type(sv) == "number" and cv == sv and (best == nil or cv > best) then
        best = cv
      end
    end
  end
  return best
end

return M
