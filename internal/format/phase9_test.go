package format

import (
	"strings"
	"testing"
)

func p9Format(t *testing.T, in string, opts Options) string {
	t.Helper()
	res, err := FormatDocumentPhase9([]byte(in), false, opts)
	if err != nil {
		t.Fatalf("FormatDocumentPhase9: %v", err)
	}
	return applyEdits(in, res.Edits)
}

func TestPhase9CoreFormatting(t *testing.T) {
	in := "local function add(a,b)\nif(a+b)>0 then\nreturn a+b\nelseif(a+b)<0 then\nreturn -(a+b)\nelse\nreturn 0\nend\nend\nlocal t={x=1,y=function() return 2 end}\n?add(t.x,-1)\n"
	want := "local function add(a, b)\n" +
		"  if (a + b) > 0 then\n" +
		"    return a + b\n" +
		"  elseif (a + b) < 0 then\n" +
		"    return -(a + b)\n" +
		"  else\n" +
		"    return 0\n" +
		"  end\n" +
		"end\n" +
		"local t = {\n" +
		"  x = 1,\n" +
		"  y = function()\n" +
		"    return 2\n" +
		"  end,\n" +
		"}\n" +
		"?add(t.x, -1)\n"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPhase9TablesCallsAndSpacing(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "single line table and shorthand",
			in:   "if(x)a=1 b=2\nwhile(y)f(1)\nlocal t={a=1;b=2,[\"c\"]=3}\n",
			want: "if (x) a = 1 b = 2\nwhile (y) f(1)\nlocal t = { a = 1, b = 2, [ \"c\" ] = 3 }\n",
		},
		{
			name: "multiline table from input",
			in:   "local t={\na=1,\nb={c=2},\n}\n",
			want: "local t = {\n  a = 1,\n  b = { c = 2 },\n}\n",
		},
		{
			name: "comment inside table",
			in:   "local t={a=1, -- note\nb=2}\n",
			want: "local t = {\n  a = 1, -- note\n  b = 2,\n}\n",
		},
		{
			name: "function call sugar default",
			in:   "local a=require \"foo\"\nlocal b=f{1,2}\n",
			want: "local a = require \"foo\"\nlocal b = f { 1, 2 }\n",
		},
		{
			name: "long string kept",
			in:   "local s=[[multi\n  line  ]]\nlocal x=1\n",
			want: "local s = [[multi\n  line  ]]\nlocal x = 1\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p9Format(t, tc.in, Options{}); got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestPhase9Options(t *testing.T) {
	in := "local a='foo'\nlocal b='a\\\"b'\nlocal c=f\"x\"\nlocal d=f{1}\nlocal e=f(1)\n"
	opts := Options{
		QuoteStyle:              QuoteForceSingle,
		CallParentheses:         CallParensInput,
		SpaceAfterFunctionNames: SpaceAfterAlways,
	}
	want := "local a = 'foo'\nlocal b = 'a\"b'\nlocal c = f 'x'\nlocal d = f { 1 }\nlocal e = f (1)\n"
	if got := p9Format(t, in, opts); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	opts.CallParentheses = CallParensNoSingleString
	want = "local a = 'foo'\nlocal b = 'a\"b'\nlocal c = f 'x'\nlocal d = f ({ 1 })\nlocal e = f (1)\n"
	if got := p9Format(t, in, opts); got != want {
		t.Fatalf("no-single-string got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9CommentsAndBlankLines(t *testing.T) {
	in := "local x=1 -- tail\n\n\n-- standalone  \nlocal y=2\n"
	want := "local x = 1 -- tail\n\n-- standalone  \nlocal y = 2\n"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9CRLFAndBOM(t *testing.T) {
	in := "\xEF\xBB\xBFlocal  x=1\r\nif x then\r\nlocal y=2\r\nend"
	want := "\xEF\xBB\xBFlocal x = 1\r\nif x then\r\n  local y = 2\r\nend"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9MalformedLeavesUnsafeStatement(t *testing.T) {
	in := "local x=1\nif true then\nlocal y=2\n"
	want := "local x = 1\nif true then\nlocal y=2\n"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9CartPreservesNonCode(t *testing.T) {
	in := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nlocal x=1\r\n__gfx__\r\n  00ff  \r\n"
	res, err := FormatDocumentPhase9([]byte(in), true, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nlocal x = 1\r\n__gfx__\r\n  00ff  \r\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9PreservesCommentsAndIsIdempotent(t *testing.T) {
	in := "local t={a=1, -- note\nb=2}\nlocal s='a\\\"b'\nlocal l=[[long\n  body]]\n-- end\n"
	once := p9Format(t, in, Options{})
	twice := p9Format(t, once, Options{})
	if once != twice {
		t.Fatalf("not idempotent:\n%q\n%q", once, twice)
	}
	if strings.Count(once, "-- note") != 1 || strings.Count(once, "-- end") != 1 {
		t.Fatalf("comments changed: %q", once)
	}
}

func TestPhase9SortRequires(t *testing.T) {
	in := "local C=require(\"c\")\nlocal A=require(\"a\")\nlocal B=require(\"b\")\nlocal x=1\nlocal Z=require(\"z\")\nlocal Y=require(\"y\")\n"
	want := "local A = require \"a\"\nlocal B = require \"b\"\nlocal C = require \"c\"\nlocal x = 1\nlocal Y = require \"y\"\nlocal Z = require \"z\"\n"
	if got := p9Format(t, in, Options{SortRequires: true}); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9IgnoreDirective(t *testing.T) {
	in := "local x=1\n-- picolsp: ignore\nlocal   y=2\nlocal z=3\n"
	want := "local x = 1\n-- picolsp: ignore\nlocal   y=2\nlocal z = 3\n"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9CollapseSimpleStatement(t *testing.T) {
	in := "local function f()\nreturn 1\nend\nif x then\ny = 2\nend\n"
	wantOpts := Options{CollapseSimpleStatement: CollapseAlways}
	want := "local function f() return 1 end\nif x then y = 2 end\n"
	if got := p9Format(t, in, wantOpts); got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	input := Options{CollapseSimpleStatement: CollapseInput}
	want2 := "local function f()\n  return 1\nend\nif x then\n  y = 2\nend\n"
	if got := p9Format(t, in, input); got != want2 {
		t.Fatalf("input mode got:\n%q\nwant:\n%q", got, want2)
	}
}

func TestPhase9BlockNewlineGaps(t *testing.T) {
	in := "if x then\n\ny = 1\n\nend\n"
	want := "if x then\n  y = 1\nend\n"
	if got := p9Format(t, in, Options{}); got != want {
		t.Fatalf("never got:\n%q\nwant:\n%q", got, want)
	}
	wantPreserve := "if x then\n\n  y = 1\n\nend\n"
	if got := p9Format(t, in, Options{BlockNewlineGaps: BlockGapsPreserve}); got != wantPreserve {
		t.Fatalf("preserve got:\n%q\nwant:\n%q", got, wantPreserve)
	}
}

func TestPhase9RangeWholeStatements(t *testing.T) {
	in := "local x=1\nif x then\nlocal y=2+3\nend\n"
	res, err := FormatRangePhase9([]byte(in), false, Options{}, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "local x=1\nif x then\n  local y = 2 + 3\nend\n"
	if got != want {
		t.Fatalf("range got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9RangeCart(t *testing.T) {
	in := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a=1\nlocal b=2\n__gfx__\n  raw  \n"
	res, err := FormatRangePhase9([]byte(in), true, Options{}, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a = 1\nlocal b=2\n__gfx__\n  raw  \n"
	if got != want {
		t.Fatalf("cart range got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9RangePreservesTrailingCommentsAndIgnore(t *testing.T) {
	in := "local x=1 -- keep\n-- picolsp: ignore\nlocal   y=2\nlocal z=3\n"
	res, err := FormatRangePhase9([]byte(in), false, Options{}, 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "local x = 1 -- keep\n-- picolsp: ignore\nlocal   y=2\nlocal z = 3\n"
	if got != want {
		t.Fatalf("range comment/ignore got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9RangeSameLineStatements(t *testing.T) {
	in := "x=1; y=2 -- keep\n"
	res, err := FormatRangePhase9([]byte(in), false, Options{}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "x = 1; y = 2 -- keep\n"
	if got != want {
		t.Fatalf("same-line range got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPhase9UnarySignFoldingInvariant(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"local x=- 3\n", "local x = -3\n"},
		{"local x=~ 1\n", "local x = ~1\n"},
		{"local x=-\n3\n", "local x = -3\n"},
		{"local function f()\nreturn fffffffffffffffffffffffffffffff + -12345\nend\n", ""},
	}
	for _, tc := range cases {
		got := p9Format(t, tc.in, Options{})
		if tc.want != "" && got != tc.want {
			t.Errorf("format %q = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(tc.in, "-12345") && !strings.Contains(got, "-12345") {
			t.Errorf("wrapped output separated unary sign/numeric literal: %q", got)
		}
	}
}
