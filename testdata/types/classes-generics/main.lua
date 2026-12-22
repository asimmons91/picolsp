---@class Base
---@field id number
---@class Child : Base
---@field name string
---@field tags? string[]

---@type Child
local child = { id = 1, name = "a" }

---@type Child
local incomplete = { id = 2 }

local badField = child.missing
local badOp = child.name + 1

---@generic T: number
---@param x T
---@return T
local function ident(x) return x end
local ok = ident(2)
local badGeneric = ident("no")

---@class Box<T>
---@field value T
---@type Box<number>
local box = { value = 3 }
local unboxed = box.value + 4
local badGenericField = box.value + "!"
