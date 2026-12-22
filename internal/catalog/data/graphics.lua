---@meta

--- Set the rectangular clipping region applied to subsequent draw calls.
---@param x number Left edge in pixels.
---@param y number Top edge in pixels.
---@param w number Clip width in pixels.
---@param h number Clip height in pixels.
---@param clip_previous? boolean Intersect with the existing clip rectangle.
---@overload fun()
function clip(x, y, w, h, clip_previous) end

--- Set one screen pixel to the current draw colour or an explicit colour
--- index.
---@param x number X coordinate in pixels.
---@param y number Y coordinate in pixels.
---@param col? pico8.color Palette index; defaults to the current draw colour.
function pset(x, y, col) end

--- Read the palette index of a screen pixel, returning 0 when out of
--- bounds.
---@param x number X coordinate in pixels.
---@param y number Y coordinate in pixels.
---@return pico8.color Colour index at the pixel.
function pget(x, y) end

--- Read the palette index of a sprite-sheet pixel, returning 0 when out of
--- bounds.
---@param x number X coordinate in pixels.
---@param y number Y coordinate in pixels.
---@return pico8.color Colour index at the sprite-sheet pixel.
function sget(x, y) end

--- Set one sprite-sheet pixel to the current draw colour or an explicit
--- colour index.
---@param x number X coordinate in pixels.
---@param y number Y coordinate in pixels.
---@param col? pico8.color Palette index; defaults to the current draw colour.
function sset(x, y, col) end

--- Read one sprite flag or the full eight-flag bitfield for a sprite.
---@param n number Sprite index (0..255).
---@param f? number Flag index 0..7; omit to read all flags as a bitfield.
---@return number|boolean Flag bit when f is supplied, otherwise a bitfield number.
function fget(n, f) end

--- Set one sprite flag or replace the full eight-flag bitfield for a
--- sprite.
---@param n number Sprite index (0..255).
---@param f number Flag index 0..7 when setting a single flag.
---@param val number|boolean Flag boolean in the (n, f, val) form; numeric bitfield in the (n, val) form.
---@overload fun(n: number, val: number)
function fset(n, f, val) end

--- Draw text to the screen at an optional position and colour, returning
--- the rightmost x coordinate reached.
---@param str any Text or value to draw (non-strings are converted with tostr).
---@param x number X position when using positioned form.
---@param y number Y position when using positioned form.
---@param col? pico8.color Colour index.
---@return number Rightmost x position reached while drawing.
---@overload fun(str: any, col?: pico8.color): number
function print(str, x, y, col) end

--- Move the text cursor to a screen position and optionally set the draw
--- colour.
---@param x number X coordinate in pixels.
---@param y number Y coordinate in pixels.
---@param col? pico8.color Optional colour index.
function cursor(x, y, col) end

--- Set the current draw colour, or reset it to colour 6 when called with no
--- arguments.
---@param col? pico8.color Colour index 0..15.
function color(col) end

--- Clear the screen to a colour and reset the clipping rectangle.
---@param col? pico8.color Fill colour; defaults to 0.
function cls(col) end

--- Offset all subsequent drawing by a camera position, or reset the camera
--- with no arguments.
---@param x? number Horizontal camera offset.
---@param y? number Vertical camera offset.
function camera(x, y) end

--- Draw a circle outline centred at a point with a radius and optional
--- colour.
---@param x number Centre x.
---@param y number Centre y.
---@param r number Radius; negative values skip drawing.
---@param col? pico8.color Colour index.
function circ(x, y, r, col) end

--- Draw a filled circle centred at a point with a radius and optional
--- colour.
---@param x number Centre x.
---@param y number Centre y.
---@param r number Radius; negative values skip drawing.
---@param col? pico8.color Colour index.
function circfill(x, y, r, col) end

--- Draw an axis-aligned oval outline inside a bounding rectangle.
---@param x0 number Left x.
---@param y0 number Top y.
---@param x1 number Right x.
---@param y1 number Bottom y.
---@param col? pico8.color Colour index.
function oval(x0, y0, x1, y1, col) end

--- Draw a filled axis-aligned oval inside a bounding rectangle.
---@param x0 number Left x.
---@param y0 number Top y.
---@param x1 number Right x.
---@param y1 number Bottom y.
---@param col? pico8.color Colour index.
function ovalfill(x0, y0, x1, y1, col) end

--- Draw a line segment between two points, reusing the previous endpoint
--- when omitted.
---@param x0 number Start x.
---@param y0 number Start y.
---@param x1? number End x.
---@param y1? number End y.
---@param col? pico8.color Colour index.
---@overload fun()
function line(x0, y0, x1, y1, col) end

--- Draw a rectangle outline from two opposite corners.
---@param x0 number Left x.
---@param y0 number Top y.
---@param x1 number Right x.
---@param y1 number Bottom y.
---@param col? pico8.color Colour index.
function rect(x0, y0, x1, y1, col) end

--- Draw a filled rectangle from two opposite corners.
---@param x0 number Left x.
---@param y0 number Top y.
---@param x1 number Right x.
---@param y1 number Bottom y.
---@param col? pico8.color Colour index.
function rectfill(x0, y0, x1, y1, col) end

--- Draw a rounded rectangle outline with a corner radius.
---@param x number Left x.
---@param y number Top y.
---@param w number Width in pixels.
---@param h number Height in pixels.
---@param r number Corner radius.
---@param col? pico8.color Colour index.
function rrect(x, y, w, h, r, col) end

--- Draw a filled rounded rectangle with a corner radius.
---@param x number Left x.
---@param y number Top y.
---@param w number Width in pixels.
---@param h number Height in pixels.
---@param r number Corner radius.
---@param col? pico8.color Colour index.
function rrectfill(x, y, w, h, r, col) end

--- Change a draw, display, or secondary palette mapping, or reset palettes
--- with no arguments.
---@param c0 pico8.color Source palette index.
---@param c1 pico8.color Destination palette index.
---@param p? number Palette selector 0..2.
---@overload fun()
---@overload fun(p: number)
---@overload fun(tbl: table, p?: number)
function pal(c0, c1, p) end

--- Set sprite and map colour transparency, or reset transparency with no
--- arguments.
---@param c number Colour index or 16-bit transparency bitfield.
---@param t? boolean Transparency state for colour c.
---@overload fun()
function palt(c, t) end

--- Draw one or more sprites from the sprite sheet at a screen position.
---@param n number Sprite index 0..255.
---@param x number Destination x.
---@param y number Destination y.
---@param w? number Width in sprites.
---@param h? number Height in sprites.
---@param flip_x? boolean Flip horizontally.
---@param flip_y? boolean Flip vertically.
function spr(n, x, y, w, h, flip_x, flip_y) end

--- Draw a stretched rectangle of the sprite sheet onto a destination
--- rectangle.
---@param sx number Source x.
---@param sy number Source y.
---@param sw number Source width.
---@param sh number Source height.
---@param dx number Destination x.
---@param dy number Destination y.
---@param dw? number Destination width.
---@param dh? number Destination height.
---@param flip_x? boolean Flip horizontally.
---@param flip_y? boolean Flip vertically.
function sspr(sx, sy, sw, sh, dx, dy, dw, dh, flip_x, flip_y) end

--- Set the 4x4 fill pattern bitfield and its mode flags, or clear it with
--- 0.
---@param p number 16-bit pattern plus optional mode bits.
function fillp(p) end
