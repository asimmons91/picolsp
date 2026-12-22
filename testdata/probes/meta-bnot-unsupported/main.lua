printh("BEFORE")
local t = setmetatable({}, {__bnot=function() return 80 end})
printh(~t)
