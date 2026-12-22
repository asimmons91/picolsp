local mt = {
  __add = function(a, b) return 42 end,
  __index = { foo = "hi" },
  __len = function() return 7 end,
  __call = function(self, x) return x + 1 end,
}
local t = setmetatable({ x = 1 }, mt)
local sum = t + 1
local foo = t.foo
local len = #t
local called = t(2)
local missing = t.anything

local empty = setmetatable({}, {})
local badOp = empty + 1

local dyn = setmetatable({}, getmetatable(t))
local dsum = dyn + 1
local dmember = dyn.nope + 1
