---@meta

--- Read a map tile value, returning 0 when the coordinates are outside the
--- map.
---@param x number Tile x coordinate.
---@param y number Tile y coordinate.
---@return number Map byte at the tile.
function mget(x, y) end

--- Write a map tile value.
---@param x number Tile x coordinate.
---@param y number Tile y coordinate.
---@param val number Tile value to store.
function mset(x, y, val) end

--- Draw a section of the tile map at a screen position, optionally filtered
--- by sprite flags.
---@param tile_x number Starting map tile x.
---@param tile_y number Starting map tile y.
---@param sx? number Screen x offset.
---@param sy? number Screen y offset.
---@param tile_w? number Width in tiles.
---@param tile_h? number Height in tiles.
---@param layers? number Sprite-flag bitmask.
---@overload fun()
function map(tile_x, tile_y, sx, sy, tile_w, tile_h, layers) end

--- Draw a textured line sampled from map tiles, or configure tline
--- fractional precision with one argument.
---@param x0 number Start screen x.
---@param y0 number Start screen y.
---@param x1 number End screen x.
---@param y1 number End screen y.
---@param mx number Starting map sample x in tiles.
---@param my number Starting map sample y in tiles.
---@param mdx? number Sample x delta per pixel.
---@param mdy? number Sample y delta per pixel.
---@param layers? number Sprite-flag bitmask.
---@overload fun(precision: number)
function tline(x0, y0, x1, y1, mx, my, mdx, mdy, layers) end
