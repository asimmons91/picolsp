-- File URI canonicalization matching the server's source.FileURI encoding.
local M = {}

local function percent_decode(text)
  return (text:gsub("%%(%x%x)", function(hex)
    return string.char(tonumber(hex, 16))
  end))
end

local function has_valid_percent_escapes(text)
  local i = 1
  while i <= #text do
    if text:sub(i, i) == "%" then
      if not text:sub(i + 1, i + 2):match("^%x%x$") then
        return false
      end
      i = i + 3
    else
      i = i + 1
    end
  end
  return true
end

local function split_path_and_fragment(path)
  local q = path:find("?", 1, true)
  local h = path:find("#", 1, true)
  local cut = nil
  if q then
    cut = q
  end
  if h and (not cut or h < cut) then
    cut = h
  end
  local path_part = cut and path:sub(1, cut - 1) or path
  local fragment = nil
  if h then
    fragment = path:sub(h + 1)
  end
  return path_part, fragment
end

local clean_path

local function equal_fold(a, b)
  if a == b then
    return true
  end
  if a:find("[\128-\255]") or b:find("[\128-\255]") then
    return vim.fn.match(a, "\\c\\V\\^" .. vim.fn.escape(b, "\\") .. "\\$") ~= -1
  end
  return a:lower() == b:lower()
end

local function resolve_case_insensitive_path(decoded)
  local uv = vim.uv or vim.loop
  local is_windows = vim.fn.has("win32") == 1
  local is_macos = vim.fn.has("mac") == 1 or vim.fn.has("macunix") == 1 or vim.fn.has("osx") == 1
  if not is_windows and not is_macos then
    return decoded
  end
  local cur = "/"
  local rest = decoded
  local windows_drive = is_windows and decoded:match("^/[A-Za-z]:") ~= nil
  if windows_drive then
    -- libuv/Win32 requires C:/... rather than /C:/... for scandir/lstat.
    cur = decoded:sub(2, 4)
    rest = decoded:sub(5)
  else
    rest = decoded:sub(2)
  end
  local function finish(path)
    if windows_drive then
      if path:sub(1, 1) ~= "/" then
        path = "/" .. path
      end
    end
    return clean_path(path)
  end
  local parts = {}
  for part in rest:gmatch("[^/]+") do
    parts[#parts + 1] = part
  end
  for i, part in ipairs(parts) do
    local entries = nil
    local handle = uv and uv.fs_scandir and uv.fs_scandir(cur)
    if handle then
      entries = {}
      while true do
        local name = uv.fs_scandir_next(handle)
        if not name then
          break
        end
        entries[#entries + 1] = name
      end
    end
    local match = nil
    if entries then
      for _, name in ipairs(entries) do
        if name == part then
          match = name
          break
        end
      end
      if not match then
        for _, name in ipairs(entries) do
          if equal_fold(name, part) then
            match = name
            break
          end
        end
      end
    end
    if not match then
      local base = cur
      if base:sub(-1) ~= "/" then
        base = base .. "/"
      end
      local candidate = base .. part
      if uv and uv.fs_lstat and uv.fs_lstat(candidate) then
        match = part
      else
        local tail = table.concat(parts, "/", i)
        return finish(base .. tail)
      end
    end
    if cur:sub(-1) ~= "/" then
      cur = cur .. "/"
    end
    cur = cur .. match
  end
  return finish(cur)
end

clean_path = function(path)
  local absolute = path:sub(1, 1) == "/"
  local parts = {}
  for segment in path:gmatch("[^/]+") do
    if segment == "." then
      -- skip
    elseif segment == ".." then
      if #parts > 0 and parts[#parts] ~= ".." then
        table.remove(parts)
      elseif not absolute then
        parts[#parts + 1] = ".."
      end
    else
      parts[#parts + 1] = segment
    end
  end
  local out = (absolute and "/" or "") .. table.concat(parts, "/")
  if out == "" then
    return absolute and "/" or "."
  end
  return out
end

local function encode_path(path)
  return (path:gsub("[^A-Za-z0-9%-%._~/]", function(ch)
    return string.format("%%%02X", string.byte(ch))
  end))
end

--- Canonicalize a file:// URI to the server's vscode-uri style encoding.
-- Non-file or unparseable URIs are returned unchanged. Supports Windows drive
-- paths (file:///C:/... -> file:///c%3A/...), uppercase percent escapes,
-- percent-encoding of @ , ' and non-ASCII bytes, and literal percent escapes.
function M.canonical(raw)
  if type(raw) ~= "string" or raw == "" then
    return raw
  end
  local scheme, rest = raw:match("^(%a[%w+.-]*):(.*)$")
  if not scheme or scheme:lower() ~= "file" then
    return raw
  end
  if rest:sub(1, 2) ~= "//" then
    return raw
  end
  local after = rest:sub(3)
  local authority, path
  if after == "" then
    return raw
  end
  if after:sub(1, 1) == "/" then
    authority = ""
    path = after
  else
    local slash = after:find("/", 1, true)
    if not slash then
      return raw
    end
    authority = after:sub(1, slash - 1)
    path = after:sub(slash)
  end
  if authority ~= "" and authority:lower() ~= "localhost" then
    -- Preserve remote file authorities distinctly instead of treating them as
    -- local paths; canonicalize the common localhost/empty authority cases.
    return raw
  end
  -- The server's URIToPath/NormalizeURI drops query and fragment components
  -- while net/url.Parse validates path and fragment percent escapes.
  local path_part, fragment = split_path_and_fragment(path)
  if path_part:sub(1, 1) ~= "/" then
    return raw
  end
  if not has_valid_percent_escapes(path_part) or (fragment and not has_valid_percent_escapes(fragment)) then
    return raw
  end
  local decoded = clean_path(percent_decode(path_part))
  decoded = resolve_case_insensitive_path(decoded)
  -- Windows drive letters are lowercased by the server's URI encoder.
  decoded = decoded:gsub("^/(%a):", function(drive)
    return "/" .. drive:lower() .. ":"
  end)
  return "file://" .. encode_path(decoded)
end

--- Decode a file URI to a best-effort filesystem path (or nil).
function M.path(raw)
  if type(raw) ~= "string" or raw == "" then
    return nil
  end
  local scheme, rest = raw:match("^(%a[%w+.-]*):(.*)$")
  if not scheme or scheme:lower() ~= "file" or rest:sub(1, 2) ~= "//" then
    return nil
  end
  local after = rest:sub(3)
  local authority, path
  if after:sub(1, 1) == "/" then
    authority = ""
    path = after
  else
    local slash = after:find("/", 1, true)
    if not slash then
      return nil
    end
    authority = after:sub(1, slash - 1)
    path = after:sub(slash)
  end
  if authority ~= "" and authority:lower() ~= "localhost" then
    return nil
  end
  local path_part, fragment = split_path_and_fragment(path)
  if path_part:sub(1, 1) ~= "/" or not has_valid_percent_escapes(path_part) or
    (fragment and not has_valid_percent_escapes(fragment)) then
    return nil
  end
  return clean_path(percent_decode(path_part))
end

M.canonical_uri = M.canonical

return M
