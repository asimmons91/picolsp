---@meta

--- Open the persistent 256-byte cartridge data slot for an identifier.
---@param id string Up to 64 legal lowercase letters, digits, and underscores.
---@return boolean True when existing persistent data was loaded.
function cartdata(id) end

--- Read one of the 64 persistent numeric slots opened by cartdata.
---@param index number Slot index 0..63.
---@return number Stored value.
function dget(index) end

--- Write one of the 64 persistent numeric slots opened by cartdata.
---@param index number Slot index 0..63.
---@param value number Value to store.
function dset(index, value) end
