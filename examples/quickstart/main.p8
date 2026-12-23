pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
#include lib.lua

---@type Player
local player = { x = 64, y = 64, speed = 2 }
local score = 0

function _update()
  score += 1
  player.x += player.speed
end

function _draw()
  cls()
  helper_draw(player)
  draw_message("score: " .. tostr(score), 4, 4)
end
