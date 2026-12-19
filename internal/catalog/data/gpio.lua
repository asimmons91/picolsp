---@meta

--- Send or receive a byte or bit sequence over a GPIO, delay, host, or LED
--- channel.
---@param channel number GPIO/delay/host/LED channel number.
---@param address number Memory address for the transfer.
---@param length number Number of bytes; fractional eighths send partial bits.
function serial(channel, address, length) end
