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

local function split_path_query_fragment(path)
  local cut = nil
  local q = path:find("?", 1, true)
  if q then
    cut = q
  end
  local h = path:find("#", 1, true)
  if h and (not cut or h < cut) then
    cut = h
  end
  return cut and path:sub(1, cut - 1) or path
end

local function clean_path(path)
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
  -- The server's URIToPath/NormalizeURI drops query and fragment components.
  local path_part = split_path_query_fragment(path)
  if path_part:sub(1, 1) ~= "/" then
    return raw
  end
  -- Reject malformed percent escapes like net/url.Parse does.
  if not has_valid_percent_escapes(path_part) then
    return raw
  end
  local decoded = clean_path(percent_decode(path_part))
  local uv = vim.uv or vim.loop
  local is_windows = vim.fn.has("win32") == 1
  local real_input = decoded
  if is_windows and real_input:match("^/[A-Za-z]:") then
    real_input = real_input:sub(2)
  end
  local resolved = uv and uv.fs_realpath and uv.fs_realpath(real_input) or nil
  if resolved and resolved ~= "" then
    resolved = resolved:gsub("\\", "/")
    if is_windows and resolved:match("^[A-Za-z]:") then
      resolved = "/" .. resolved
    end
    decoded = clean_path(resolved)
  end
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
  local path_part = split_path_query_fragment(path)
  if path_part:sub(1, 1) ~= "/" or not has_valid_percent_escapes(path_part) then
    return nil
  end
  return clean_path(percent_decode(path_part))
end

M.canonical_uri = M.canonical

return M
