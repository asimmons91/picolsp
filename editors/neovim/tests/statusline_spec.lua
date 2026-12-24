local t = require("tests.harness")
local statusline = require("picolsp.statusline")

local function metric(used, limit, level)
  local remaining = limit - used
  if remaining < 0 then
    remaining = 0
  end
  local over = used - limit
  if over < 0 then
    over = 0
  end
  return { used = used, limit = limit, remaining = remaining, over = over, level = level or "ok" }
end

local function cart_snapshot(uri, name, opts)
  opts = opts or {}
  local used = opts.tokens_used or 100
  local chars_used = opts.chars_used or 500
  local contributors = opts.contributors or {
    { label = "Tab 1", kind = "cart-tab", uri = uri, tab = 0, tokens = used, chars = chars_used, occurrences = 1 },
  }
  return {
    protocolVersion = 1,
    state = "updated",
    unit = { uri = uri, name = name or "game.p8", kind = opts.kind or "cart" },
    tokens = metric(used, 8192, opts.token_level),
    characters = metric(chars_used, 65535, opts.char_level),
    warningThreshold = 90,
    contributors = contributors,
  }
end

local function named_buffer(path)
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_buf_set_name(buf, path)
  return buf
end

t.test("active context selection and compact text", function()
  statusline.reset()
  local buf_cart = named_buffer("/tmp/picolsp-game.p8")
  local buf_lua = named_buffer("/tmp/picolsp-lib.lua")
  local buf_unrelated = named_buffer("/tmp/unrelated.txt")
  local cart_uri = vim.uri_from_bufnr(buf_cart)
  local lua_uri = vim.uri_from_bufnr(buf_lua)
  statusline.store_snapshot(cart_snapshot(cart_uri, "game.p8"))
  t.eq(statusline.statusline(buf_cart), "PICO-8 100/8192 tok · 500/65535 ch")
  local st = statusline.status(buf_cart)
  t.eq(st.primary.unit.name, "game.p8")
  t.eq(st.text, "PICO-8 100/8192 tok · 500/65535 ch")
  -- Included .lua: parents sorted by URI and (+N).
  statusline.reset()
  local cart_a = "file:///tmp/a.p8"
  local cart_b = "file:///tmp/b.p8"
  statusline.store_snapshot(cart_snapshot(cart_a, "b.p8", {
    contributors = { { label = "lib.lua", kind = "file", uri = lua_uri, tokens = 20, chars = 100, occurrences = 1 } },
    tokens_used = 90, chars_used = 400, token_level = "warning",
  }))
  statusline.store_snapshot(cart_snapshot(cart_b, "a.p8", {
    contributors = { { label = "lib.lua", kind = "file", uri = lua_uri, tokens = 40, chars = 200, occurrences = 2 } },
    tokens_used = 100, chars_used = 500,
  }))
  local lst = statusline.status(buf_lua)
  t.ok(lst ~= nil)
  t.eq(#lst.snapshots, 2)
  t.eq(lst.snapshots[1].unit.uri, cart_a, "parents sorted by unit URI")
  t.eq(lst.primary, lst.snapshots[1])
  t.match(lst.text, " tok · ", "compact format")
  t.match(lst.text, " %(%+1%)$", "multi-parent suffix")
  t.match(lst.text, " ! %(%+1%)$", "warning flag before parents")
  -- Unrelated buffer hides status.
  t.eq(statusline.statusline(buf_unrelated), "")
  t.eq(statusline.status(buf_unrelated), nil)
  for _, b in ipairs({ buf_cart, buf_lua, buf_unrelated }) do
    pcall(vim.api.nvim_buf_delete, b, { force = true })
  end
end)

t.test("compact flags, standalone prefix, custom format and highlight", function()
  statusline.reset()
  local uri = "file:///tmp/standalone.lua"
  local buf = named_buffer("/tmp/standalone.lua")
  local buf_uri = vim.uri_from_bufnr(buf)
  local snap = cart_snapshot(buf_uri, "standalone.lua", {
    kind = "standalone",
    tokens_used = 8290,
    token_level = "limit",
    chars_used = 1000,
    char_level = "ok",
    contributors = { { label = "standalone.lua", kind = "file", uri = buf_uri, tokens = 8290, chars = 1000, occurrences = 1 } },
  })
  statusline.store_snapshot(snap)
  t.eq(statusline.compact_text(snap, {}), "PICO-8 (standalone) 8290/8192 tok · 1000/65535 ch !!")
  t.eq(statusline.highlight_group(snap), "PicoLSPBudgetOver")
  local warn = cart_snapshot(uri, "lone.lua", { kind = "standalone", token_level = "warning" })
  t.eq(statusline.highlight_group(warn), "PicoLSPBudgetWarn")
  t.eq(statusline.highlight_group(cart_snapshot(uri, "ok.lua")), "PicoLSPBudgetOk")
  local custom_opts = {
    statusline = {
      enabled = true,
      format = function(primary, state)
        return string.format("custom:%s:%d", primary.unit.name, state.parents)
      end,
    },
  }
  t.eq(statusline.statusline(buf, custom_opts), "custom:standalone.lua:0")
  t.eq(statusline.statusline(buf, { statusline = { enabled = false } }), "")
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
end)

t.test("markdown breakdown content and occurrences", function()
  local cart_uri = "file:///tmp/game.p8"
  local lib_uri = "file:///tmp/lib.lua"
  local snap = cart_snapshot(cart_uri, "game.p8", {
    tokens_used = 7420,
    chars_used = 41200,
    contributors = {
      { label = "Tab 1 (init)", kind = "cart-tab", uri = cart_uri, tab = 0, tokens = 3000, chars = 18000, occurrences = 1 },
      { label = "lib.lua", kind = "file", uri = lib_uri, tokens = 4420, chars = 23200, occurrences = 2 },
    },
  })
  local md = statusline.breakdown_markdown({ snap })
  for _, needle in ipairs({
    "# PICO-8 Budget — game.p8",
    "**Tokens:** 7420 / 8192 (772 remaining)",
    "**Characters:** 41200 / 65535 (24335 remaining)",
    "**Warning threshold:** 90%",
    "| Contributor | Kind | Tokens | Characters |",
    "| Tab 1 (init) | cart-tab | 3000 | 18000 |",
    "| lib.lua | file | 4420 | 23200 |",
    "| **Total** | | **7420** | **41200** |",
  }) do
    t.contains(md, needle, "breakdown markdown")
  end
  t.eq(md:find("This file contributes", 1, true), nil, "own cart has no included summary")
  local included_md = statusline.breakdown_markdown({ snap }, lib_uri)
  t.contains(included_md, "This file contributes: 4420 tokens, 23200 characters (occurrences: 2)")
  -- Over-limit suffix and standalone title.
  local over = cart_snapshot("file:///tmp/over.p8", "over.p8", { tokens_used = 8290, chars_used = 10 })
  t.contains(statusline.breakdown_markdown({ over }), "**Tokens:** 8290 / 8192 (98 over)")
  local standalone = cart_snapshot("file:///tmp/lone.lua", "lone.lua", { kind = "standalone", tokens_used = 3, chars_used = 3 })
  local smd = statusline.breakdown_markdown({ standalone })
  t.contains(smd, "PICO-8 (standalone)")
  t.contains(smd, "lone.lua")
  -- Missing occurrences defaults to 1.
  local old = cart_snapshot("file:///tmp/old.p8", "old.p8", {
    contributors = { { label = "lib.lua", kind = "file", uri = lib_uri, tokens = 1, chars = 2 } },
  })
  t.contains(statusline.breakdown_markdown({ old }, lib_uri), "(occurrences: 1)")
end)

t.test("URI canonicalization matches server encoding", function()
  local uri_util = require("picolsp.uri")
  t.eq(uri_util.canonical("file:///C:/proj/game.p8"), "file:///c%3A/proj/game.p8")
  t.eq(uri_util.canonical("file:///c%3A/proj/game.p8"), "file:///c%3A/proj/game.p8")
  t.eq(uri_util.canonical("file://localhost/C:/proj/game.p8"), "file:///c%3A/proj/game.p8")
  t.eq(uri_util.canonical("file:///tmp/a@b,c'd.p8"), "file:///tmp/a%40b%2Cc%27d.p8")
  t.eq(uri_util.canonical("file:///tmp/a%40b%2Cc%27d.p8"), "file:///tmp/a%40b%2Cc%27d.p8")
  t.eq(uri_util.canonical("file:///tmp/caf%c3%a9.p8"), "file:///tmp/caf%C3%A9.p8")
  t.eq(uri_util.canonical("file:///tmp/literal%2520.p8"), "file:///tmp/literal%2520.p8")
  t.eq(uri_util.canonical("untitled:Untitled-1"), "untitled:Untitled-1")
  t.eq(uri_util.canonical("file:///tmp/a.p8"), "file:///tmp/a.p8")
  t.eq(uri_util.canonical("file:///tmp/a.p8?x=1"), "file:///tmp/a.p8")
  t.eq(uri_util.canonical("file:///tmp/a.p8#frag?x=1"), "file:///tmp/a.p8")
  t.eq(uri_util.canonical("file:///tmp/a.p8%23frag"), "file:///tmp/a.p8%23frag")
  t.eq(uri_util.canonical("file://localhost"), "file://localhost")
  t.eq(uri_util.canonical("file:///tmp/a%zz"), "file:///tmp/a%zz")
  t.eq(uri_util.canonical("file:///tmp/a.p8#frag%zz"), "file:///tmp/a.p8#frag%zz")
  t.eq(uri_util.path("file:///tmp/a.p8#frag%zz"), nil)
  local root = vim.fn.tempname()
  vim.fn.mkdir(root .. "/real", "p")
  local f = assert(io.open(root .. "/real/a.p8", "w"))
  f:write("x=1")
  f:close()
  local greek = assert(io.open(root .. "/ς.p8", "w"))
  greek:write("x=1")
  greek:close()
  if (vim.uv or vim.loop).fs_symlink("real", root .. "/link") then
    local link_uri = uri_util.canonical("file://" .. root .. "/link/a.p8")
    t.ok(link_uri:find("/link/a.p8", 1, true) ~= nil, "symlink path preserved")
    t.eq(link_uri:find("/real/a.p8", 1, true), nil, "symlink target not substituted")
  end
  t.eq(statusline.canonical_uri("file:///C:/x@y.p8"), "file:///c%3A/x%40y.p8")
  -- Exercise the macOS/Windows case-resolution branches without requiring
  -- those hosts; both must preserve canonical encoding and not call globals.
  local old_has = vim.fn.has
  local ok, err = pcall(function()
    vim.fn.has = function(name)
      if name == "mac" or name == "macunix" or name == "osx" then
        return 1
      end
      if name == "win32" then
        return 0
      end
      return old_has(name)
    end
    t.eq(uri_util.canonical("file:///tmp/nonexistent-dir/a.p8"), "file:///tmp/nonexistent-dir/a.p8")
    t.eq(
      uri_util.canonical("file://" .. root .. "/Σ.p8"),
      uri_util.canonical("file://" .. root .. "/ς.p8"),
      "Unicode simple-fold matches recorded directory casing"
    )
    vim.fn.has = function(name)
      if name == "win32" then
        return 1
      end
      if name == "mac" or name == "macunix" or name == "osx" then
        return 0
      end
      return old_has(name)
    end
    t.eq(uri_util.canonical("file:///c:/proj/game.p8"), "file:///c%3A/proj/game.p8")
  end)
  vim.fn.has = old_has
  if not ok then
    error(err)
  end
end)

t.test("snapshot ownership removal keeps other clients", function()
  statusline.reset()
  local a = cart_snapshot("file:///tmp/owner-a.p8", "a.p8")
  local b = cart_snapshot("file:///tmp/owner-b.p8", "b.p8")
  statusline.store_snapshot(a, 101)
  statusline.store_snapshot(b, 202)
  statusline.remove_owner(101)
  t.eq(statusline.snapshots["file:///tmp/owner-a.p8"], nil)
  t.ok(statusline.snapshots["file:///tmp/owner-b.p8"] ~= nil, "other client snapshot kept")
  statusline.remove_owner(202)
  t.eq(statusline.snapshots["file:///tmp/owner-b.p8"], nil)
  local shared = cart_snapshot("file:///tmp/shared.p8", "shared.p8")
  statusline.store_snapshot(shared, 1)
  statusline.store_snapshot(shared, 2)
  statusline.remove_owner(2)
  t.ok(statusline.snapshots["file:///tmp/shared.p8"] ~= nil, "other provider keeps shared snapshot")
  statusline.remove_owner(1)
  t.eq(statusline.snapshots["file:///tmp/shared.p8"], nil)
  -- Stable restoration order: removing a non-current provider does not
  -- downgrade the current snapshot; removing the current provider restores
  -- the most recent remaining provider and fires a change event.
  local uri3 = "file:///tmp/shared3.p8"
  local snapA = cart_snapshot(uri3, "shared3.p8", { tokens_used = 10 })
  local snapB = cart_snapshot(uri3, "shared3.p8", { tokens_used = 20 })
  local snapC = cart_snapshot(uri3, "shared3.p8", { tokens_used = 30 })
  local events = 0
  local aug = vim.api.nvim_create_augroup("PicoLSPTestOwnerEvents", { clear = true })
  vim.api.nvim_create_autocmd("User", {
    group = aug,
    pattern = "PicoLSPBudget",
    callback = function()
      events = events + 1
    end,
  })
  statusline.store_snapshot(snapA, 1)
  statusline.store_snapshot(snapB, 2)
  statusline.store_snapshot(snapC, 3)
  statusline.remove_owner(1)
  t.eq(statusline.snapshots[uri3].tokens.used, 30, "non-current removal preserves latest provider")
  events = 0
  local changed = statusline.remove_owner(3)
  t.eq(changed, true, "removing current provider reports change")
  t.eq(events, 1, "restored provider snapshot fires event")
  t.eq(statusline.snapshots[uri3].tokens.used, 20, "most recent remaining provider restored")
  statusline.remove_owner(2)
  t.eq(statusline.snapshots[uri3], nil)
  vim.api.nvim_del_augroup_by_id(aug)
end)

t.test("statusline matches canonical and Neovim-style URIs with special names", function()
  statusline.reset()
  local root = vim.fn.tempname()
  vim.fn.mkdir(root, "p")
  local lua_path = root .. "/a@b,c'dé.lua"
  local cart_path = root .. "/a@b,c'dé.p8"
  local buf = named_buffer(lua_path)
  local nvim_lua_uri = vim.uri_from_bufnr(buf)
  local nvim_cart_uri = vim.uri_from_fname(cart_path)
  local snap = cart_snapshot(nvim_cart_uri, "cart.p8", {
    contributors = {
      { label = "lib.lua", kind = "file", uri = nvim_lua_uri, tokens = 20, chars = 100, occurrences = 1 },
    },
  })
  statusline.store_snapshot(snap)
  local canonical_cart = require("picolsp.uri").canonical(nvim_cart_uri)
  local st = statusline.status(buf)
  t.ok(st ~= nil, "parent snapshot matched special URI")
  t.eq(st.primary.unit.uri, canonical_cart)
  local md = statusline.breakdown_markdown(st.snapshots, nvim_lua_uri)
  t.contains(md, "This file contributes: 20 tokens, 100 characters (occurrences: 1)")
  -- Store/remove by equivalent Windows drive URI forms.
  statusline.reset()
  local win_uri = "file:///c%3A/proj/game.p8"
  statusline.store_snapshot(cart_snapshot(win_uri, "game.p8"))
  t.ok(statusline.snapshots[win_uri] ~= nil)
  statusline.store_snapshot({ protocolVersion = 1, state = "removed", unit = { uri = "file:///C:/proj/game.p8" } })
  t.eq(statusline.snapshots[win_uri], nil, "drive URI removal matches canonical key")
  pcall(vim.api.nvim_buf_delete, buf, { force = true })
end)

t.test("snapshot storage and User event", function()
  statusline.reset()
  local events = {}
  local aug = vim.api.nvim_create_augroup("PicoLSPTestStatus", { clear = true })
  vim.api.nvim_create_autocmd("User", {
    group = aug,
    pattern = "PicoLSPBudget",
    callback = function(ev)
      events[#events + 1] = ev.data and ev.data.uri or nil
    end,
  })
  local uri = "file:///tmp/evt.p8"
  local snap = cart_snapshot(uri, "evt.p8")
  statusline.store_snapshot(snap)
  statusline.store_snapshot({ protocolVersion = 1, state = "removed", unit = snap.unit })
  vim.wait(50, function() return #events >= 2 end)
  t.ok(#events >= 2, "events fired")
  t.eq(events[1], uri)
  t.eq(statusline.snapshots[uri], nil)
  vim.api.nvim_del_augroup_by_id(aug)
end)
