-- #region outer
local function f(a)
  if a then
    local t = {
      a = 1,
      b = {
        c = 2,
      },
    }
  elseif a == nil then
    print("none")
  else
    repeat
      a = a - 1
    until a <= 0
  end
end
-- #endregion
-- #region unmatched
local tail = [[multi
line]]
-- #endregion
