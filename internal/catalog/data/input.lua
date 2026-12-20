---@meta

--- Test controller buttons, returning a button-state bitfield when called
--- with no arguments.
---@param b? pico8.button|string Button id 0..5 or button glyph string.
---@param pl? number Player index 0..7.
---@return number|boolean Button bitfield with no arguments, otherwise whether the button is held.
function btn(b, pl) end

--- Test whether a controller button was newly pressed, including key-repeat
--- behaviour, returning a bitfield when called with no arguments.
---@param b? pico8.button|string Button id 0..5 or button glyph string.
---@param pl? number Player index 0..7.
---@return number|boolean Button bitfield with no arguments, otherwise true on the initial press and repeat pulses.
function btnp(b, pl) end
