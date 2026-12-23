local function add(a, b)
  if (a + b) > 0 then
    return a + b
  elseif (a + b) < 0 then
    return -(a + b)
  else
    return 0
  end
end
local t = {x = 1, y = function() return 2 end}
?add(t.x, -1)
