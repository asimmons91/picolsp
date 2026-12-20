pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
function _init()
 printh("CBINIT")
end
function _update()
 printh("CBUPDATE")
end
function _draw()
 printh("CBDRAW")
 stop()
end
