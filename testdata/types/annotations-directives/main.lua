local value = 1
---@diagnostic disable-next-line: assign-type-mismatch
value = "suppressed"

---@diagnostic disable: operator-type-mismatch
local bad = "x" + 1
---@diagnostic enable: operator-type-mismatch
local bad2 = "y" + 2

---@cast value string
local joined = value .. "!"
---@cast value number
---@cast value boolean
local flag = value

---@param x
local function malformed(x) end

---@enum Color
local Color = { red = 1, blue = 2 }
---@type Color
local color = 2
---@type Color
local invalidColor = 9

---@deprecated use new_fn
local function old_fn() end
old_fn()
