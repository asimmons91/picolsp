-- File URI canonicalization matching the server's source.FileURI encoding.
local M = {}

local function percent_decode(text)
  return (text:gsub("%%(%x%x)", function(hex)
    return string.char(tonumber(hex, 16))
  end))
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
  if after:sub(1, 1) == "/" then
    authority = ""
    path = after
  else
    local slash = after:find("/", 1, true)
    if not slash then
      authority = after
      path = "/"
    else
      authority = after:sub(1, slash - 1)
      path = after:sub(slash)
    end
  end
  if authority ~= "" and authority:lower() ~= "localhost" then
    -- Preserve remote file authorities distinctly instead of treating them as
    -- local paths; canonicalize the common localhost/empty authority cases.
    return raw
  end
  local query = ""
  local fragment = ""
  local path_part = path
  local q = path_part:find("?", 1, true)
  if q then
    query = path_part:sub(q)
    path_part = path_part:sub(1, q - 1)
  end
  local h = path_part:find("#", 1, true)
  if h then
    fragment = path_part:sub(h)
    path_part = path_part:sub(1, h - 1)
  end
  if path_part:sub(1, 1) ~= "/" then
    return raw
  end
  local decoded = clean_path(percent_decode(path_part))
  -- Windows drive letters are lowercased by the server's URI encoder.
  decoded = decoded:gsub("^/(%a):", function(drive)
    return "/" .. drive:lower() .. ":"
  end)
  local encoded_path = encode_path(decoded)
  local encoded_query = query == "" and "" or encode_path(percent_decode(query))
  local encoded_fragment = fragment == "" and "" or encode_path(percent_decode(fragment))
  return "file://" .. encoded_path .. encoded_query .. encoded_fragment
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
  return clean_path(percent_decode(path))
end

M.canonical_uri = M.canonical

return M
