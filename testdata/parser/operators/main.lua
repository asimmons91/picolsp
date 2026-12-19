a = .5 + 1. + 0x11.4000 + 0x.8 + 0b1001.1 + 0b.1
b = -1 + ~1 + - 1 + ~ 1 + -0x11 + ~0x11
c = 1 & 2 | 3 ~ 4 ^^ 5
d = 1 << 2 >> 1 >>> 1 <<> 1 >>< 1 \ 2
e = 1 + 2 * 3 - 4 / 2 % 3 ^ 2
f = -2^2
g = 2^3^2
h = "a\"b" .. 'c\'d' .. [[long]]
i = [==[level]==]
if (true) then x = 1 elseif (false) then x = 2 else x = 3 end
if true do x = 1 end
if (true) do x = 1 end
p8scii = "a\*b\+c\-d\|e\#f\^g"
len = #t
cmp = a != b or a ~= b or a <= b or a >= b or a < b or a > b
tbl = {1,}