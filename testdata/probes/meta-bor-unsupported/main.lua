printh("BEFORE")
local t = setmetatable({}, {__bor=function() return 78 end})
printh(t | 1)
