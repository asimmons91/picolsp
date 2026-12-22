---@meta

--- Load a cartridge file or run a BBS cartridge id, replacing the current
--- program.
---@param filename string Cartridge path or #-prefixed BBS id.
---@param breadcrumb? string Pause-menu label for returning to the current cart.
---@param param_str? string Parameter string exposed through stat(6).
function load(filename, breadcrumb, param_str) end

--- Write the current cartridge to a file in the PICO-8 filesystem.
---@param filename string Destination cartridge filename.
function save(filename) end

--- Reveal the active cartridge directory in the system file manager.
function folder() end

--- List cartridges and folders in a PICO-8 directory, or return them as a
--- table when called from a running cart.
---@param directory? string Directory path to list; defaults to the current directory.
---@return table|nil Directory entries as strings, or nil when unavailable.
function ls(directory) end

--- Restart the current cartridge from the beginning, optionally passing a
--- parameter string.
---@param param_str? string Parameter string exposed through stat(6).
function run(param_str) end

--- Stop the running cartridge and optionally display a message on the
--- console.
---@param message? string Message shown after stopping.
function stop(message) end

--- Resume execution after the cartridge was paused or stopped.
function resume() end

--- Stop the program with an error when a condition is false, returning the
--- supplied arguments on success.
---@param condition any Value that must be truthy.
---@param message? any Error value printed when the condition fails.
---@return any Truthy condition and optional message passed through.
function assert(condition, message) end

--- Reboot the PICO-8 machine, clearing the current program and returning to
--- boot.
function reboot() end

--- Restore reset-sensitive RAM and draw-state registers to their boot
--- values.
function reset() end

--- Print a cart summary with code tokens, characters, and compressed size.
function info() end

--- Present the back buffer and wait for the next frame in a custom main
--- loop.
function flip() end

--- Write text to the host console or to a host file for debugging.
---@param str any Text or value to output (non-strings are converted with tostr).
---@param filename? string Host file to append to, or @clip for the clipboard.
---@param overwrite? boolean Overwrite the file instead of appending.
---@param save_to_desktop? boolean Store the file on the desktop instead of the current path.
function printh(str, filename, overwrite, save_to_desktop) end

--- Return the number of seconds elapsed since the cartridge started.
---@return number Elapsed cart time in seconds.
function time() end

--- Short alias for time() returning seconds elapsed since cartridge
--- startup.
---@return number Elapsed cart time in seconds.
function t() end

--- Read a system status value selected by a documented numeric code.
---@param x pico8.stat Status code to query.
---@return number|boolean|string|nil Value for the requested status code.
function stat(x) end

--- Invoke a host or system action identified by a command string.
---@param cmd_str pico8.extcmd Command name such as pause, reset, screen, or video.
---@param p1? number|string Optional first command parameter (number or string depending on the command).
---@param p2? number|string Optional second command parameter (number or string depending on the command).
function extcmd(cmd_str, p1, p2) end
