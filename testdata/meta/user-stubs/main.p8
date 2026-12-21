pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
---@type Player
local p = { hp = 10 }
local text = describe(p)
local badOp = text + 1
local missing = p.nope
local maxed = MAX_HP + 1
