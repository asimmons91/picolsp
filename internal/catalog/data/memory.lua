---@meta

--- Read one or more bytes from base RAM, returning the requested number of
--- results.
---@param addr number Base RAM byte address.
---@param n? number Number of bytes to read (maximum 8192).
---@return number Byte value; repeated n times when n is provided.
function peek(addr, n) end

--- Write one or more bytes sequentially into base RAM.
---@param addr number Base RAM byte address.
---@param val number First byte to write.
---@param ... number Additional bytes to write.
function poke(addr, val, ...) end

--- Read a 16-bit little-endian value from base RAM.
---@param addr number Base RAM byte address.
---@return number 16-bit value as a PICO-8 number.
function peek2(addr) end

--- Write a 16-bit little-endian value into base RAM.
---@param addr number Base RAM byte address.
---@param val number 16-bit value to write.
function poke2(addr, val) end

--- Read a 32-bit little-endian value from base RAM.
---@param addr number Base RAM byte address.
---@return number 32-bit value as a PICO-8 number.
function peek4(addr) end

--- Write a 32-bit little-endian value into base RAM.
---@param addr number Base RAM byte address.
---@param val number 32-bit value to write.
function poke4(addr, val) end

--- Copy a range of bytes between overlapping or distinct base-RAM
--- locations.
---@param dest_addr number Destination base RAM address.
---@param source_addr number Source base RAM address.
---@param len number Number of bytes to copy.
function memcpy(dest_addr, source_addr, len) end

--- Copy bytes from cartridge ROM or another local cartridge into base RAM.
---@param dest_addr number Destination base RAM address.
---@param source_addr number Source cartridge ROM address.
---@param len number Number of bytes to copy.
---@param filename? string Optional cartridge file to read.
function reload(dest_addr, source_addr, len, filename) end

--- Copy bytes from base RAM into cartridge ROM or into another cartridge
--- file.
---@param dest_addr number Destination cartridge ROM address.
---@param source_addr number Source base RAM address.
---@param len number Number of bytes to copy.
---@param filename? string Optional cartridge file to write.
function cstore(dest_addr, source_addr, len, filename) end

--- Fill a range of base RAM with one byte value.
---@param dest_addr number Destination base RAM address.
---@param val number Byte value to write.
---@param len number Number of bytes to fill.
function memset(dest_addr, val, len) end
