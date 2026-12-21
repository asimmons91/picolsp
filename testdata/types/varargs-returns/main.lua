---@param ... number
local function sum(...) return ... end
local a = sum(1, 2, 3)

---@return number, string
local function pair() return 1, "a" end
local n, s = pair()

---@return number
local function missing() return end
---@return number
local function extra() return 1, "ignored" end
local ok = extra()
