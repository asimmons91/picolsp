---@class Player
---@field hp number

---@alias Mode "idle"|"run"

---@generic T
---@param value T
---@return T
local function identity(value)
  return value
end
---@deprecated
local function old() end
local p = {hp = 1}
local function bump(amount)
  p.hp = p.hp + amount
end
local s = "text"
local n = 0x1.8
print(identity(p), old(), s, n)
---@enum State
---@field idle number
State = {idle = 0}
local cur = State.idle
---@type State
local typed
local v = typed.idle
?cur
::again::
goto again
