---@meta

--- Add, update, or remove a custom pause-menu item with an optional
--- callback.
---@param index number|nil Menu slot 1..5 with optional button mask bits, or nil.
---@param label? string Display label up to 16 characters.
---@param callback? function Function invoked when the item is selected.
function menuitem(index, label, callback) end
