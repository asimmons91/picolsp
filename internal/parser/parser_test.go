package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	}
	for _, src := range cases {
		tree := Parse([]byte(src))
		if len(tree.Diagnostics) == 0 {
			t.Errorf("Parse(%q) produced no diagnostics, want syntax error", src)
		}
		if tree.Root == nil || tree.Root.Span.End != len(src) {
			t.Errorf("Parse(%q) root span = %+v, want end %d", src, tree.Root, len(src))
		}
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
		if tc.src == "if (true) a=\nb=2" {
			off := strings.Index(tc.src, "b=2")
			if off >= 0 && tree.InErrorRegion(off) {
				t.Errorf("Parse(%q): next-line statement start is in error region", tc.src)
			}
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

func BenchmarkParseMaxSize(b *testing.B) {
	src := maxSizeSource()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Parse(src)
	}
}
