printh("BEFORE")
local t = setmetatable({}, {__band=function() return 77 end, __bor=function() return 78 end, __bxor=function() return 79 end, __bnot=function() return 80 end})
printh(t & 1)
