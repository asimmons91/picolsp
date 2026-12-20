---@meta

--- User callback invoked once when a cartridge starts.
function _init() end

--- User callback invoked once per 30 fps update tick.
function _update() end

--- User callback invoked once per 60 fps update tick when defined instead
--- of _update.
function _update60() end

--- User callback invoked once per visible frame.
function _draw() end
