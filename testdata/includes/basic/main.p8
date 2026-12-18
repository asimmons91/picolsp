pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
-- counting fixture: comments, tabs, and an include
#include lib.lua

local total = add(1, 2)
if (total != 4) total = total + 1
total += 1
?"total="..total
-->8
-- second tab
function _draw()
  cls()
  print("hi", 8, 8, 7)
end
