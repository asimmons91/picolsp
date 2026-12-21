local function out(name, ...)
  local n = select('#', ...)
  local s = name.." n="..n
  for i=1,n do
    local v = select(i, ...)
    s = s.." ["..i.."]"..type(v)..":"..tostr(v)
  end
  printh(s)
end
local mt = {}
mt.__add = function(a,b) return 42 end
mt.__sub = function(a,b) return 43 end
mt.__mul = function(a,b) return 44 end
mt.__div = function(a,b) return 45 end
mt.__mod = function(a,b) return 46 end
mt.__pow = function(a,b) return 47 end
mt.__unm = function(a) return 48 end
mt.__concat = function(a,b) return "cat" end
mt.__len = function(a) return 99 end
mt.__lt = function(a,b) return true end
mt.__le = function(a,b) return true end
local eqf = function(a,b) return true end
local t = setmetatable({x=1}, mt)
out("add", t+t)
out("sub", t-t)
out("mul", t*t)
out("div", t/t)
out("mod", t%t)
out("pow", t^t)
out("unm", -t)
out("concat", t.."x")
out("len", #t)
out("rawlen", rawlen(t))
out("getmt", getmetatable(t)==mt)
out("lt", t<t)
out("le", t<=t)
local a = setmetatable({}, {__eq=eqf})
local b = setmetatable({}, {__eq=eqf})
out("eq", a==b)
local ix = setmetatable({}, {__index=function(tb,k) return "ix:"..k end})
out("index_fn", ix.foo)
local ix2 = setmetatable({}, {__index={bar=7}})
out("index_tbl", ix2.bar)
local ni = setmetatable({}, {__newindex=function(tb,k,v) rawset(tb,"got",k..":"..v) end})
ni.foo = 3
out("newindex", rawget(ni,"got"))
local call = setmetatable({}, {__call=function(self,x) return x+1 end})
out("call", call(4))
local ops = {}
ops.__and = function(a,b) return 77 end
ops.__or = function(a,b) return 78 end
ops.__xor = function(a,b) return 79 end
ops.__shl = function(a,b) return 81 end
ops.__shr = function(a,b) return 82 end
ops.__lshr = function(a,b) return 83 end
ops.__rotl = function(a,b) return 84 end
ops.__rotr = function(a,b) return 85 end
local op = setmetatable({}, ops)
out("and", op&1)
out("or", op|1)
out("xor", op^^1)
out("shl", op<<1)
out("shr", op>>1)
out("lshr", op>>>1)
out("rotl", op<<>1)
out("rotr", op>><1)
