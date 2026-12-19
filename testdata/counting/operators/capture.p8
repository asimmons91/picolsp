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
-- second tab
? "tab"
long = [[hello world]]
?1
? 1
? -1
?1+2
?1,2
x=?1
a=1; ::l:: ; b=2
b=1+-2
c=1*-2
d=-0x11+~0x11
e=2^-2

-- unary folding and binary sign context
a=-3
b=- 3
c=~1
d=~ 1
e=-0b11
f=~0b1
g=~-2
h=-~2
i=1+-2
j=1+- 2
k=x-2
l="x"-2
m=true-2
n=false~2
o=nil-2
p=f()-2
q=(1)-2
r=t[1]-2
s=t.x-2
u={1}-2
v=f"x"-2
w=f{}-2
y=... -2
aa=function() return 1 end-2
ab=function() return 1 end~2
ac=t.x
ad=t:m()
ae=t[1]

-- binary tilde after expression-ending tokens
ba=x~2
bb="x"~2
bc=true~2
bd=false~2
be=nil~2
bf=f()~2
bg=(1)~2
bh={1}~2
bi=t[1]~2
bj=...~2
bk=function() return 1 end~2
