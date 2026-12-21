printh("BEFORE")
local t = setmetatable({}, {__bxor=function() return 79 end})
printh(t ^^ 1)
