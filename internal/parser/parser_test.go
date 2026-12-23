package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

func parseOK(t *testing.T, src string) *Tree {
	t.Helper()
	tree := Parse([]byte(src))
	if len(tree.Diagnostics) != 0 {
		t.Errorf("Parse(%q) diagnostics = %+v, want none", src, tree.Diagnostics)
	}
	return tree
}

func TestParseAcceptsPICO8Constructs(t *testing.T) {
	cases := []string{
		"",
		"a=1",
		"Foo=7\nprinth(Foo)",
		"a=1 A=2",
		"é=1\nπ=2\n♥=3\na\xffb=4",
		"a,b = 1,2\nlocal c,d = 3,4\nlocal e",
		"local function f(a,b,...) return a+b,... end",
		"function f(a,b) return a+b end",
		"function t:m(x) return x end",
		"function a.b.c:d() end",
		"x = nil\ny = true\nz = false",
		"if a then b=1 elseif c then b=2 else b=3 end",
		"if a do b=1 end",
		"if (true) then a=1 end",
		"if (true) do a=1 end",
		"if true do a=1 end",
		"if (true) a=1",
		"if (true) a=1 b=2",
		"if (true) a=1; b=2",
		"if (true) if (true) a=1",
		"if (false) x=1 else x=2",
		"if (false) x=1 else\nx=2",
		"x=false\na=0\nif x then if (true) a=1\nelse a=2 end",
		"a=1 if (true) a=2",
		"while (false) a=1",
		"while false do a=1 end",
		"while (false) do a=1 end",
		"while (false);",
		"if (true);",
		"while (false) ;",
		"for i=1,10,2 do a=i end",
		"for k,v in pairs(t) do a=k end",
		"repeat a=1 until a==1",
		"do a=1 end",
		"goto done\n::done::",
		"::top::\nif (false) goto top\n",
		"do goto done end\n::done::",
		"::x:: goto x",
		"function f(...) return ... end",
		"function f() return 1 end",
		"function f() return 1; end",
		"function f() return 1,2 end",
		"do return 1 end",
		"if true then return 1 end",
		"if (true) return 1",
		"while true do break end",
		"for i=1,2 do break end",
		"repeat break until true",
		"while (true) break",
		"do\n goto done\n local x=1\n ::done::\nend",
		"for i=1,3 do\n if i==1 then goto continue end\n local x=i\n ::continue::\nend",
		"do ::x:: end\n::x::",
		"f\"hi\"\nf{1,2}\nt:m(1,2)\nt[1]=2\nt:m\"x\"\nt:m{}",
		"a={}\nb={1,2}\nc={x=1,[y]=2;3}",
		"a=\".5\" b=0x11.4000 c=0b1001.1 d=.5 e=1. f=0x.8 g=0b.1 h=0x1. i=0b1.",
		"printh(0X11)\nprinth(0B1)\nprinth(0x11.)\nprinth(0b1001.)\nprinth(0x11.4000)",
		"a=1b=2",
		"a=0x11g=2",
		"printh(-0x11)\nprinth(~1)\nprinth(~ 3)\nprinth(- 3)",
		"a=1+-2\nb=1+- 2\nc=1*-2\nd=- -2\ne=~-2\nf=-~2\ng=2^-2\nh=-(2)\ni=-x\nj=f(1,-2)\nk=t[-1]\nl=-\"x\"",
		"a=1&2\nb=1|2\nc=1~2\nd=1^^2\ne=1<<2\nf=1>>2\ng=1>>>2\nh=1<<>2\ni=1>><2\nj=1\\2",
		"a=@1\nb=%1\nc=$1\nd=5%2\ne=3~5\nf=3^^5",
		"a+=1\nb-=1\nc*=1\nd/=1\ne%=1\nf\\=1\ng^=1\nh..=\"x\"\ni&=1\nj|=1\nk^^=1\nl<<=1\nm>>=1\nn>>>=1\no<<>=1\np>><=1",
		"a=1\na +=\n2\na\n+=2",
		"a=1 -- hi\nb=1 // cxx\nc=1 --[[ long ]]\nd=1 --[==[ long ]==]",
		"?1\n?1+2\n?\"hi\"\n?(1+2)\n?\n?1 -- hi\n?1\n?2",
		"?1,2",
		"a=1 b=2 ?a,b",
		"x=?1",
		"local x=?1",
		"x=?1+2",
		"x=1+?2",
		"x=?1,2",
		"x=?",
		"if (true) a=1 else ?2",
		"if (true\n) then a=1 end",
		"if (true and\nfalse) then a=1 end",
		"while (false\n) do a=1 end",
		"f()+=1",
		"(a)+=1",
		"x=(1)[1]",
		"x=(function() end)()",
		"printh(\"\\255\")",
		"if (true) ?1",
		"if (true) ?",
		"if (true) a=1 ?2",
		"? -- comment\n",
		"while (false) ?1",
		"a=1 ?2",
		"printh(\"a\\\"b\")\nprinth('a\\'b')\nprinth(\"a\\\\b\")\nprinth(\"a\\z \\n b\")\nprinth(\"a\\x41b\")\nprinth(\"a\\65b\")\nprinth(\"a\\*b\")\nprinth(\"a\\014b\")",
		"printh([==[hi]==])",
		"a=1\n-->8\nb=2",
		"a=1;b=2;",
		"local a,b\nlocal a,b=1,2",
		"local",
		"local a,",
		"local a, -- c",
		"x=...",
		"x=... -2",
		"function f(...) local function g(...) return ... end return ... end",
		"if (true) and false a=1",
		"if ((true) and false) a=1",
		"if (true) and t[1] a=1",
		"if (true) and f\"x\" a=1",
		"while (false) and false a=1",
		"if (false) else a=1",
		"if (true) else",
		"if (false) ; else a=1",
		"do if (true) end",
		"do while (false) end",
		"a=1\n(f)()",
		"a=1 (f)()",
		"x={}\n(f)()",
		"if (true) a=1\n(f)()",
		"function f() goto done\n ::done::\nend",
		"function f()\n ::L::\n goto L\nend",
		"local function f() goto done\n ::done::\nend",
		"local f = function() goto done\n ::done::\nend",
		"function t:m() goto done\n ::done::\nend",
		"if (false) a=1 elseif true then a=2",
		"if (false) elseif true do a=2",
		"if (false) a=1 elseif false then a=2 elseif true then a=3 else a=4",
		"if (false) a=1 --[[c\n]] printh(\"INSIDE\")\nprinth(\"AFTER\")",
		"if (true) s=[[x\ny]]",
		"function f() if (true) return 1\nx=1 end",
		"??1",
		"?1,?2",
		"?1 + ?2",
		"x=??1",
		"if (true) ??1",
		"a = 1\na.",
		"a = 1\na.b.",
		"a = {}\na[1].",
		"function f() return {} end\nf().",
		"a = 1\n(a).",
		"a = 1\na,",
		"a = 1\na,b,",
		"a = {x=1}\na.b,c,",
		"a = {}\na[1],b,",
		"x=#t",
		"x = #t + 1",
		"if #t > 0 then x=1 end",
		"if a != b then x=1 end",
		"if a ~= b then x=1 end",
		"if a == b then x=1 end",
		"x = a < b and a <= b or a > b and a >= b",
		"x={1,}",
		"x={1;}",
		"x={a=1,}",
		"x={a=1;}",
		"if (true) a=1\rb=2",
		"a = 1\nb = 1\na,b.",
		"a = 1\nb = 1\na,b.c.",
		"a = {}\nb = {}\na[1],b.",
		"a = 1\nb = 1\na,b().",
		"a = 1\nb = 1\na,(b).",
		"repeat if (true) goto L local x=1 ::L::\nuntil true",
		"? ?1",
	}
	for _, src := range cases {
		tree := parseOK(t, src)
		if tree.Root == nil || tree.Root.Kind != NodeChunk || tree.Root.Span.Start != 0 || tree.Root.Span.End != len(src) {
			t.Errorf("Parse(%q) root = %+v, want Chunk span [0,%d)", src, tree.Root, len(src))
		}
		var join []byte
		for _, tok := range tree.Tokens {
			join = append(join, tok.Text...)
		}
		if string(join) != src {
			t.Errorf("Parse(%q) token stream not lossless: %q", src, join)
		}
		checkTokenMembership(t, tree)
	}
}

func checkTokenMembership(t *testing.T, tree *Tree) {
	t.Helper()
	seen := make([]int, len(tree.Tokens))
	var visit func(*Node)
	visit = func(n *Node) {
		if n == nil {
			return
		}
		for _, part := range n.Parts {
			if part.Node != nil {
				visit(part.Node)
				continue
			}
			if part.Token < 0 || part.Token >= len(seen) {
				t.Fatalf("node %s has invalid token index %d", n.Kind, part.Token)
			}
			seen[part.Token]++
		}
	}
	visit(tree.Root)
	for i, tok := range tree.Tokens {
		if tok.Kind.IsTrivia() {
			continue
		}
		if seen[i] != 1 {
			t.Fatalf("significant token %d (%q at %d..%d) appears %d times in CST parts", i, tok.Text, tok.Span.Start, tok.Span.End, seen[i])
		}
	}
}

func TestParseRejectsPICO8Errors(t *testing.T) {
	cases := []string{
		"IF true THEN printh(\"KW\") END",
		"return",
		"return 1",
		"break",
		"break\na=1",
		"function f() break end",
		"while false do function f() break end end",
		"function f() return 1 a=2 end",
		"function f() return 1\na=2 end",
		"function f() return 1;; end",
		"return 1\na=2",
		"LOCAL x=3",
		"printh(1e-1)",
		"printh(1e2)",
		"printh(~1e4)",
		"a=0x11b=2",
		"if true a=1",
		"if (true)\na=1",
		"if (true) a=1\nelse a=2",
		"while false a=1",
		"while (false)\na=1",
		"if (true) end",
		"?1;?2",
		"?1 ?2",
		"?1 a=1",
		"?1 x=2",
		"f(?1)",
		"do ?1 end",
		"do ? end\n",
		"for i=1,1 do ?i end",
		"1=2",
		"(a)=1",
		"f()=1",
		"a.b()=1",
		"a, 1 = 1, 2",
		"a, f() = 1, 2",
		"1+=2",
		"\"x\"+=1",
		"true+=1",
		"a=1[2]",
		"a=1(2)",
		"a=\"x\"()",
		"a={}()",
		"a=true.x",
		"a=nil()",
		"a=\"x\"[1]",
		"a=1:m()",
		"a={}.x",
		"a=...()",
		"a=function() end()",
		"a=1\"x\"",
		"if (true\n) a=1",
		"if (\ntrue) a=1",
		"while (false\n) a=1",
		"if (true) a=\n1",
		"if (true) a=1+\n2",
		"if (true) printh(\n\"x\")",
		"?1 +\n2",
		"?1\n+2",
		"?(1 +\n2)",
		"?f(1,\n2)",
		"if (true) a=1\n+2",
		"while (false) a=1\n+2",
		"if (true) f(1,\n2)",
		"if (true) f(1)\n(2)",
		"printh(\"\\256\")",
		"printh(\"\\999\")",
		"a=[=x",
		"if (true):",
		"while (false):",
		"x=1E2",
		"::x:: ::x::",
		"do\n goto skip\n local x=1\n ::skip::\n printh(\"X\")\nend",
		"function f() return ?1 end",
		"?1,2 y=3",
		"x=?1 y=2",
		"t={?1}",
		"printh(\"a\\qb\")",
		"printh(\"a\\u{41}b\")",
		"printh(0x?)",
		"printh(0x.)",
		"printh(0x)",
		"printh(0b)",
		"printh(0b2)",
		"printh(1..2)",
		"a=\"abc",
		"a=[[abc",
		"--[[abc",
		"if (true) printh(\"x\"",
		"garbage +=",
		"goto nowhere\nprinth(\"X\")",
		"goto skip\nlocal x=1\n::skip::\nprinth(\"X\")",
		"do goto skip end\nlocal x=1\n::skip::\n",
		"function f() return ... end",
		"function f() local x=... end",
		"local f=function() return ... end",
		"function f(...) return function() return ... end end",
		"local f = function() goto outer end\n::outer::",
		"::outer:: function f() goto outer end",
		"function f() goto missing end",
		"repeat\n goto L\n local x=1\n ::L::\nuntil true",
		"repeat goto L local x=1 ::L:: until true",
		"repeat\n if (true) goto L\n local x=1\n ::L::\nuntil true",
		"for i=1,2 do a=1",
		"for k in pairs(t) do a=k",
		"for i=1,2,3,4 do end",
		"if (true) and (false) a=1",
		"while (false) and (true) a=1",
		"if (1) + (1) a=1",
		"if (true) and f() printh(\"B\")",
		"if (true) and function() end printh(\"B\")",
		"if (true) and (1)+1 a=1",
		"if (true) and {} (f)()",
		"if (true) (f)()",
		"if (true) and false (f)()",
		"do if (true)\nend",
		"do while (false)\nend",
		"if (true) else a=1 end",
		"if (true) else a=1 else b=2",
		"while (false) else a=1",
		"?1,",
		"?1,2,",
		"?1, -- c",
		"x=?1,",
		"x=?1,\n+2",
		"local a, = 1",
		"do local a, end",
		"if (true) f(1\n)",
		"if (true) a=(1\n)",
		"if (true) a=b[1\n]",
		"if (true) t={1\n}",
		"if (true) a=b.\nc",
		"if (true) a=b:\nc()",
		"if (true) local\na",
		"if (true) local",
		"if (true) local a,",
		"if (true) goto\nfoo\n::foo::",
		"if (true) ::\nfoo::",
		"if (true) function\nf() end",
		"if (true) local\nfunction f() end",
		"if (true) for i=1,1 do a=1\nb=2 end",
		"if (true) x=1 do a=2\nb=3 end",
		"if (true) function f() a=1\nb=2 end",
		"if (true) local function f() a=1\nb=2 end",
		"if (true) repeat a=1\nb=2 until true",
		"if (true) x=1 if true then a=2\nb=3 end",
		"if (true) f(function() a=1\nb=2 end)",
		"while (true) x=1 for i=1,1 do a=1\nb=2 end",
		"if (true) return 1,\nb=2",
		"if (true) ?1 --[[c\n]] ?2",
		"?1;?2",
		"?1 a=1",
		"?1 x=2",
		"?1,2,",
		"do ?1 end",
		"goto 1",
		"::1::",
		"::x:",
		"a=1,",
		"if (true) a=1; do a=2\nend",
		"if (true) a=1 if true then a=2\nend",
		"if (true) a=1 while false do a=2\nend",
		"if (true) a=function()\nend",
		"if (true) ::L\n::",
		"if (false) a=1 elseif true a=2",
		"if false then a=1 elseif true a=2 end",
		"if (true) a,\nb=2",
		"if (true) a,b\nc=2",
		"do ?1, end",
		"x=a.",
		"local x=a.",
		"a+=b.",
		"x=1+a.",
		"a,b=c.",
		"local a,b=a.",
		"repeat a=1 until a.",
		"if (true) repeat a=1 until\nb=2",
		"while (false) repeat a=1 until\nb=2",
		"x=a[1 2]",
		"x=(1 2)",
		"x=a. 2",
		"x=a: 2",
		"x=a:m 2",
		"a= =1",
		"a=)",
		"a=,",
		"local a = =1",
		"a+=)",
		"goto 1 foo",
		"::1 a:: ::a::",
		"for i=1 do end",
		"for k,v pairs(t) do a=k end",
		"for k in do end",
		"function f(a,) end",
		"t={[1 2}",
		"if (true --[[c\n]]) a=1",
		"if (true) --[[c\n]] a=1",
		"if ([[x\ny]]) a=1",
		"if --[[c\n]] (true) a=1",
		"while (false --[[c\n]]) a=1",
		"if (\"a\\\nb\") a=1",
		"repeat if (true) goto L local x=1 ::L:: until true",
		"repeat while (false) goto L local x=1 ::L:: until true",
		"repeat if (false) a=1 else goto L local x=1 ::L:: until true",
		"a,b",
		"while true do local f=function() break end end",
		"a=+1",
		"a=*1",
		"a=1++2",
		"a=[=x",
		"0x",
		"\"abc",
		"0x=1",
		"local \x00",
		"goto \x00",
		"function \x00() end",
		"local 0x",
		"for 0x do end",
		"::0x::",
		"goto 0x",
		"for k in pairs(t) a=k end",
		"for k, in pairs(t) do end",
		"::x:\n::x::",
		"::x::\n::x:",
		"goto x\n::x:",
		"goto 1 ::L::\ngoto L",
		"goto L\nlocal function (x) end\n::L::",
		"function f\nend",
		"local function f\nend",
		"x = function\nend",
		"x=a[1,2]",
		"x=(1,2)",
		"x=a[1 2 + 3]",
		"x=a. (2)",
		"a=[=b=2",
		"a=!b=2",
		"function f() a=0x",
		"if true then a=\"abc",
		"do a=0x",
		"a=true.x",
		"a=1:m()",
		"a=\"x\"[1]",
		"if (true) a=)",
		"if (true) a=]",
		"if (true) a=,",
		"if (true) a=then",
		"until true",
		"end true",
		"1 until true",
		"do until true end",
		"do 1 until true end",
		"::x y::",
		"::a b::\nc=1",
		"[=x",
		"\x00x",
		"!x",
		"a=[=+1",
		"a=! - b=2",
		"function f(0x, a) end",
		"x=function 0x() end",
		"x=function 0x",
		"t={x=1, a.} y=1",
		"f(a.) y=1",
		"a:m y=1",
		"f(a[1 2, 3)",
		"f(1, a[2 3, 4)",
		"x=(1 2, y=3)",
		"if (true)",
		"while (false)",
		"if (true) t={a\n=1}",
		"0x11b=2",
		"x=a[, end",
		"x=a. (f[1]) y=2",
		"x=a. {1} y=2",
		"t={[1 2] = 3}",
	}
	for _, src := range cases {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q) produced no diagnostics, want syntax error", src)
		}
		if tree.Root == nil || tree.Root.Span.End != len(src) {
			t.Errorf("Parse(%q) root span = %+v, want end %d", src, tree.Root, len(src))
		}
		seen := make(map[source.Span]bool)
		for _, d := range tree.Diagnostics {
			if seen[d.Span] {
				t.Errorf("Parse(%q): duplicate diagnostic span %+v: %+v", src, d.Span, tree.Diagnostics)
			}
			seen[d.Span] = true
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseCSTShapes(t *testing.T) {
	tree := Parse([]byte("a=1+2*3"))
	if len(tree.Diagnostics) != 0 {
		t.Fatal(tree.Diagnostics)
	}
	// Binary + is root expression; right side is 2*3.
	foundPrec := false
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeBinaryExpr && tree.NodeText(n) == "1+2*3" {
			foundPrec = true
			children := n.Children()
			if len(children) != 2 || children[1].Kind != NodeBinaryExpr || tree.NodeText(children[1]) != "2*3" {
				t.Errorf("precedence tree children = %+v", children)
			}
		}
		return true
	})
	if !foundPrec {
		t.Fatal("did not find top binary expression for 1+2*3")
	}

	tree = Parse([]byte("-2^2"))
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeUnaryExpr && tree.NodeText(n) == "-2^2" {
			ch := n.Children()
			if len(ch) != 1 || ch[0].Kind != NodeBinaryExpr || tree.NodeText(ch[0]) != "2^2" {
				t.Errorf("-2^2 parsed as %+v", ch)
			}
		}
		return true
	})

	tree = Parse([]byte("if (true) a+=1 ?2"))
	var gotIf, gotCompound, gotPrint bool
	tree.Walk(func(n *Node) bool {
		switch n.Kind {
		case NodeShorthandIfStmt:
			gotIf = true
		case NodeCompoundAssignStmt:
			gotCompound = true
		case NodePrintShorthandStmt:
			gotPrint = true
		}
		return true
	})
	if !gotIf || !gotCompound || !gotPrint {
		t.Fatalf("node kinds if=%v compound=%v print=%v", gotIf, gotCompound, gotPrint)
	}

	tree = Parse([]byte("x=false\nif x then if (true) a=1\nelse a=2 end"))
	if len(tree.Diagnostics) != 0 {
		t.Fatal(tree.Diagnostics)
	}
	var outerIf, innerShorthand bool
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeIfStmt && tree.NodeText(n) == "if x then if (true) a=1\nelse a=2 end" {
			outerIf = true
		}
		if n.Kind == NodeShorthandIfStmt && tree.NodeText(n) == "if (true) a=1" {
			innerShorthand = true
		}
		return true
	})
	if !outerIf || !innerShorthand {
		t.Fatalf("next-line else attachment: outerIf=%v innerShorthand=%v", outerIf, innerShorthand)
	}

	precCases := []struct {
		expr      string
		top       string
		leftText  string
		rightText string
	}{
		{"1+2*3", "+", "1", "2*3"},
		{"1*2+3", "+", "1*2", "3"},
		{"2^3^2", "^", "2", "3^2"},
		{"\"a\"..\"b\"..\"c\"", "..", "\"a\"", "\"b\"..\"c\""},
		{"1|2~3&4", "|", "1", "2~3&4"},
		{"1+2<<3", "<<", "1+2", "3"},
		{"1<<2 .. 3", "<<", "1", "2 .. 3"},
		{"1 .. 2+3", "..", "1", "2+3"},
		{"1|2==3", "==", "1|2", "3"},
		{"a==b and c", "and", "a==b", "c"},
		{"a or b and c", "or", "a", "b and c"},
		{"7&3~1", "~", "7&3", "1"},
		{"1&2<<3", "&", "1", "2<<3"},
		{"10-3-2", "-", "10-3", "2"},
		{"1/2/3", "/", "1/2", "3"},
		{"a==b==c", "==", "a==b", "c"},
		{"1|2|3", "|", "1|2", "3"},
	}
	for _, tc := range precCases {
		tree := Parse([]byte("x=" + tc.expr))
		if len(tree.Diagnostics) != 0 {
			t.Fatalf("Parse(x=%s) diagnostics: %+v", tc.expr, tree.Diagnostics)
		}
		var top *Node
		tree.Walk(func(n *Node) bool {
			if n.Kind == NodeBinaryExpr && tree.NodeText(n) == tc.expr {
				top = n
				return false
			}
			return true
		})
		if top == nil {
			t.Fatalf("Parse(x=%s): did not find top binary node", tc.expr)
		}
		ch := top.Children()
		if len(ch) != 2 {
			t.Fatalf("Parse(x=%s): binary children = %+v", tc.expr, ch)
		}
		op := ""
		for _, idx := range top.Tokens() {
			if t := tree.Token(idx); t.Kind == lexer.TokenOperator || t.Kind == lexer.TokenKeyword {
				op = t.Text
				break
			}
		}
		if op != tc.top || tree.NodeText(ch[0]) != tc.leftText || tree.NodeText(ch[1]) != tc.rightText {
			t.Errorf("Parse(x=%s): top op=%q left=%q right=%q, want op=%q left=%q right=%q",
				tc.expr, op, tree.NodeText(ch[0]), tree.NodeText(ch[1]), tc.top, tc.leftText, tc.rightText)
		}
	}
	// Unary precedence versus power/comparison.
	tree = Parse([]byte("x=not 1==2"))
	if len(tree.Diagnostics) != 0 {
		t.Fatal(tree.Diagnostics)
	}
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeBinaryExpr && tree.NodeText(n) == "not 1==2" {
			ch := n.Children()
			if len(ch) != 2 || ch[0].Kind != NodeUnaryExpr || tree.NodeText(ch[0]) != "not 1" {
				t.Errorf("not 1==2 parsed as %+v", ch)
			}
		}
		return true
	})
}

func TestParseHelpersAndErrorRegions(t *testing.T) {
	src := []byte("a=1\nif (true)\n")
	tree := Parse(src)
	if len(tree.Diagnostics) == 0 {
		t.Fatal("expected diagnostic for incomplete if")
	}
	// Narrowest node at 'a' is a NameExpr.
	n := tree.NarrowestNodeAt(0)
	if n == nil || n.Kind != NodeNameExpr {
		t.Fatalf("NarrowestNodeAt(0) = %+v, want NameExpr", n)
	}
	if !tree.InErrorRegion(len(src)) {
		t.Fatal("InErrorRegion(EOF) = false, want true for missing construct")
	}
	if tree.InErrorRegion(0) {
		t.Fatal("InErrorRegion(0) = true, want false")
	}
	empty := Parse(nil)
	if empty.Root == nil || empty.Root.Span.Start != 0 || empty.Root.Span.End != 0 {
		t.Fatalf("empty root = %+v", empty.Root)
	}
	for _, src := range []string{"a=\"abc", "a=0x", "a=\"bad\\q\""} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) == 0 {
			t.Fatalf("Parse(%q): expected diagnostic", src)
		}
		off := strings.IndexByte(src, '"')
		if off < 0 {
			off = strings.IndexByte(src, '0')
		}
		if off >= 0 && !tree.InErrorRegion(off) {
			t.Errorf("Parse(%q): InErrorRegion(%d) = false, want true", src, off)
		}
	}
}

func TestParseRecoveryProgress(t *testing.T) {
	inputs := []string{
		")))",
		"local = = =",
		"if then else end",
		"function f(",
		"a={1,2",
		"a=1 +",
		"\"unterminated",
		"for = do end",
		"repeat until",
		"a=1 @ 2\nb=3",
		strings.Repeat("if (true) ", 50),
	}
	for _, src := range inputs {
		tree := Parse([]byte(src))
		if tree.Root == nil || tree.Root.Span.Start != 0 || tree.Root.Span.End != len(src) {
			t.Errorf("Parse(%q) bad root span %+v", src, tree.Root)
		}
		if len(tree.Tokens) == 0 && len(src) > 0 {
			t.Errorf("Parse(%q) no tokens", src)
		}
		// Tokens still cover bytes exactly.
		var got []byte
		for _, tok := range tree.Tokens {
			got = append(got, tok.Text...)
		}
		if string(got) != src {
			t.Errorf("Parse(%q) lossless violated", src)
		}
	}
	for _, src := range []string{"a={1 2}", "f(1 2)", "1=2", "a=1[2]", "?1\n+2", "if (true) a=1+\nb=2"} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
	}
	// Invalid statement recovery must not swallow the next line's statement.
	tree := Parse([]byte("1\na=2"))
	if len(tree.Diagnostics) == 0 {
		t.Fatal("Parse(1\na=2): expected diagnostic for invalid statement")
	}
	foundAssign := false
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeAssignStmt && tree.NodeText(n) == "a=2" {
			foundAssign = true
		}
		return true
	})
	if !foundAssign {
		t.Errorf("Parse(1\na=2): next-line assignment was not recovered into a separate AssignStmt")
	}
}

func TestParserLexicalDiagnosticNotDuplicated(t *testing.T) {
	tree := Parse([]byte("a=\x00"))
	if len(tree.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want exactly one", tree.Diagnostics)
	}
	if tree.Diagnostics[0].Code != "syntax-error" {
		t.Fatalf("code = %q", tree.Diagnostics[0].Code)
	}
}

func TestParseRecoveryPreservesNextLine(t *testing.T) {
	cases := []struct {
		src      string
		nextText string
	}{
		{"if (true) a=\nb=2", "b=2"},
		{"if (true) a=1+\nb=2", "b=2"},
		{"?1 +\nb=2", "b=2"},
		{"function f() return 1\na=2 end", "a=2"},
		{"1\na=2", "a=2"},
		{"f(1\nb=2", "b=2"},
		{"f(1 x\nb=2", "b=2"},
		{"f(1, x y\nb=2", "b=2"},
	}
	for _, tc := range cases {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q): expected diagnostic", tc.src)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == NodeAssignStmt && tree.NodeText(n) == tc.nextText {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): next-line AssignStmt %q was not preserved", tc.src, tc.nextText)
		}
		if off := strings.Index(tc.src, tc.nextText); off >= 0 && tree.InErrorRegion(off) {
			t.Errorf("Parse(%q): next-line statement start %d is in error region", tc.src, off)
		}
	}
	// A missing closing delimiter must not swallow the next line either.
	tree := Parse([]byte("if (true) f(1,\nb=2)"))
	if len(tree.Diagnostics) == 0 {
		t.Fatal("Parse(if (true) f(1,\nb=2)): expected diagnostics")
	}
	found := false
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeAssignStmt && tree.NodeText(n) == "b=2" {
			found = true
		}
		return true
	})
	if !found {
		t.Error("Parse(if (true) f(1,\nb=2)): next-line assignment was swallowed")
	}
}

func TestParseDiagnosticCascadeControl(t *testing.T) {
	cases := []string{
		"if (true)\n}",
		"while true\n}",
		"for i=1,2\n}",
		"for i=1,2,3,4 do end",
		"for i=1,2 do a=1",
		"for k in pairs({}) do a=k",
		"function f() if (true) x=",
		"function f() if true then x=",
		"if (true) end",
		"if (true) and (false) a=1",
		"if (true) and f() printh(\"B\")",
	}
	for _, src := range cases {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
	}
}

func TestParseGotoFunctionScopes(t *testing.T) {
	for _, src := range []string{
		"function f() goto done\n ::done::\nend",
		"local function f() goto done\n ::done::\nend",
		"local f = function() goto done\n ::done::\nend",
		"function t:m() goto done\n ::done::\nend",
		"function f()\n ::L::\n goto L\nend",
	} {
		parseOK(t, src)
	}
	for _, src := range []string{
		"function f() goto missing end",
		"::outer:: function f() goto outer end",
		"local f = function() goto outer end\n::outer::",
		"function outer()\n ::outer::\nend\nfunction inner() goto outer end",
		"function f(...) function g() goto missing end end",
	} {
		if tree := Parse([]byte(src)); len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q) produced no diagnostics, want goto scope error", src)
		}
	}
}

func TestParseShorthandEmptyBodiesAndConditions(t *testing.T) {
	for _, src := range []string{
		"if (false) else a=1",
		"if (true) else",
		"if (false) ; else a=1",
		"do if (true) end",
		"do while (false) end",
		"if (true) and false a=1",
		"if ((true) and false) a=1",
		"while (false) and false a=1",
	} {
		parseOK(t, src)
	}
	for _, src := range []string{
		"if (true) end",
		"do if (true)\nend",
		"do while (false)\nend",
		"if (true) and (false) a=1",
		"while (false) and (true) a=1",
		"if (1) + (1) a=1",
		"if (true) and f() printh(\"B\")",
		"if (true) and (1)+1 a=1",
		"if (true) and function() end printh(\"B\")",
		"if (true) and {} (f)()",
		"if (true) and false (f)()",
	} {
		if tree := Parse([]byte(src)); len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q) produced no diagnostics, want shorthand rejection", src)
		}
	}
}

func TestParseCSTNodeKinds(t *testing.T) {
	cases := []struct {
		src  string
		kind NodeKind
		text string
	}{
		{"while (false) a=1", NodeShorthandWhileStmt, "while (false) a=1"},
		{"while false do a=1 end", NodeWhileStmt, "while false do a=1 end"},
		{"repeat a=1 until a==1", NodeRepeatStmt, "repeat a=1 until a==1"},
		{"for i=1,2 do a=i end", NodeNumericForStmt, "for i=1,2 do a=i end"},
		{"for k,v in pairs(t) do a=k end", NodeGenericForStmt, "for k,v in pairs(t) do a=k end"},
		{"function f(x) return x end", NodeFunctionStmt, "function f(x) return x end"},
		{"if true then a=1 end", NodeIfStmt, "if true then a=1 end"},
		{"if (true) a=1 elseif false then a=2 else a=3", NodeShorthandIfStmt, "if (true) a=1 elseif false then a=2 else a=3"},
		{"x = t[1].field", NodeIndexExpr, "t[1]"},
		{"x = t[1].field", NodeFieldExpr, "t[1].field"},
		{"x = f(1)", NodeCallExpr, "f(1)"},
		{"x = t:m(1)", NodeMethodCallExpr, "t:m(1)"},
		{"x = {1, a=2}", NodeTableExpr, "{1, a=2}"},
		{"x = {1, a=2}", NodeTableField, "a=2"},
	}
	for _, tc := range cases {
		tree := parseOK(t, tc.src)
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == tc.kind && tree.NodeText(n) == tc.text {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): did not find %s with text %q", tc.src, tc.kind, tc.text)
		}
	}
}

func TestParseLongCommentShorthandBoundary(t *testing.T) {
	src := []byte("if (false) a=1 --[[c\n]] printh(\"INSIDE\")\nprinth(\"AFTER\")")
	tree := parseOK(t, string(src))
	var shorthand *Node
	var calls []string
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeShorthandIfStmt {
			shorthand = n
		}
		if n.Kind == NodeCallStmt {
			calls = append(calls, tree.NodeText(n))
		}
		return true
	})
	if shorthand == nil {
		t.Fatal("no ShorthandIfStmt")
	}
	if txt := tree.NodeText(shorthand); !strings.Contains(txt, `printh("INSIDE")`) || strings.Contains(txt, `printh("AFTER")`) {
		t.Fatalf("shorthand text = %q, want INSIDE inside and AFTER outside", txt)
	}
	if len(calls) != 2 || calls[0] != `printh("INSIDE")` || calls[1] != `printh("AFTER")` {
		t.Fatalf("call statements = %v", calls)
	}
	if diags := Parse([]byte("if (true) ?1 --[[c\n]] ?2")).Diagnostics; len(diags) == 0 {
		t.Fatal("expected diagnostic for ? across long-comment logical line continuation")
	}
}

func TestParseDiagnosticSpansUnique(t *testing.T) {
	cases := []struct {
		src  string
		want int
	}{
		{"if (true) a=\n1", 2},
		{"if (true) a,b=1,\n2", 2},
		{"f(1\n2)", 2},
		{"function f() return 1\n2 end", 2},
		{"function f() return 1\na=2 end", 1},
		{"if (true) f(1\n)", 2},
		{"if (true) local\na", 2},
		{"goto 1", 1},
		{"::1::", 1},
		{"::x:", 1},
		{"if (true) local", 1},
		{"if (true) local a,", 1},
		{"if (true) a=)", 1},
		{"if (true) a,b)", 1},
		{"while (false) a=)", 1},
		{"do if (true) a=) end", 1},
		{"if (true) local and - not", 1},
		{"if (true) a=]", 1},
		{"if (true) a=,", 1},
		{"if (true) a=then", 1},
		{"until true", 1},
		{"end true", 1},
		{"1 until true", 1},
		{"do until true end", 1},
		{"do 1 until true end", 1},
		{"if (true)", 1},
		{"while (false)", 1},
	}
	for _, tc := range cases {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		seen := make(map[source.Span]bool)
		for _, d := range tree.Diagnostics {
			if seen[d.Span] {
				t.Errorf("Parse(%q): duplicate diagnostic span %+v: %+v", tc.src, d.Span, tree.Diagnostics)
			}
			seen[d.Span] = true
		}
	}
}

func TestNodeKindStrings(t *testing.T) {
	seen := make(map[string]NodeKind)
	for k := NodeChunk; k <= NodePrintShorthandExpr; k++ {
		name := k.String()
		if name == "" || name == "Node" {
			t.Errorf("NodeKind(%d).String() = %q", int(k), name)
		}
		if prev, ok := seen[name]; ok {
			t.Errorf("NodeKind %d and %d share name %q", prev, k, name)
		}
		seen[name] = k
	}
	checks := map[NodeKind]string{
		NodeChunk:              "Chunk",
		NodeError:              "Error",
		NodeShorthandIfStmt:    "ShorthandIfStmt",
		NodeShorthandWhileStmt: "ShorthandWhileStmt",
		NodePrintShorthandExpr: "PrintShorthandExpr",
		NodeMissingToken:       "MissingToken",
	}
	for k, want := range checks {
		if got := k.String(); got != want {
			t.Errorf("NodeKind(%d).String() = %q, want %q", int(k), got, want)
		}
	}
	if got := NodeKind(-1).String(); got != "Node" {
		t.Errorf("NodeKind(-1).String() = %q, want Node", got)
	}
}

func TestParseDeepNestingDoesNotPanic(t *testing.T) {
	cases := []struct {
		src        []byte
		wantNested int
	}{
		{[]byte(strings.Repeat("(", 100000)), 1},
		{[]byte(strings.Repeat("do ", 600) + strings.Repeat("end ", 600)), 1},
		{[]byte("x=" + strings.Repeat("(", 600) + "\ny=" + strings.Repeat("(", 600)), 2},
		{[]byte("if true " + strings.Repeat("(", 600) + "\ny=" + strings.Repeat("(", 600)), 1},
	}
	for _, tc := range cases {
		tree := Parse(tc.src)
		if tree.Root == nil || tree.Root.Span.End != len(tc.src) {
			t.Fatalf("root span = %+v, want end %d", tree.Root, len(tc.src))
		}
		nesting := 0
		for _, d := range tree.Diagnostics {
			if d.Message == "nesting too deep" {
				nesting++
			}
		}
		if nesting != tc.wantNested {
			t.Fatalf("Parse(%d bytes): nesting diagnostics = %d, want %d (%+v)", len(tc.src), nesting, tc.wantNested, tree.Diagnostics)
		}
	}
}

func topLevelAssignTexts(tree *Tree, want string) bool {
	if tree == nil || tree.Root == nil || len(tree.Root.Parts) == 0 || tree.Root.Parts[0].Node == nil {
		return false
	}
	block := tree.Root.Parts[0].Node
	for _, part := range block.Parts {
		if part.Node != nil && part.Node.Kind == NodeAssignStmt && tree.NodeText(part.Node) == want {
			return true
		}
	}
	return false
}

func TestParseSiblingBranchDiagnostics(t *testing.T) {
	cases := []struct {
		src  string
		want int
	}{
		{"if true then\n a = ;\nelse\n b = ;\nend", 2},
		{"if true then\n break\nelse\n b = ;\nend", 2},
		{"if (true) a= elseif false then b= else c=", 3},
		{"if (true) a= elseif false then b= elseif true then c=", 3},
	}
	for _, tc := range cases {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
	}
}

func TestParseSameLineRecoveryConsumesStrayTokens(t *testing.T) {
	for _, src := range []string{
		"x=a[1 2]", "x=(1 2)", "x=a. 2", "x=a: 2", "x=a:m 2",
		"a= =1", "a=)", "a=,", "local a = =1", "a+=)",
	} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseSemicolonAndBlockRecovery(t *testing.T) {
	for _, tc := range []struct{ src, next string }{
		{"); a=1", "a=1"},
		{"f(1 2; a=1", "a=1"},
		{"goto 1; a=1", "a=1"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		if !topLevelAssignTexts(tree, tc.next) {
			t.Errorf("Parse(%q): next semicolon statement %q not preserved at top level", tc.src, tc.next)
		}
		checkTokenMembership(t, tree)
	}
	for _, src := range []string{
		"do ?1 end\nb=2",
		"do f(1 2 end\nb=2",
		"do t={1 2 end\nb=2",
		"do for end\nb=2",
	} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		if !topLevelAssignTexts(tree, "b=2") {
			t.Errorf("Parse(%q): b=2 was not recovered at top level", src)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseGotoRecoveryAndTrailingSemicolons(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want int
	}{
		{"goto 1 foo", 1},
		{"::1 a:: ::a::", 1},
		{"goto foo\n::1 foo::", 2},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		for _, d := range tree.Diagnostics {
			if strings.Contains(d.Message, "already defined") || strings.Contains(d.Message, "jumps into") {
				t.Errorf("Parse(%q): spurious goto/scope diagnostic %+v", tc.src, d)
			}
		}
	}
	parseOK(t, "do goto skip; local x=1; ::skip::; end")
	if tree := Parse([]byte("repeat goto skip; local x=1; ::skip::; until true")); len(tree.Diagnostics) == 0 {
		t.Fatal("expected repeat-body goto scope diagnostic")
	}
}

func TestParseMalformedHeadersAndRecovery(t *testing.T) {
	for _, src := range []string{
		"for i=1 do end", "for k,v pairs(t) do a=k end", "for k in do end",
		"for k in pairs(t), do end", "function f(a,) end", "t={[1 2}", "t={[1]=}",
	} {
		if tree := Parse([]byte(src)); len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
	}
	for _, src := range []string{"if (false) a=1 elseif true a=2", "if false then a=1 elseif true a=2 end"} {
		if tree := Parse([]byte(src)); len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q): expected missing then/do diagnostic", src)
		}
	}
	for _, tc := range []struct{ src, next string }{
		{"if (true) a,\nb=2", "b=2"},
		{"if (true) a,b\nc=2", "c=2"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		if !topLevelAssignTexts(tree, tc.next) {
			t.Errorf("Parse(%q): next-line assignment %q not preserved", tc.src, tc.next)
		}
	}
	if tree := Parse([]byte("do ?1, end")); len(tree.Diagnostics) != 1 {
		t.Errorf("Parse(do ?1, end) diagnostics = %d (%+v), want 1", len(tree.Diagnostics), tree.Diagnostics)
	}
}

func TestParseInvalidLexicalTokensSingleDiagnostic(t *testing.T) {
	for _, src := range []string{
		"0x", "\"abc", "[[abc", "0x=1", "local \x00", "goto \x00",
		"function \x00() end", "local 0x", "for 0x do end", "::0x::", "goto 0x",
		"[=x", "\x00x", "!x", "a=[=+1",
		"function f(0x, a) end", "x=function 0x() end", "x=function 0x",
		"if !", "while !", "for i=1,!", "a,!",
		"?1,!", "?1,2,!", "x=?1,!", "if (true) ?1,!",
	} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseExpressionErrorRecovery(t *testing.T) {
	for _, src := range []string{"a=+1", "a=*1", "a=1++2", "a=[=x", "a=[=+1"} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		checkTokenMembership(t, tree)
	}
	for _, tc := range []struct {
		src, want string
	}{
		{"a=+1 b=2", "b=2"},
		{"a=[=b=2", "b=2"},
		{"a=!b=2", "b=2"},
		{"a=[=b+=2", "b+=2"},
		{"a=!b()", "b()"},
		{"a=! - b=2", "b=2"},
		{"a=[=b,c=2", "b,c=2"},
		{"a=[=b.c=2", "b.c=2"},
		{"a=[=b[1]=2", "b[1]=2"},
		{"a=[=b:m()", "b:m()"},
		{"a=[=b{1}", "b{1}"},
		{"a=[=b\"x\"", "b\"x\""},
		{"a=[=b[[x]]", "b[[x]]"},
		{"a=[=if true then b=1 end", "if true then b=1 end"},
		{"a=[=local x=1", "local x=1"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if (n.Kind == NodeAssignStmt || n.Kind == NodeCompoundAssignStmt || n.Kind == NodeCallStmt ||
				n.Kind == NodeIfStmt || n.Kind == NodeLocalDeclStmt) &&
				tree.NodeText(n) == tc.want {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): %q not preserved as a separate statement", tc.src, tc.want)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseDelimiterSuffixPreserved(t *testing.T) {
	cases := []struct {
		src, kindText string
		kind          NodeKind
	}{
		{"f((1 2), 3)", "f((1 2), 3)", NodeCallExpr},
		{"x=(1 2) + 3", "(1 2) + 3", NodeBinaryExpr},
		{"f(1 2, 3)", "f(1 2, 3)", NodeCallExpr},
	}
	for _, tc := range cases {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == tc.kind && tree.NodeText(n) == tc.kindText {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): suffix node %s %q not preserved", tc.src, tc.kind, tc.kindText)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseGotoLabelCrossLineRecovery(t *testing.T) {
	for _, src := range []string{"goto\n(f)()", "::x\n(f)()"} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == NodeCallStmt && tree.NodeText(n) == "(f)()" {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): next-line call statement not preserved", src)
		}
		checkTokenMembership(t, tree)
	}
	tree := Parse([]byte("::x: ::y::\ngoto y"))
	if len(tree.Diagnostics) != 1 {
		t.Fatalf("Parse(::x: ::y:: goto y) diagnostics = %d (%+v), want 1", len(tree.Diagnostics), tree.Diagnostics)
	}
	foundLabel := false
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeLabelStmt && tree.NodeText(n) == "::y::" {
			foundLabel = true
		}
		if n.Kind == NodeGotoStmt && tree.NodeText(n) == "goto y" {
			// valid goto must not get a no-visible-label diagnostic
		}
		return true
	})
	if !foundLabel {
		t.Error("next label ::y:: was swallowed")
	}
	for _, d := range tree.Diagnostics {
		if strings.Contains(d.Message, "no visible label 'y'") {
			t.Errorf("spurious missing label diagnostic: %+v", d)
		}
	}
}

func TestParseAssignmentAndFunctionHeaderRecovery(t *testing.T) {
	for _, tc := range []struct {
		src  string
		kind NodeKind
		text string
	}{
		{"a,b\nc=2", NodeAssignStmt, "c=2"},
		{"a,b\nlocal x=1", NodeLocalDeclStmt, "local x=1"},
		{"a,b\nfunction f() end", NodeFunctionStmt, "function f() end"},
		{"function f\ng()", NodeCallStmt, "g()"},
		{"function f\nlocal x=1", NodeLocalDeclStmt, "local x=1"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == tc.kind && tree.NodeText(n) == tc.text {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): next-line %s %q not preserved", tc.src, tc.kind, tc.text)
		}
		checkTokenMembership(t, tree)
	}
}

func TestLexicalOperatorsAndTableTrailingSeparatorsParse(t *testing.T) {
	for _, src := range []string{
		"x=#t", "if #t > 0 then x=1 end",
		"if a != b then x=1 end", "if a ~= b then x=1 end",
		"x = a < b and a <= b or a > b and a >= b",
		"x={1,}", "x={1;}", "x={a=1,}", "x={a=1;}",
	} {
		parseOK(t, src)
	}
	tree := parseOK(t, "if (true) a=1\rb=2")
	if !topLevelAssignTexts(tree, "b=2") {
		t.Error("bare CR did not end shorthand body before b=2")
	}
}

func TestParseNarrowestNodeAtEdges(t *testing.T) {
	tree := Parse([]byte("x=1+2"))
	if got := tree.NarrowestNodeAt(0); got == nil || got.Kind != NodeNameExpr || tree.NodeText(got) != "x" {
		t.Errorf("NarrowestNodeAt(0) = %+v, want NameExpr x", got)
	}
	if got := tree.NarrowestNodeAt(4); got == nil || got.Kind != NodeNumberExpr || tree.NodeText(got) != "2" {
		t.Errorf("NarrowestNodeAt(4) = %+v, want NumberExpr 2", got)
	}
	if got := tree.NarrowestNodeAt(3); got == nil || got.Kind != NodeBinaryExpr || tree.NodeText(got) != "1+2" {
		t.Errorf("NarrowestNodeAt(3) = %+v, want BinaryExpr 1+2", got)
	}
	if got := tree.NarrowestNodeAt(-1); got != nil {
		t.Errorf("NarrowestNodeAt(-1) = %+v, want nil", got)
	}
	if got := tree.NarrowestNodeAt(100); got != nil {
		t.Errorf("NarrowestNodeAt(100) = %+v, want nil", got)
	}
	incomplete := Parse([]byte("a={1"))
	if got := incomplete.NarrowestNodeAt(len(incomplete.Source)); got == nil || got.Kind != NodeMissingToken {
		t.Errorf("NarrowestNodeAt(EOF) = %+v, want MissingToken", got)
	}
}

func TestParseDiagnosticMessagesValidUTF8(t *testing.T) {
	for _, src := range [][]byte{
		[]byte("a\xffb"),
		[]byte("if true " + strings.Repeat("π", 11) + "aπ"),
		[]byte("goto a\xff"),
		[]byte("::a\xff::\n::a\xff::"),
	} {
		tree := Parse(src)
		if len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q): expected diagnostics", src)
			continue
		}
		for _, d := range tree.Diagnostics {
			if !utf8.ValidString(d.Message) {
				t.Errorf("Parse(%q): invalid UTF-8 diagnostic message %q", src, d.Message)
			}
		}
	}
}

func TestParseDiagnosticMessageTruncation(t *testing.T) {
	tree := Parse([]byte(strings.Repeat("a", 100000)))
	if len(tree.Diagnostics) != 1 {
		t.Fatalf("Parse(long identifier) diagnostics = %d (%+v), want 1", len(tree.Diagnostics), tree.Diagnostics)
	}
	msg := tree.Diagnostics[0].Message
	if !utf8.ValidString(msg) || !strings.Contains(msg, "...") || len(msg) > 128 {
		t.Fatalf("Parse(long identifier) message = %q (len %d), want bounded truncated message", msg, len(msg))
	}
}

func TestParseLabelGotoMalformedDedup(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want int
	}{
		{"::x:\n::x::", 1},
		{"::x::\n::x:", 1},
		{"goto x\n::x:", 2},
		{"goto 1 ::L::\ngoto L", 1},
		{"goto L\nlocal function (x) end\n::L::", 1},
		{"::x y::", 1},
		{"::x y::\n::x::", 1},
		{"::x: ::y::\ngoto y", 1},
		{"::a b::\nc=1", 1},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		for _, d := range tree.Diagnostics {
			if strings.Contains(d.Message, "already defined") && tc.want == 1 {
				t.Errorf("Parse(%q): unexpected duplicate-label diagnostic %+v", tc.src, d)
			}
			if strings.Contains(d.Message, "jumps into") {
				t.Errorf("Parse(%q): unexpected goto scope diagnostic %+v", tc.src, d)
			}
		}
	}
	tree := Parse([]byte("goto 1 ::L::\ngoto L"))
	foundLabel := false
	tree.Walk(func(n *Node) bool {
		if n.Kind == NodeLabelStmt && tree.NodeText(n) == "::L::" {
			foundLabel = true
		}
		return true
	})
	if !foundLabel {
		t.Error("::L:: label was swallowed by goto recovery")
	}
	for _, src := range []string{"::a b::\nc=1", "::x y::", "::x y::\n::x::"} {
		tree := Parse([]byte(src))
		if strings.Contains(src, "c=1") && !topLevelAssignTexts(tree, "c=1") {
			t.Errorf("Parse(%q): c=1 was not preserved", src)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseBlockInvalidTokenEndCascade(t *testing.T) {
	for _, src := range []string{"function f() a=0x", "if true then a=\"abc", "do a=0x"} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseFunctionExpressionAndHeaderRecovery(t *testing.T) {
	for _, src := range []string{"function f\nend", "local function f\nend", "x = function\nend"} {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
		checkTokenMembership(t, tree)
	}
	tree := Parse([]byte("local f = function\nx=1"))
	if len(tree.Diagnostics) != 1 {
		t.Fatalf("Parse(local f = function\nx=1) diagnostics = %d (%+v), want 1", len(tree.Diagnostics), tree.Diagnostics)
	}
	if !topLevelAssignTexts(tree, "x=1") {
		t.Error("x=1 was not preserved after malformed function expression header")
	}
	checkTokenMembership(t, tree)
}

func TestParseDelimiterRecoveryPreservesNextLine(t *testing.T) {
	for _, tc := range []struct {
		src       string
		want      int
		preserved string
	}{
		{"t={[1 2}\nx=a[1 2]", 2, "x=a[1 2]"},
		{"t={x=1, a.}\ny=1", 1, "y=1"},
		{"x=a. (2)\ny=1", 1, "y=1"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		if !topLevelAssignTexts(tree, tc.preserved) {
			t.Errorf("Parse(%q): missing assignment %q", tc.src, tc.preserved)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseSameLineStatementRecovery(t *testing.T) {
	for _, tc := range []struct {
		src       string
		want      int
		preserved string
	}{
		{"t={x=1, a.} y=1", 1, "y=1"},
		{"f(a.) y=1", 1, "y=1"},
		{"a:m y=1", 1, "y=1"},
		{"x=a. (2) y=1", 1, "y=1"},
		{"[=b=2", 1, "b=2"},
		{"a=! - b=2", 1, "b=2"},
		{"x=a. (f[1]) y=2", 1, "y=2"},
		{"x=a. {1} y=2", 1, "y=2"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		if !topLevelAssignTexts(tree, tc.preserved) {
			t.Errorf("Parse(%q): missing assignment %q", tc.src, tc.preserved)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseCommaDelimiterSync(t *testing.T) {
	for _, tc := range []struct {
		src        string
		want       int
		callText   string
		assignText string
		errOffsets []int
	}{
		{"f(a[1 2, 3)", 1, "f(a[1 2, 3)", "", []int{7, 9}},
		{"f(1, a[2 3, 4)", 1, "f(1, a[2 3, 4)", "", []int{10, 12}},
		{"x=(1 2, y=3)", 1, "", "x=(1 2, y=3)", []int{6, 8}},
		{"x=(1 2, 3)", 1, "", "x=(1 2, 3)", []int{6, 8}},
		{"x=a[1 2, 3]", 1, "", "x=a[1 2, 3]", []int{7, 9}},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		found := tc.assignText == ""
		tree.Walk(func(n *Node) bool {
			if tc.assignText != "" && n.Kind == NodeAssignStmt && tree.NodeText(n) == tc.assignText {
				found = true
			}
			if tc.callText != "" && (n.Kind == NodeCallExpr || n.Kind == NodeCallStmt) && tree.NodeText(n) == tc.callText {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): expected preserved node not found", tc.src)
		}
		for _, off := range tc.errOffsets {
			if tree.InErrorRegion(off) {
				t.Errorf("Parse(%q): offset %d unexpectedly in error region", tc.src, off)
			}
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseUnexpectedBlockTerminatorRecovery(t *testing.T) {
	for _, tc := range []struct {
		src       string
		want      int
		preserved string
	}{
		{"until true", 1, ""},
		{"end true", 1, ""},
		{"1 until true", 1, ""},
		{"do until true end", 1, ""},
		{"do 1 until true end", 1, ""},
		{"until true\nb=2", 1, "b=2"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != tc.want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", tc.src, len(tree.Diagnostics), tree.Diagnostics, tc.want)
		}
		if tc.preserved != "" && !topLevelAssignTexts(tree, tc.preserved) {
			t.Errorf("Parse(%q): missing assignment %q", tc.src, tc.preserved)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseGenericForHeaderRecoveryErrorRegion(t *testing.T) {
	for _, tc := range []struct {
		src     string
		offsets []int
	}{
		{"for 12345 do end", []int{5, 8}},
		{"for \"abc\" do end", []int{5, 6}},
		{"for 1 local x=1 do end", []int{5, 6, 8, 10}},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		for _, off := range tc.offsets {
			if !tree.InErrorRegion(off) {
				t.Errorf("Parse(%q): offset %d is not in error region", tc.src, off)
			}
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseShorthandErrorPreservesElse(t *testing.T) {
	for _, tc := range []struct {
		src       string
		preserved string
	}{
		{"if (false) 1 else a=3", "a=3"},
		{"if (true) a=b=1 else c=2", "c=2"},
		{"if (false) 1 elseif true then a=3", "a=3"},
		{"do\n  if (false) 1 else a=3\nend", "a=3"},
	} {
		tree := Parse([]byte(tc.src))
		if len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", tc.src, len(tree.Diagnostics), tree.Diagnostics)
		}
		found := false
		tree.Walk(func(n *Node) bool {
			if n.Kind == NodeAssignStmt && tree.NodeText(n) == tc.preserved {
				found = true
			}
			return true
		})
		if !found {
			t.Errorf("Parse(%q): assignment %q not preserved after shorthand error", tc.src, tc.preserved)
		}
		idx := strings.Index(tc.src, tc.preserved)
		if idx >= 0 && tree.InErrorRegion(idx) {
			t.Errorf("Parse(%q): offset %d for %q unexpectedly in error region", tc.src, idx, tc.preserved)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseDelimiterRecoveryEdgeBranches(t *testing.T) {
	for _, src := range []string{
		"x=a[1 2,",
		"x=a[1 2,\n3]",
		"x=a[1 2, end",
		"x=a[, end",
		"do x=a[, end",
		"t={[1 2] = 3}",
		"if (ok) config={debug=true}",
	} {
		tree := Parse([]byte(src))
		want := 1
		if src == "if (ok) config={debug=true}" {
			want = 0
		}
		if len(tree.Diagnostics) != want {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want %d", src, len(tree.Diagnostics), tree.Diagnostics, want)
		}
		checkTokenMembership(t, tree)
	}
}

func TestParseReturnLinePreservationAndGenericFor(t *testing.T) {
	tree := Parse([]byte("if (true) return 1,\nb=2"))
	if len(tree.Diagnostics) != 1 {
		t.Fatalf("Parse(if (true) return 1,\nb=2) diagnostics = %d (%+v), want 1", len(tree.Diagnostics), tree.Diagnostics)
	}
	if !topLevelAssignTexts(tree, "b=2") {
		t.Error("b=2 was not preserved after shorthand return trailing comma")
	}
	for _, src := range []string{"for k in pairs(t) a=k end", "for k, in pairs(t) do end"} {
		if tree := Parse([]byte(src)); len(tree.Diagnostics) != 1 {
			t.Errorf("Parse(%q) diagnostics = %d (%+v), want 1", src, len(tree.Diagnostics), tree.Diagnostics)
		}
	}
}

func FuzzParser(f *testing.F) {
	seeds := []string{"", "a=1", "if (true) a+=1 ?2", "function f(...) return ... end", "\xff\x00", "a={1,2", "if(0)function \n!A000,0A", "if(0)0\n=00", "return(0\n00"}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	for _, pattern := range []string{"../../testdata/parser/*/main.lua", "../../testdata/counting/*/main.lua"} {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			if data, err := os.ReadFile(path); err == nil {
				f.Add(data)
			}
		}
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		tree := Parse(src)
		if tree.Root == nil {
			t.Fatal("nil root")
		}
		if tree.Root.Span.Start != 0 || tree.Root.Span.End != len(src) {
			t.Fatalf("root span %+v, want [0,%d)", tree.Root.Span, len(src))
		}
		var got []byte
		last := 0
		for _, tok := range tree.Tokens {
			if tok.Span.Start != last {
				t.Fatalf("token gap/overlap at %d want %d", tok.Span.Start, last)
			}
			last = tok.Span.End
			got = append(got, tok.Text...)
		}
		if last != len(src) || string(got) != string(src) {
			t.Fatalf("lossless token coverage failed")
		}
		for _, d := range tree.Diagnostics {
			if d.Span.Start < 0 || d.Span.End > len(src) || d.Span.Start > d.Span.End {
				t.Fatalf("invalid diagnostic span %+v for len %d", d.Span, len(src))
			}
		}
		// Traversal helpers never panic; child spans stay ordered inside parent.
		tree.Walk(func(n *Node) bool {
			if n.Span.Start < 0 || n.Span.End > len(src) || n.Span.Start > n.Span.End {
				t.Fatalf("invalid node span %+v", n.Span)
			}
			prevEnd := -1
			for _, part := range n.Parts {
				var sp source.Span
				if part.Node != nil {
					sp = part.Node.Span
				} else if part.Token >= 0 && part.Token < len(tree.Tokens) {
					sp = tree.Tokens[part.Token].Span
				} else {
					continue
				}
				if sp.Start < n.Span.Start || sp.End > n.Span.End {
					t.Fatalf("part span %+v outside parent %+v", sp, n.Span)
				}
				if prevEnd > sp.Start {
					t.Fatalf("parts out of order/overlap: prev end %d, next span %+v in %s", prevEnd, sp, n.Kind)
				}
				prevEnd = sp.End
			}
			return true
		})
		checkTokenMembership(t, tree)
		_ = tree.NarrowestNodeAt(0)
		_ = tree.InErrorRegion(0)
	})
}

func maxSizeSource() []byte {
	var sb strings.Builder
	for i := 0; i < 1600; i++ {
		sb.WriteString("a=a+1\n")
	}
	sb.WriteString("-- ")
	sb.WriteString(strings.Repeat("x", 60000))
	return []byte(sb.String())
}

func BenchmarkParseMaxCart(b *testing.B) {
	src := maxSizeSource()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Parse(src)
	}
}
