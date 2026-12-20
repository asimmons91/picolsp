---@meta

--- PICO-8 palette colour index from 0 to 15.
---@alias pico8.color 0|1|2|3|4|5|6|7|8|9|10|11|12|13|14|15

--- Controller button id used by btn and btnp.
---@alias pico8.button 0|1|2|3|4|5

--- Numeric system status code accepted by stat; documented code meanings are
--- listed in the catalog manifest notes and the PICO-8 manual.
---@alias pico8.stat 0|1|4|6|7|16|17|18|19|20|21|22|23|24|25|26|30|31|32|33|34|36|38|39|46|47|48|49|50|51|52|53|54|55|56|57|80|81|82|83|84|85|90|91|92|93|94|95|100|110|120|121

--- Host/system command string accepted by extcmd.
---@alias pico8.extcmd "pause"|"reset"|"go_back"|"label"|"screen"|"rec"|"rec_frames"|"video"|"audio_rec"|"audio_end"|"shutdown"|"folder"|"set_filename"|"set_title"

--- PICO-8 string value type; 0.2.7 provides no Lua string-library methods
--- or string table, so use the global string helpers such as sub, split,
--- tostr, and tonum.
---@class string
