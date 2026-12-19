local a, b = 1, 2
local function f(a, b, ...)
  return a + b, ...
end
function t.field(x)
  return x
end
function t:method(x)
  return x
end
t = {1, 2, name = 3, [a] = 4}
t[1] = f(1, 2)
call "string"
call {1, 2}
for i = 1, 10, 2 do
  a = i
end
for k, v in pairs(t) do
  a = k
end
repeat
  a = a - 1
until a == 0
do
  local z = 1
end
goto done
::done::
x = ...
function use_goto()
  goto done
  ::done::
end
a = 1
(f)()