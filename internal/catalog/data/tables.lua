---@meta

--- Append a value to a sequence table, or insert it at an optional index.
---@param tbl table Target sequence table.
---@param val any Value to add.
---@param index? number Insertion index; defaults to the end.
function add(tbl, val, index) end

--- Remove the first occurrence of a value from a sequence table, returning
--- it when found.
---@param tbl table Target sequence table.
---@param val any Value to remove.
---@return any Deleted value, or no value when absent.
function del(tbl, val) end

--- Remove and return the item at an index, or the last item when the index
--- is omitted.
---@param tbl table Target sequence table.
---@param i? number Index to remove; defaults to the last item.
---@return any Removed value.
function deli(tbl, i) end

--- Return the sequence length of a table, or count occurrences of a
--- specific value.
---@param tbl table Table to inspect.
---@param val? any Optional value to count.
---@return number Length or occurrence count.
function count(tbl, val) end

--- Create an iterator for values in a sequence table in index order.
---@param tbl table Sequence table to iterate.
---@return function Iterator usable in a generic for loop.
function all(tbl) end

--- Call a function once for every value in a sequence table.
---@param tbl table Sequence table to visit.
---@param func function Callback receiving each value.
function foreach(tbl, func) end

--- Create an iterator triple over every key/value pair in a table.
---@param tbl table Table to iterate.
---@return function Iterator function.
---@return table Table state.
---@return nil Initial control value.
function pairs(tbl) end
