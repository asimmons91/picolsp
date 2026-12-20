---@meta

--- Convert a value to its string representation, optionally using raw hex
--- or integer format flags.
---@param val? any Value to convert; omitted or nil has special string forms.
---@param format_flags? number Bitfield: 0x1 raw hex, 0x2 signed integer shifted format.
---@return string Formatted string.
function tostr(val, format_flags) end

--- Convert a string or number to a number using optional base and failure
--- flags.
---@param val any Value to convert.
---@param format_flags? number Bitfield: 0x1 unsigned hex, 0x2 signed 32-bit shift, 0x4 return 0 on failure.
---@return number|nil Converted number, or nil when conversion fails without flag 0x4.
function tonum(val, format_flags) end

--- Build a string from one or more character code values.
---@param val number First character code 0..255.
---@param ... number Additional character codes.
---@return string Concatenated characters.
function chr(val, ...) end

--- Return one or more character codes from a string starting at an optional
--- index, or nil when the index is out of range.
---@param str string Source string (non-string values are coerced via tostr).
---@param index? number 1-based character index.
---@param num_results? number Number of results to return.
---@return number|nil Character code; repeated num_results times when requested, or nil out of range.
function ord(str, index, num_results) end

--- Extract a substring between two include positions, or one character when
--- the end argument is non-numeric.
---@param str string Source string.
---@param pos0 number Start position; negative counts from the end.
---@param pos1? number|boolean Inclusive end position, or a non-number for a single character.
---@return string Extracted substring.
function sub(str, pos0, pos1) end

--- Split a string on a separator, group size, or the default comma and
--- optionally convert numeric tokens.
---@param str string String to split.
---@param separator? string|number Delimiter string, group width number, or comma by default.
---@param convert_numbers? boolean Convert numeric tokens to numbers; defaults to true.
---@return table Sequence table of parts.
function split(str, separator, convert_numbers) end

--- Return the PICO-8 type name of a value as a lowercase string.
---@param val any Value to inspect.
---@return string One of nil, boolean, number, string, table, function, or thread.
function type(val) end
