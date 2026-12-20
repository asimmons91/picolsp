local top = 1
local function outer(param)
  local shadow = 1
  for i = 1, 2 do
    local inner = param
    local shadow = inner
    -- completion blank line below
    
  end
  repeat
    local repeated = shadow
  until repeated
  return shadow
end
forward()
function forward()
  local nested = function() end
  local function child()
    return nested
  end
  return child()
end
local t = {lit = 1}
t.assigned = 2
function t:method(x)
  return self, x
end
