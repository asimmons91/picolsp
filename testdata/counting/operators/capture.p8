pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
-- counting fixture: comments, whitespace, literals, operators, shorthands
local total = add(1, 2) -- locals/variables and comments
if (total != 4) total += 1
? "total="..total
x = @0x4300 + %0x4300 + $0x4300
y = 0b1010.1 + 0x11.4000 + .5 + 1.
z = -3 + ~1 + - 4 + ~ 5
a=1&2|3~4^^5<<1>>1>>>1<<>1>><1\2
// c++ style comment
function f(a,b,...)
  return a+b,...
end
t={1,2,x=3,[a]=4}
while (false) do a+=1 end
a+=1; a-=2; a*=3; a/=4; a%=5; a\=6; a^=7; a..="x"; a&=1; a|=2; a^^=3; a<<=1; a>>=1; a>>>=1; a<<>=1; a>><=1
if (true) ?"yes"
--[[ long
comment ]]
local p,q = 1,2
-->8
? "tab"
