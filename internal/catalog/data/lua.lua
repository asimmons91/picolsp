---@meta

--- Attach a metatable to a table and return that table.
---@param tbl table Target table.
---@param m table Metatable to attach.
---@return table The target table.
function setmetatable(tbl, m) end

--- Return the metatable attached to a value, or nil when none exists.
---@param tbl any Value whose metatable is queried.
---@return table|nil Metatable or nil.
function getmetatable(tbl) end

--- Set a table entry without invoking metamethods and return the table.
---@param tbl table Target table.
---@param key any Key to store.
---@param value any Value to store.
---@return table The target table.
function rawset(tbl, key, value) end

--- Read a table entry without invoking metamethods.
---@param tbl table Target table.
---@param key any Key to read.
---@return any Stored value or nil.
function rawget(tbl, key) end

--- Compare two values for raw equality without invoking metamethods.
---@param tbl1 any First value.
---@param tbl2 any Second value.
---@return boolean Whether the values are equal.
function rawequal(tbl1, tbl2) end

--- Return the length of a table or string without invoking metamethods.
---@param tbl any Table or string.
---@return number Raw length.
function rawlen(tbl) end

--- Create a new coroutine from a function.
---@param f function Function to run inside the coroutine.
---@return thread New coroutine object.
function cocreate(f) end

--- Start or continue a coroutine, returning success plus yielded or
--- returned values, or an error message.
---@param c thread Coroutine to resume.
---@param ... any Arguments passed into the coroutine.
---@return boolean True on success, false on error.
---@return any Yielded or returned values, or an error string on failure.
function coresume(c, ...) end

--- Return the current status of a coroutine as running, suspended, or dead.
---@param c thread Coroutine to inspect.
---@return string Coroutine status string.
function costatus(c) end

--- Suspend the current coroutine and pass control plus any yielded values to
--- its resumer.
---@param ... any Values yielded to the resumer.
---@return any Values passed back in when the coroutine is resumed.
function yield(...) end

--- Return the number of extra arguments, or all arguments after a starting
--- index.
---@param index number|string Starting index, or # to count arguments.
---@param ... any Argument list.
---@return any Count when # is given, otherwise the selected arguments.
function select(index, ...) end
