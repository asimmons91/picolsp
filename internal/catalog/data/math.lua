---@meta

--- Return the larger of two numbers.
---@param x number First value.
---@param y number Second value.
---@return number Maximum value.
function max(x, y) end

--- Return the smaller of two numbers.
---@param x number First value.
---@param y number Second value.
---@return number Minimum value.
function min(x, y) end

--- Return the middle value among three numbers.
---@param x number First value.
---@param y number Second value.
---@param z number Third value.
---@return number Median value.
function mid(x, y, z) end

--- Round a number down to the nearest integer.
---@param x number Value to floor.
---@return number Floored value.
function flr(x) end

--- Round a number up to the nearest integer.
---@param x number Value to ceiling.
---@return number Ceiled value.
function ceil(x) end

--- Return the cosine of a turn-based angle where 1.0 is a full revolution.
---@param x number Angle in turns.
---@return number Cosine in the range -1..1.
function cos(x) end

--- Return the sine of a turn-based angle where 1.0 is a full revolution,
--- inverted for screen coordinates.
---@param x number Angle in turns.
---@return number Inverted sine in the range -1..1.
function sin(x) end

--- Convert an x/y offset pair into a turn-based screen-space angle.
---@param dx number Horizontal offset.
---@param dy number Vertical offset.
---@return number Angle in turns.
function atan2(dx, dy) end

--- Return the square root of a non-negative number.
---@param x number Value to root.
---@return number Square root.
function sqrt(x) end

--- Return the absolute value of a number.
---@param x number Input value.
---@return number Non-negative magnitude.
function abs(x) end

--- Return a random number below x, or a random element when x is a sequence
--- table.
---@param x number|table Upper bound or sequence table.
---@return any Random number or table element.
function rnd(x) end

--- Seed the random number generator used by rnd.
---@param x number Integer seed value.
function srand(x) end

--- Compute the bitwise AND of two 32-bit PICO-8 numbers.
---@param x number First operand.
---@param y number Second operand.
---@return number Bitwise result.
function band(x, y) end

--- Compute the bitwise OR of two 32-bit PICO-8 numbers.
---@param x number First operand.
---@param y number Second operand.
---@return number Bitwise result.
function bor(x, y) end

--- Compute the bitwise exclusive OR of two 32-bit PICO-8 numbers.
---@param x number First operand.
---@param y number Second operand.
---@return number Bitwise result.
function bxor(x, y) end

--- Compute the bitwise complement of a 32-bit PICO-8 number.
---@param x number Operand to invert.
---@return number Bitwise result.
function bnot(x) end

--- Shift a 32-bit PICO-8 number left by a bit count.
---@param x number Value to shift.
---@param n number Bit count.
---@return number Shifted value.
function shl(x, n) end

--- Arithmetic-shift a 32-bit PICO-8 number right by a bit count.
---@param x number Value to shift.
---@param n number Bit count.
---@return number Shifted value.
function shr(x, n) end

--- Logical-shift a 32-bit PICO-8 number right by a bit count.
---@param x number Value to shift.
---@param n number Bit count.
---@return number Shifted value.
function lshr(x, n) end

--- Rotate the bits of a 32-bit PICO-8 number left.
---@param x number Value to rotate.
---@param n number Bit count.
---@return number Rotated value.
function rotl(x, n) end

--- Rotate the bits of a 32-bit PICO-8 number right.
---@param x number Value to rotate.
---@param n number Bit count.
---@return number Rotated value.
function rotr(x, n) end
