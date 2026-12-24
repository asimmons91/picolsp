-- Verified release download/extraction for the Neovim plugin.
local config = require("picolsp.config")

local M = {}

M.RELEASES_URL = "https://github.com/asimmons91/picolsp/releases/download"

M.SYSTEM_TIMEOUT_MS = 15000
M.HTTP_TIMEOUT_MS = 120000
M.EXTRACT_TIMEOUT_MS = 120000
local LOCK_TIMEOUT_MS = 60000
-- Longer than the worst-case HTTP/extract operation (2*HTTP + extract time)
-- so a live install cannot be mistaken for a stale lock.
local LOCK_STALE_SECONDS = 900

local function default_deps()
  local uv = vim.uv or vim.loop
  return {
    stdpath_data = function()
      return vim.fn.stdpath("data")
    end,
    is_windows = function()
      return vim.fn.has("win32") == 1
    end,
    goos = function()
      local sys = uv.os_uname().sysname:lower()
      if sys == "linux" then
        return "linux"
      elseif sys == "darwin" then
        return "darwin"
      elseif sys:match("windows") or sys:match("mingw") or sys:match("msys") then
        return "windows"
      end
      return nil
    end,
    goarch = function()
      local machine = uv.os_uname().machine:lower()
      if machine == "x86_64" or machine == "amd64" then
        return "amd64"
      elseif machine == "aarch64" or machine == "arm64" or machine == "arm" then
        return "arm64"
      end
      return nil
    end,
    executable = function(path)
      if path == "/bin/sh" then
        return uv.fs_stat(path) ~= nil
      end
      return vim.fn.executable(path) == 1
    end,
    system = function(cmd)
      return vim.system(cmd, { timeout = M.SYSTEM_TIMEOUT_MS }):wait(M.SYSTEM_TIMEOUT_MS)
    end,
    http_get = function(url, dest)
      local result = vim.system({
        "curl",
        "--fail",
        "--location",
        "--silent",
        "--show-error",
        "--output",
        dest,
        url,
      }, { timeout = M.HTTP_TIMEOUT_MS }):wait(M.HTTP_TIMEOUT_MS)
      if result.code ~= 0 then
        if result.code == 124 then
          return nil, string.format("curl timed out for %s after %dms", url, M.HTTP_TIMEOUT_MS)
        end
        local detail = result.stderr and result.stderr ~= "" and (": " .. result.stderr) or ""
        return nil, string.format("curl failed for %s (exit %s)%s", url, tostring(result.code), detail)
      end
      return true
    end,
    exists = function(path)
      return uv.fs_stat(path) ~= nil
    end,
    is_dir = function(path)
      local st = uv.fs_stat(path)
      return st ~= nil and st.type == "directory"
    end,
    mkdir = function(path)
      local ok = vim.fn.mkdir(path, "p")
      if ok == 0 and not uv.fs_stat(path) then
        return nil, "could not create directory " .. path
      end
      return true
    end,
    read_file = function(path)
      local f, err = io.open(path, "rb")
      if not f then
        return nil, err or ("cannot read " .. path)
      end
      local data = f:read("*a")
      f:close()
      return data
    end,
    write_file = function(path, data)
      local f, err = io.open(path, "wb")
      if not f then
        return nil, err or ("cannot write " .. path)
      end
      f:write(data)
      f:close()
      return true
    end,
    sha256 = function(data)
      return vim.fn.sha256(data):lower()
    end,
    chmod = function(path, mode)
      local ok, err = uv.fs_chmod(path, mode)
      if not ok then
        return nil, err or ("could not chmod " .. path)
      end
      return true
    end,
    rename = function(from, to)
      local ok, err = uv.fs_rename(from, to)
      if not ok then
        return nil, err or string.format("could not rename %s to %s", from, to)
      end
      return true
    end,
    remove = function(path)
      vim.fn.delete(path, "rf")
      return true
    end,
    list_dir = function(path)
      local fd = uv.fs_scandir(path)
      local names = {}
      if not fd then
        return names
      end
      while true do
        local name = uv.fs_scandir_next(fd)
        if not name then
          break
        end
        names[#names + 1] = name
      end
      return names
    end,
    extract = function(archive, dest, goos, ext)
      local cmd
      if ext == ".zip" then
        cmd = { "unzip", "-q", archive, "-d", dest }
      else
        cmd = { "tar", "-xzf", archive, "-C", dest }
      end
      local result = vim.system(cmd, { timeout = M.EXTRACT_TIMEOUT_MS }):wait(M.EXTRACT_TIMEOUT_MS)
      if result.code ~= 0 then
        if result.code == 124 then
          return nil, string.format("archive extraction timed out after %dms", M.EXTRACT_TIMEOUT_MS)
        end
        local detail = result.stderr and result.stderr ~= "" and (": " .. result.stderr) or ""
        return nil, string.format("archive extraction failed (exit %s)%s", tostring(result.code), detail)
      end
      return true
    end,
  }
end

M.default_deps = default_deps

local RESERVED_VERSION_NAMES = {
  con = true,
  prn = true,
  aux = true,
  nul = true,
  com1 = true,
  com2 = true,
  com3 = true,
  com4 = true,
  com5 = true,
  com6 = true,
  com7 = true,
  com8 = true,
  com9 = true,
  lpt1 = true,
  lpt2 = true,
  lpt3 = true,
  lpt4 = true,
  lpt5 = true,
  lpt6 = true,
  lpt7 = true,
  lpt8 = true,
  lpt9 = true,
}

local function valid_version_identifiers(text)
  if text == "" or text:find("..", 1, true) then
    return false
  end
  local start = 1
  while true do
    local dot = text:find(".", start, true)
    local part = dot and text:sub(start, dot - 1) or text:sub(start)
    if part == "" or not part:match("^[%w%-]+$") then
      return false
    end
    if not dot then
      return true
    end
    start = dot + 1
  end
end

local function valid_server_version(version)
  if type(version) ~= "string" or version == "" or #version > 128 then
    return false
  end
  if
    version == "."
    or version == ".."
    or version:find("..", 1, true)
    or version:find("[/\\:]")
    or version:find("%s")
  then
    return false
  end
  local lower = version:lower()
  if RESERVED_VERSION_NAMES[lower] then
    return false
  end
  local core, suffix = version:match("^(%d+%.%d+%.%d+)(.*)$")
  if not core then
    return false
  end
  if suffix == "" then
    return true
  end
  if suffix:sub(1, 1) == "-" then
    local rest = suffix:sub(2)
    local plus = rest:find("+", 1, true)
    if plus then
      local pre = rest:sub(1, plus - 1)
      local build = rest:sub(plus + 1)
      return valid_version_identifiers(pre) and valid_version_identifiers(build)
    end
    return valid_version_identifiers(rest)
  end
  if suffix:sub(1, 1) == "+" then
    return valid_version_identifiers(suffix:sub(2))
  end
  return false
end

--- Return a cache-safe version validation error (or nil).
function M.validate_version(version)
  if type(version) ~= "string" or version == "" then
    return "server version must be a non-empty string"
  end
  if not valid_server_version(version) then
    return "invalid server version for cache path: " .. tostring(version)
  end
  return nil
end

function M.release_base_url(version)
  return string.format("%s/v%s/", M.RELEASES_URL, version)
end

--- Map (version, goos, goarch) to the release asset name and extension.
function M.asset_name(version, goos, goarch)
  local err = M.validate_version(version)
  if err then
    return nil, nil, err
  end
  local valid_goos = { linux = true, darwin = true, windows = true }
  if not valid_goos[goos] then
    return nil, nil, "unsupported OS for PicoLSP release download: " .. tostring(goos)
  end
  if goarch ~= "amd64" and goarch ~= "arm64" then
    return nil, nil, "unsupported architecture for PicoLSP release download: " .. tostring(goarch)
  end
  local ext = goos == "windows" and ".zip" or ".tar.gz"
  local name = string.format("picolsp_%s_%s_%s%s", version, goos, goarch, ext)
  return name, ext, nil
end

function M.cache_root(deps)
  deps = deps or default_deps()
  local data = deps.stdpath_data()
  if not data or data == "" then
    error("vim.fn.stdpath('data') returned an empty path")
  end
  return data .. "/picolsp"
end

function M.cache_path(version, deps)
  deps = deps or default_deps()
  local exe = deps.is_windows() and "picolsp.exe" or "picolsp"
  return M.cache_root(deps) .. "/" .. version .. "/" .. exe
end

--- Parse checksums.txt into filename -> lowercase sha256 map.
function M.parse_checksums(text)
  local out = {}
  if type(text) ~= "string" then
    return out
  end
  for line in text:gmatch("[^\r\n]+") do
    local hash, name = line:match("^(%x+)[ \t]+(.+)$")
    if hash and #hash == 64 then
      name = name:gsub("^%s+", ""):gsub("%s+$", "")
      if name ~= "" then
        out[name] = hash:lower()
      end
    end
  end
  return out
end

local function id_suffix()
  local uv = vim.uv or vim.loop
  local now = uv.hrtime and uv.hrtime() or os.time()
  return string.format("%d-%d-%d", vim.fn.getpid(), os.time(), now % 1000000)
end

local function lock_token()
  local uv = vim.uv or vim.loop
  local now = uv.hrtime and uv.hrtime() or os.time()
  return string.format("%d-%d-%.0f", vim.fn.getpid(), os.time(), now % 1000000000000)
end

local function read_lock_owner(lock)
  local f = io.open(lock .. "/owner", "r")
  if not f then
    return nil
  end
  local data = f:read("*a")
  f:close()
  if type(data) ~= "string" then
    return nil
  end
  return data:match("^%s*(.-)%s*$")
end

local function write_lock_owner(lock, token)
  local f, err = io.open(lock .. "/owner", "w")
  if not f then
    return nil, err
  end
  f:write(token)
  f:close()
  return true
end

local function remove_quarantined_lock(quarantine, lock, expected_owner)
  local uv = vim.uv or vim.loop
  if read_lock_owner(quarantine) ~= expected_owner then
    -- A fresh lock was moved between the stale check and rename; restore it
    -- when the lock path is still free.
    if not uv.fs_stat(lock) then
      pcall(uv.fs_rename, quarantine, lock)
    end
    return false
  end
  if expected_owner ~= nil then
    local ok = uv.fs_unlink(quarantine .. "/owner")
    if not ok then
      if not uv.fs_stat(lock) then
        pcall(uv.fs_rename, quarantine, lock)
      end
      return false
    end
  end
  local ok = uv.fs_rmdir(quarantine)
  if ok then
    return true
  end
  if not uv.fs_stat(quarantine) then
    return true
  end
  -- Once the expected owner was removed, never restore the malformed
  -- directory to the lock path; retry recursive cleanup in quarantine.
  pcall(vim.fn.delete, quarantine, "rf")
  if not uv.fs_stat(quarantine) then
    return true
  end
  return false
end

local function acquire_lock(root)
  local uv = vim.uv or vim.loop
  local lock = root .. "/.picolsp-install.lock"
  local token = lock_token()
  local start = uv.now()
  while true do
    local ok = uv.fs_mkdir(lock, 448) -- 0700
    if ok then
      local wrote, werr = write_lock_owner(lock, token)
      if not wrote then
        pcall(uv.fs_rmdir, lock)
        return nil, nil, "failed to initialize PicoLSP cache lock: " .. tostring(werr)
      end
      return lock, token, nil
    end
    if uv.now() - start >= LOCK_TIMEOUT_MS then
      return nil, nil, "timed out waiting for PicoLSP cache lock"
    end
    local st = uv.fs_stat(lock)
    if
      st
      and st.type == "directory"
      and st.mtime
      and st.mtime.sec
      and (os.time() - st.mtime.sec) > LOCK_STALE_SECONDS
    then
      -- Re-check ownership and age, then atomically rename the stale lock to
      -- a unique quarantine path before verifying/deleting its owner file.
      local owner = read_lock_owner(lock)
      local st2 = uv.fs_stat(lock)
      local still_stale = st2
        and st2.type == "directory"
        and st2.mtime
        and st2.mtime.sec
        and (os.time() - st2.mtime.sec) > LOCK_STALE_SECONDS
        and read_lock_owner(lock) == owner
      if still_stale then
        local quarantine = lock .. ".stale-" .. lock_token()
        if uv.fs_rename(lock, quarantine) then
          if not remove_quarantined_lock(quarantine, lock, owner) then
            vim.wait(25)
          end
        else
          vim.wait(25)
        end
      else
        vim.wait(25)
      end
    else
      vim.wait(25)
    end
  end
end

local function release_lock(lock, token)
  if read_lock_owner(lock) ~= token then
    return
  end
  local uv = vim.uv or vim.loop
  local quarantine = lock .. ".release-" .. lock_token()
  if not uv.fs_rename(lock, quarantine) then
    return
  end
  remove_quarantined_lock(quarantine, lock, token)
end

local function fail_cleanup(deps, tmpdir, message)
  if tmpdir then
    pcall(deps.remove, tmpdir)
  end
  return nil, message
end

local function install_locked(version, goos, asset, ext, root, deps)
  local tmpdir = root .. "/.tmp-" .. version .. "-" .. id_suffix()
  local ok, merr = deps.mkdir(tmpdir)
  if not ok then
    return nil, merr
  end

  local checksums_path = tmpdir .. "/checksums.txt"
  local url = M.release_base_url(version)
  local dlok, dlerr = deps.http_get(url .. "checksums.txt", checksums_path)
  if not dlok then
    return fail_cleanup(deps, tmpdir, dlerr or "failed to download checksums.txt")
  end
  local checksums_text, rerr = deps.read_file(checksums_path)
  if not checksums_text then
    return fail_cleanup(deps, tmpdir, rerr or "failed to read checksums.txt")
  end
  local checksums = M.parse_checksums(checksums_text)
  local expected = checksums[asset]
  if not expected then
    return fail_cleanup(deps, tmpdir, string.format("checksums.txt has no entry for %s; refusing to install", asset))
  end

  local archive_path = tmpdir .. "/" .. asset
  dlok, dlerr = deps.http_get(url .. asset, archive_path)
  if not dlok then
    return fail_cleanup(deps, tmpdir, dlerr or ("failed to download " .. asset))
  end
  local archive_data, aerr = deps.read_file(archive_path)
  if not archive_data then
    return fail_cleanup(deps, tmpdir, aerr or ("failed to read " .. archive_path))
  end
  local actual = deps.sha256(archive_data):lower()
  if actual ~= expected then
    return fail_cleanup(
      deps,
      tmpdir,
      string.format("SHA-256 mismatch for %s: expected %s, got %s", asset, expected, actual)
    )
  end

  local extract_dir = tmpdir .. "/extract"
  ok, merr = deps.mkdir(extract_dir)
  if not ok then
    return fail_cleanup(deps, tmpdir, merr)
  end
  local exok, exerr = deps.extract(archive_path, extract_dir, goos, ext)
  if not exok then
    return fail_cleanup(deps, tmpdir, exerr or "archive extraction failed")
  end
  local exe_name = goos == "windows" and "picolsp.exe" or "picolsp"
  local extracted_bin = extract_dir .. "/" .. exe_name
  if not deps.exists(extracted_bin) then
    return fail_cleanup(deps, tmpdir, string.format("archive %s does not contain %s at its root", asset, exe_name))
  end
  if checksums[exe_name] then
    local bin_data, berr = deps.read_file(extracted_bin)
    if not bin_data then
      return fail_cleanup(deps, tmpdir, berr or ("failed to read extracted " .. exe_name))
    end
    local bin_hash = deps.sha256(bin_data):lower()
    if bin_hash ~= checksums[exe_name] then
      return fail_cleanup(
        deps,
        tmpdir,
        string.format(
          "SHA-256 mismatch for extracted %s: expected %s, got %s",
          exe_name,
          checksums[exe_name],
          bin_hash
        )
      )
    end
  end
  if goos ~= "windows" then
    local cok, cerr = deps.chmod(extracted_bin, 493) -- 0755
    if not cok then
      return fail_cleanup(deps, tmpdir, cerr)
    end
  end

  local target = M.cache_path(version, deps)
  local target_dir = vim.fs.dirname(target)
  ok, merr = deps.mkdir(target_dir)
  if not ok then
    return fail_cleanup(deps, tmpdir, merr)
  end
  local staging = target_dir .. "/.picolsp.tmp-" .. id_suffix()
  local rok, rerr2 = deps.rename(extracted_bin, staging)
  if not rok then
    return fail_cleanup(deps, tmpdir, rerr2)
  end
  local backup = target .. ".old"
  local had_old = deps.exists(target)
  if had_old then
    if deps.exists(backup) then
      pcall(deps.remove, backup)
    end
    local bok, berr = deps.rename(target, backup)
    if not bok then
      pcall(deps.remove, staging)
      return fail_cleanup(deps, tmpdir, berr)
    end
  end
  local iok, ierr = deps.rename(staging, target)
  if not iok then
    if had_old then
      pcall(deps.rename, backup, target)
    end
    pcall(deps.remove, staging)
    return fail_cleanup(deps, tmpdir, ierr)
  end
  if had_old then
    pcall(deps.remove, backup)
  end
  pcall(deps.remove, tmpdir)
  return target
end

--- Install the configured release version, replacing only on full success.
function M.install(opts, deps)
  deps = deps or default_deps()
  opts = opts or config.resolve({})
  local version = opts.server_version or config.PINNED_SERVER_VERSION
  local verr = M.validate_version(version)
  if verr then
    return nil, verr
  end
  local goos = deps.goos()
  local goarch = deps.goarch()
  local asset, ext, aerr = M.asset_name(version, goos, goarch)
  if aerr then
    return nil, aerr
  end
  if not deps.executable("curl") then
    return nil, "PicoLSP download requires curl on PATH"
  end
  local extractor = ext == ".zip" and "unzip" or "tar"
  if not deps.executable(extractor) then
    return nil, string.format("PicoLSP download requires %s on PATH", extractor)
  end

  local root = M.cache_root(deps)
  local ok, merr = deps.mkdir(root)
  if not ok then
    return nil, merr
  end
  local lock, token, lerr = acquire_lock(root)
  if not lock then
    return nil, lerr
  end
  local pcall_ok, result, install_err = xpcall(function()
    return install_locked(version, goos, asset, ext, root, deps)
  end, debug.traceback)
  release_lock(lock, token)
  if not pcall_ok then
    return nil, tostring(result)
  end
  return result, install_err
end

--- Ensure the configured cached version exists, downloading only if missing.
function M.ensure(opts, deps)
  deps = deps or default_deps()
  opts = opts or config.resolve({})
  local version = opts.server_version or config.PINNED_SERVER_VERSION
  local verr = M.validate_version(version)
  if verr then
    return nil, verr
  end
  local target = M.cache_path(version, deps)
  if not opts.force and deps.exists(target) and deps.executable(target) then
    return target
  end
  return M.install(opts, deps)
end

--- Explicitly re-download and swap the configured version.
function M.update(opts, deps)
  local copy = vim.deepcopy(opts or config.resolve({}))
  copy.force = true
  return M.install(copy, deps)
end

return M
