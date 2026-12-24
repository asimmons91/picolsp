-- Server binary discovery and version inspection for the Neovim plugin.
local config = require("picolsp.config")
local download = require("picolsp.download")

local M = {}

local function default_deps()
  local deps = download.default_deps()
  deps.exepath = function(name)
    local p = vim.fn.exepath(name)
    if p == nil or p == "" then
      return nil
    end
    return p
  end
  deps.stdpath_cache = function()
    return vim.fn.stdpath("cache")
  end
  return deps
end

M.default_deps = default_deps

local function merge_deps(deps)
  local out = default_deps()
  if deps then
    for k, v in pairs(deps) do
      out[k] = v
    end
  end
  return out
end

--- Resolve the server binary in documented order:
-- cmd override -> picolsp on PATH -> cached version -> optional download.
-- Returns path, err, source.
function M.resolve(opts, deps)
  opts = opts or config.resolve({})
  deps = merge_deps(deps)
  if opts.cmd then
    if not deps.executable(opts.cmd) then
      return nil, string.format("configured PicoLSP server binary is not executable: %s", opts.cmd), "cmd"
    end
    return opts.cmd, nil, "cmd"
  end
  local version = opts.server_version or config.PINNED_SERVER_VERSION
  local verr = download.validate_version(version)
  if verr then
    return nil, verr, "cache"
  end
  local on_path = deps.exepath("picolsp")
  if on_path and on_path ~= "" and deps.executable(on_path) then
    return on_path, nil, "path"
  end
  local cached = download.cache_path(version, deps)
  if deps.exists(cached) and deps.executable(cached) then
    return cached, nil, "cache"
  end
  if opts.auto_download then
    local path, err = download.ensure(opts, deps)
    if path then
      return path, nil, "download"
    end
    return nil, err or "PicoLSP server download failed", "download"
  end
  return nil,
    string.format(
      "PicoLSP server binary not found (wanted version %s). Install picolsp on PATH, set require('picolsp').setup({ cmd = '/path/to/picolsp' }), or enable auto_download = true.",
      version
    ),
    "missing"
end

--- Run `picolsp version --json` and return the parsed object.
function M.version_info(path, deps)
  deps = merge_deps(deps)
  if not path then
    return nil, "no server binary configured"
  end
  if not deps.executable(path) then
    return nil, "server binary is not executable: " .. tostring(path)
  end
  local result = deps.system({ path, "version", "--json" })
  if not result or result.code ~= 0 then
    local detail = result and result.stderr and result.stderr ~= "" and (": " .. result.stderr) or ""
    if result and result.code == 124 then
      detail = string.format(": timed out after %dms", download.SYSTEM_TIMEOUT_MS)
    end
    return nil,
      string.format(
        "could not read PicoLSP server version from %s (exit %s)%s",
        path,
        tostring(result and result.code),
        detail
      )
  end
  local decoded
  local ok = pcall(function()
    local trimmed = (result.stdout or ""):gsub("%s+$", "")
    decoded = vim.json.decode(trimmed)
  end)
  if not ok or type(decoded) ~= "table" then
    return nil, "server version --json output is not valid JSON"
  end
  if type(decoded.serverVersion) ~= "string" or type(decoded.pico8Version) ~= "string" then
    return nil, "server version --json output is missing serverVersion/pico8Version"
  end
  if type(decoded.budgetProtocolVersions) ~= "table" then
    decoded.budgetProtocolVersions = {}
  end
  return decoded
end

--- Log path used for server stderr/logs.
function M.log_path(opts, deps)
  if opts and opts.log_file then
    return opts.log_file
  end
  deps = merge_deps(deps)
  return deps.stdpath_cache() .. "/picolsp/picolsp.log"
end

local function ensure_parent_dir(path, deps)
  local dir = vim.fs.dirname(path)
  if dir and dir ~= "" and dir ~= "." then
    local ok, err = deps.mkdir(dir)
    if not ok then
      return nil, err
    end
  end
  return true
end

--- Append a timestamped session header to the server log (created if absent).
function M.append_log_header(path, opts, deps)
  deps = merge_deps(deps)
  local ok, err = ensure_parent_dir(path, deps)
  if not ok then
    return nil, err
  end
  local header =
    string.format(
      "[%s] PicoLSP Neovim plugin %s starting server %s (target PICO-8 %s)\n",
      os.date("!%Y-%m-%dT%H:%M:%SZ"),
      config.PLUGIN_VERSION,
      (opts and opts.server_version) or config.PINNED_SERVER_VERSION,
      config.TARGET_PICO8_VERSION
    )
  local f, oerr = io.open(path, "a")
  if not f then
    return nil, oerr or ("could not open log file " .. path)
  end
  f:write(header)
  f:close()
  return true
end

--- Build the process command for launching the server over stdio.
-- On POSIX systems stderr is also redirected to the log file; on Windows the
-- server's --log-file flag captures its logger output.
function M.server_command(path, opts, log_path, deps)
  deps = merge_deps(deps)
  local args = { path, "--stdio", "--log-level", opts.server_log_level or "warn" }
  if log_path then
    args[#args + 1] = "--log-file"
    args[#args + 1] = log_path
  end
  if not deps.is_windows() and log_path and deps.executable("/bin/sh") then
    local wrapped = {
      "/bin/sh",
      "-c",
      'log="$1"; shift; exec "$@" 2>>"$log"',
      "picolsp",
      log_path,
    }
    for _, a in ipairs(args) do
      wrapped[#wrapped + 1] = a
    end
    return wrapped
  end
  return args
end

return M
