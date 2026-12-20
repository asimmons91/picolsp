---@meta

--- Play, stop, or release a sound effect on one channel or on all channels.
---@param n number SFX index 0..63, or -1 stop / -2 release command.
---@param channel? number Channel 0..3 or negative automatic/global selector.
---@param offset? number Starting note offset 0..31.
---@param length? number Number of notes to play.
function sfx(n, channel, offset, length) end

--- Start, fade, or stop music playback from a pattern index.
---@param n number Pattern index 0..63, or -1 to stop.
---@param fade_len? number Fade length in milliseconds.
---@param channel_mask? number Bitmask of channels reserved for music.
function music(n, fade_len, channel_mask) end
