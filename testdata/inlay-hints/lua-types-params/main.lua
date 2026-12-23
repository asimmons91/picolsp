---@type number
local annotated = 1
local x = 1
local y = "s"
for i = 1, 3 do end
---@param a number
---@param b? string
local function greet(a, b)
  return a
end
greet(x, y)
local function variadic(a, ...) end
variadic(1, 2, 3)
min(x, 2)
local t = {hp = 1}
t.hp = 2
local fn = function() end
---@overload fun(v: number): number
---@overload fun(v: string): string
local function overloaded(v) return v end
overloaded(1)
overloaded("s")
overloaded(true)
