package format

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func applyEdits(text string, edits []Edit) string {
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		text = text[:e.Span.Start] + e.NewText + text[e.Span.End:]
	}
	return text
}

func TestFormatCoreSpacingAndIndentation(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "blocks and unary binary",
			in:   "if(x==1)then\nlocal y=-x+2\nif y>0 then\nprint( y )  -- hi\nelseif y==0 then\ny=- -y\nelse\ny=not y\nend\nend\n",
			want: "if (x == 1) then\n  local y = -x + 2\n  if y > 0 then\n    print(y) -- hi\n  elseif y == 0 then\n    y = - -y\n  else\n    y = not y\n  end\nend\n",
		},
		{
			name: "loops repeat and shorthand",
			in:   "for i=1,10 do\nif(i%2==0)print(i)\nend\nwhile (true) do\nbreak\nend\nrepeat\nx+=1\nuntil x>3\nfor k,v in pairs(t) do\nt[k]=v\nend\n",
			want: "for i = 1, 10 do\n  if (i % 2 == 0) print(i)\nend\nwhile (true) do\n  break\nend\nrepeat\n  x += 1\nuntil x > 3\nfor k, v in pairs(t) do\n  t[k] = v\nend\n",
		},
		{
			name: "tables functions methods labels",
			in:   "function foo(a,b)\nlocal t={a=1,[\"b\"]=2,3}\nreturn t.a+t[\"b\"]\nend\nlocal function bar() end\nlocal t={}\nfunction t:m(x)\n::again::\ngoto again\nend\n",
			want: "function foo(a, b)\n  local t = {a = 1, [\"b\"] = 2, 3}\n  return t.a + t[\"b\"]\nend\nlocal function bar() end\nlocal t = {}\nfunction t:m(x)\n  ::again::\n  goto again\nend\n",
		},
		{
			name: "comments blank lines and long tokens",
			in:   "local x=1   \n\n-- comment  \nlocal s=[[multi\n  line   keep]]\nlocal y=2--[[ inline ]]+3\n",
			want: "local x = 1\n\n-- comment  \nlocal s=[[multi\n  line   keep]]\nlocal y = 2 --[[ inline ]] + 3\n",
		},
		{
			name: "print shorthand",
			in:   "?\"hi\"\n? x+1\nx=?1\n",
			want: "?\"hi\"\n?x + 1\nx = ?1\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := FormatWhitespaceDocument([]byte(tc.in), false, Options{TabSize: 2, InsertSpaces: true})
			if err != nil {
				// The --y case is intentionally invalid (-- comment); compare only
				// if token safety refuses.
				t.Fatalf("FormatWhitespaceDocument: %v", err)
			}
			got := applyEdits(tc.in, res.Edits)
			if got != tc.want {
				t.Fatalf("formatted:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestFormatTabsAndConversion(t *testing.T) {
	in := "local t={\n-- keep tab\n1,\n}\n"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 4, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "local t = {\n    -- keep tab\n    1,\n}\n"
	if got != want {
		t.Fatalf("spaces formatting = %q, want %q", got, want)
	}
	res, err = FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 4, InsertSpaces: false})
	if err != nil {
		t.Fatal(err)
	}
	got = applyEdits(in, res.Edits)
	want = "local t = {\n\t-- keep tab\n\t1,\n}\n"
	if got != want {
		t.Fatalf("tabs formatting = %q, want %q", got, want)
	}
}

func TestFormatCartCodeRegionsAndDirectivesAndMarkers(t *testing.T) {
	in := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x=1\n-->8\n   \nlocal y=2\n__gfx__\n  header-preserve  \n"
	res, err := FormatWhitespaceDocument([]byte(in), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x = 1\n-->8\n\nlocal y = 2\n__gfx__\n  header-preserve  \n"
	if got != want {
		t.Fatalf("cart formatted:\n%q\nwant:\n%q", got, want)
	}
}

func TestFormatLineEndingsBOMAndRange(t *testing.T) {
	in := "\xEF\xBB\xBFlocal  x=1\r\nif x then\r\nlocal y=2\r\nend"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "\xEF\xBB\xBFlocal x = 1\r\nif x then\r\n  local y = 2\r\nend"
	if got != want {
		t.Fatalf("crlf/bom formatted = %q, want %q", got, want)
	}
	// Range only formats selected lines but uses full indentation context.
	rangeIn := "local x=1\nif x then\nlocal y=2\nlocal z=3\nend\n"
	res, err = FormatWhitespaceRange([]byte(rangeIn), false, Options{TabSize: 2, InsertSpaces: true}, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	got = applyEdits(rangeIn, res.Edits)
	want = "local x=1\nif x then\n  local y = 2\nlocal z=3\nend\n"
	if got != want {
		t.Fatalf("range formatted = %q, want %q", got, want)
	}
	// Range on non-code cart line produces no edits.
	cartIn := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x=1\n__gfx__\n  bad   \n"
	res, err = FormatWhitespaceRange([]byte(cartIn), true, Options{TabSize: 2, InsertSpaces: true}, 5, 5)
	if err != nil || len(res.Edits) != 0 {
		t.Fatalf("non-code range = %+v, %v", res, err)
	}
}

func TestFormatTokenInvariantAndBudgetError(t *testing.T) {
	// Spacing never changes tokens; malformed input still best-effort.
	in := "if true do\nx=1\n"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(applyEdits(in, res.Edits), "if true do\n  x = 1\n") {
		t.Fatalf("best-effort formatting = %q", applyEdits(in, res.Edits))
	}
	if err := BudgetError(70000, 65535); err == nil || err.Error() != "formatting would exceed PICO-8 character limit: 70000 / 65535" {
		t.Fatalf("BudgetError = %v", err)
	}
	_ = source.Span{}
}

func TestFormatSpecConstructsTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "function expr and continuation inside table",
			in:   "local t={\na=1,\nb=function()\nreturn 2\nend,\n}\nx=f(\na,\n(b+\nc)\n)\n",
			want: "local t = {\n  a = 1,\n  b = function()\n    return 2\n  end,\n}\nx = f(\n  a,\n  (b +\n  c)\n)\n",
		},
		{
			name: "do nested while repeat and branches",
			in:   "do\nwhile(x)do\nif(y)then\nbreak\nelseif(z)then\ny=1\nelse\ny=2\nend\nend\nend\nrepeat\nx+=1\nuntil x>3\n",
			want: "do\n  while (x) do\n    if (y) then\n      break\n    elseif (z) then\n      y = 1\n    else\n      y = 2\n    end\n  end\nend\nrepeat\n  x += 1\nuntil x > 3\n",
		},
		{
			name: "operators and unary forms",
			in:   "local a=~b&c|d^^e<<f>>g>>>h<<>i>><j\nx+=1;y..=\"z\";z==1 and q!=2 or r~=3\na=-b;c=- -d;e=not f;g=#t;h=@addr;i=%addr;j=$addr\n",
			want: "local a = ~b & c | d ^^ e << f >> g >>> h <<> i >>< j\nx += 1; y ..= \"z\"; z == 1 and q != 2 or r ~= 3\na = -b; c = - -d; e = not f; g = #t; h = @addr; i = %addr; j = $addr\n",
		},
		{
			name: "shorthand forms preserved on one line",
			in:   "?\"hi\"\n? x+1\nx=?1\nif(x)a=1 b=2\nwhile(y)f(1)\n",
			want: "?\"hi\"\n?x + 1\nx = ?1\nif (x) a = 1 b = 2\nwhile (y) f(1)\n",
		},
		{
			name: "labels methods varargs strings calls",
			in:   "function t:m(a,...)\n::again::\ngoto again\nend\nlocal s = f\"hi\"..\"x\"\nlocal u = f{1,2}\nlocal w = (f)(1)\n",
			want: "function t:m(a, ...)\n  ::again::\n  goto again\nend\nlocal s = f\"hi\" .. \"x\"\nlocal u = f{1, 2}\nlocal w = (f)(1)\n",
		},
		{
			name: "comments blank lines and trailing whitespace",
			in:   "local x=1   \n   \nif true then\n-- comment  \n  -- indented\nend\nlocal y=2  -- tail  \n",
			want: "local x = 1\n\nif true then\n  -- comment  \n  -- indented\nend\nlocal y = 2 -- tail  \n",
		},
		{
			name: "unbalanced blocks best effort",
			in:   "if true do\nx=1\nend\nend\ny=2\n",
			want: "if true do\n  x = 1\nend\nend\ny = 2\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := FormatWhitespaceDocument([]byte(tc.in), false, Options{TabSize: 2, InsertSpaces: true})
			if err != nil {
				t.Fatalf("FormatWhitespaceDocument: %v", err)
			}
			got := applyEdits(tc.in, res.Edits)
			if got != tc.want {
				t.Fatalf("formatted:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestFormatDirectivesBOMAndCartTabs(t *testing.T) {
	// Nested include directive lines are preserved verbatim and resume context.
	in := "if true then\n  #include lib.lua  \nx=1\nend\n"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(in, res.Edits); got != "if true then\n  #include lib.lua  \n  x = 1\nend\n" {
		t.Fatalf("nested include formatted = %q", got)
	}
	// BOM on the first line with a directive keeps the directive untouched.
	bomIn := "\xEF\xBB\xBF#include lib.lua\nlocal x=1\n"
	res, err = FormatWhitespaceDocument([]byte(bomIn), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(bomIn, res.Edits); got != "\xEF\xBB\xBF#include lib.lua\nlocal x = 1\n" {
		t.Fatalf("BOM include formatted = %q", got)
	}
	// Cart tabs reset indentation; markers and non-code sections stay exact.
	cart := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nif true then\r\nx=1\r\n-->8\r\ny=2\r\nif y then\r\nz=3\r\nend\r\n__gfx__\r\n  preserve  \r\n"
	res, err = FormatWhitespaceDocument([]byte(cart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	want := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nif true then\r\n  x = 1\r\n-->8\r\ny = 2\r\nif y then\r\n  z = 3\r\nend\r\n__gfx__\r\n  preserve  \r\n"
	if got := applyEdits(cart, res.Edits); got != want {
		t.Fatalf("cart tab formatted = %q, want %q", got, want)
	}
	// Duplicate __lua__ regions format both payloads without touching delimiters.
	dup := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n__lua__\nb=2\n"
	res, err = FormatWhitespaceDocument([]byte(dup), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(dup, res.Edits); got != "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n__lua__\nb = 2\n" {
		t.Fatalf("duplicate lua formatted = %q", got)
	}
	// An ordinary "-->8" line that is not a tab marker is a normal comment line.
	nonMarker := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n  -->8\nlocal x=1\n"
	res, err = FormatWhitespaceDocument([]byte(nonMarker), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(nonMarker, res.Edits); got != "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n-->8\nlocal x = 1\n" {
		t.Fatalf("ordinary marker-like comment formatted = %q", got)
	}
}

func TestFormatMixedLineEndingsRangeAndBOM(t *testing.T) {
	// Each line keeps its own ending and final-newline state.
	in := "local x=1\r\nlocal y=2\nlocal z=3\rlocal w=4"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	want := "local x = 1\r\nlocal y = 2\nlocal z = 3\rlocal w = 4"
	if got := applyEdits(in, res.Edits); got != want {
		t.Fatalf("mixed endings = %q, want %q", got, want)
	}
	// Range with whitespace-only cursor line formats just that line, using full context.
	rIn := "if x then\n   \nlocal y=2\nend\n"
	res, err = FormatWhitespaceRange([]byte(rIn), false, Options{TabSize: 2, InsertSpaces: true}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(rIn, res.Edits); got != "if x then\n\nlocal y=2\nend\n" {
		t.Fatalf("blank range formatted = %q", got)
	}
	if len(res.Edits) != 1 || res.Edits[0].Span.Start != 10 || res.Edits[0].Span.End != 13 {
		t.Fatalf("blank range edits = %+v", res.Edits)
	}
	// Partial-line selection expands to whole touched lines and clamps at EOF.
	res, err = FormatWhitespaceRange([]byte(rIn), false, Options{TabSize: 2, InsertSpaces: true}, 2, 99)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(rIn, res.Edits); got != "if x then\n   \n  local y = 2\nend\n" {
		t.Fatalf("clamped range formatted = %q", got)
	}
	// Marker/directive lines in a range are skipped.
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x=1\n-->8\nlocal y=2\n"
	res, err = FormatWhitespaceRange([]byte(cart), true, Options{TabSize: 2, InsertSpaces: true}, 3, 5)
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits(cart, res.Edits); got != "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x = 1\n-->8\nlocal y=2\n" {
		t.Fatalf("cart range formatted = %q", got)
	}
	// Range starting past the last line yields no edits.
	res, err = FormatWhitespaceRange([]byte("local x=1\n"), false, Options{TabSize: 2, InsertSpaces: true}, 5, 6)
	if err != nil || len(res.Edits) != 0 {
		t.Fatalf("out-of-range format = %+v, %v", res, err)
	}
	// Default options: 2 spaces; BOM preserved on edited first line.
	res, err = FormatWhitespaceDocument([]byte("\xEF\xBB\xBFlocal  x=1\n"), false, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyEdits("\xEF\xBB\xBFlocal  x=1\n", res.Edits); got != "\xEF\xBB\xBFlocal x = 1\n" {
		t.Fatalf("default options formatted = %q", got)
	}
}

func TestFormatDirectiveBOMUnterminatedAndCartSafety(t *testing.T) {
	// Formatting must not turn code into a #include directive line.
	for _, in := range []string{
		"f(\n  # include + 1\n)\n",
		"f(\n  #include+1\n)\n",
		"local t = {\n  # include .. lib,\n}\n",
	} {
		res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
		if err != nil {
			t.Fatalf("directive safeguard format %q: %v", in, err)
		}
		got := applyEdits(in, res.Edits)
		if layout := NewLayout([]byte(got), false); len(layout.Code.Directives) != 0 {
			t.Fatalf("formatting created directive from %q: %q", in, got)
		}
		if !strings.Contains(got, "# include") {
			t.Fatalf("unary # spacing safeguard missing in %q", got)
		}
	}
	// BOM is preserved even on blank/whitespace-only or BOM-only files.
	for _, tc := range []struct{ in, want string }{
		{"\xEF\xBB\xBF\nlocal x=1\n", "\xEF\xBB\xBF\nlocal x = 1\n"},
		{"\xEF\xBB\xBF   \n-- c\n", "\xEF\xBB\xBF\n-- c\n"},
		{"\xEF\xBB\xBF", "\xEF\xBB\xBF"},
	} {
		res, err := FormatWhitespaceDocument([]byte(tc.in), false, Options{TabSize: 2, InsertSpaces: true})
		if err != nil {
			t.Fatalf("BOM format: %v", err)
		}
		if got := applyEdits(tc.in, res.Edits); got != tc.want {
			t.Fatalf("BOM format = %q, want %q", got, tc.want)
		}
	}
	// Trailing spaces inside unterminated tokens are token bytes, not
	// removable line whitespace.
	for _, tc := range []struct{ in, want string }{
		{"local s=\"abc   \nnext=1\n", "local s = \"abc   \nnext = 1\n"},
		{"local s=[[abc   ", "local s = [[abc   "},
		{"local x=1--[[unfinished   \nnext=1\n", "local x = 1 --[[unfinished   \nnext = 1\n"},
	} {
		res, err := FormatWhitespaceDocument([]byte(tc.in), false, Options{TabSize: 2, InsertSpaces: true})
		if err != nil {
			t.Fatalf("unterminated token format %q: %v", tc.in, err)
		}
		if got := applyEdits(tc.in, res.Edits); got != tc.want {
			t.Fatalf("unterminated token format = %q, want %q", got, tc.want)
		}
	}
	// Cart code lines must not become section delimiters or tab markers.
	delimCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = y ..\n  __lua__\n"
	res, err := FormatWhitespaceDocument([]byte(delimCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("delimiter guard format: %v", err)
	}
	got := applyEdits(delimCart, res.Edits)
	want := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = y ..\n  __lua__\n"
	if got != want {
		t.Fatalf("delimiter guard = %q, want %q", got, want)
	}
	if len(NewLayout([]byte(got), true).Cart.CodeRegions) != 1 {
		t.Fatalf("delimiter guard changed cart regions: %q", got)
	}

	markerCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n  -->8\nb=2\n"
	res, err = FormatWhitespaceDocument([]byte(markerCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("marker guard format: %v", err)
	}
	got = applyEdits(markerCart, res.Edits)
	want = "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n  -->8\nb = 2\n"
	if got != want {
		t.Fatalf("marker guard = %q, want %q", got, want)
	}
	if len(NewLayout([]byte(got), true).Cart.Tabs) != 1 {
		t.Fatalf("marker guard changed cart tabs: %q", got)
	}

	// Bare-CR loader normalization consumes the next line's first byte, which
	// must not expose a #include directive or a loader tab marker.
	bareCR := "local x = y +\r(# include + 1)\n"
	res, err = FormatWhitespaceDocument([]byte(bareCR), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("bare-CR directive format: %v", err)
	}
	got = applyEdits(bareCR, res.Edits)
	if got != "local x = y +\r(# include + 1)\n" {
		t.Fatalf("bare-CR directive safeguard = %q", got)
	}

	nulCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n  -->8\x00junk\nb=2\n"
	res, err = FormatWhitespaceDocument([]byte(nulCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("NUL marker format: %v", err)
	}
	got = applyEdits(nulCart, res.Edits)
	if !strings.Contains(got, "\n  -->8\x00junk\n") || len(NewLayout([]byte(got), true).Cart.Tabs) != 1 {
		t.Fatalf("NUL marker safeguard failed: %q", got)
	}

	bareCRCart := "pico-8 cartridge // http://www.pico-8.com\rversion 43\r__lua__\rif x then\r  -->8\ry=1\rend\r"
	res, err = FormatWhitespaceDocument([]byte(bareCRCart), true, Options{TabSize: 1, InsertSpaces: true})
	if err != nil {
		t.Fatalf("bare-CR cart marker format: %v", err)
	}
	got = applyEdits(bareCRCart, res.Edits)
	if len(NewLayout([]byte(got), true).Cart.Tabs) != 1 {
		t.Fatalf("bare-CR marker safeguard changed tabs: %q", got)
	}

	// An existing directive exposed by bare-CR byte consumption is not edited.
	existingDirective := "local x = y +\r(#include   lib.lua)\n"
	res, err = FormatWhitespaceDocument([]byte(existingDirective), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("bare-CR existing directive format: %v", err)
	}
	if got = applyEdits(existingDirective, res.Edits); got != existingDirective {
		t.Fatalf("existing exposed directive edited: %q", got)
	}

	// Consecutive bare CRs consume the empty line's CR, not the next content
	// line's first byte.
	consecutiveCR := "local x = y +\r\r# include + 1\n"
	res, err = FormatWhitespaceDocument([]byte(consecutiveCR), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("consecutive bare-CR directive format: %v", err)
	}
	got = applyEdits(consecutiveCR, res.Edits)
	if got != "local x = y +\r\r# include + 1\n" {
		t.Fatalf("consecutive bare-CR directive safeguard = %q", got)
	}
	if len(NewLayout([]byte(got), false).Code.Directives) != 0 {
		t.Fatalf("consecutive bare-CR formatting created a directive: %q", got)
	}

	consecutiveCRCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na\r\r  -->8\rb\nc\n"
	res, err = FormatWhitespaceDocument([]byte(consecutiveCRCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("consecutive bare-CR cart format: %v", err)
	}
	got = applyEdits(consecutiveCRCart, res.Edits)
	if len(NewLayout([]byte(got), true).Cart.Tabs) != 1 ||
		!strings.Contains(got, "\r  -->8\r") {
		t.Fatalf("consecutive bare-CR marker safeguard failed: %q", got)
	}

	bomCart := "\xEF\xBB\xBFpico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x=1\n__gfx__\n00\n"
	res, err = FormatWhitespaceDocument([]byte(bomCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("BOM cart format: %v", err)
	}
	got = applyEdits(bomCart, res.Edits)
	wantBOMCart := "\xEF\xBB\xBFpico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x = 1\n__gfx__\n00\n"
	if got != wantBOMCart {
		t.Fatalf("BOM cart formatted = %q, want %q", got, wantBOMCart)
	}
	if !NewLayout([]byte(got), true).Code.DirectiveLineSet[3] {
		t.Fatalf("BOM cart directive line not recognized")
	}

	staleDirective := "local x = y +\r \r# include + 1\n"
	res, err = FormatWhitespaceDocument([]byte(staleDirective), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("stale loader directive format: %v", err)
	}
	got = applyEdits(staleDirective, res.Edits)
	if got != "local x = y +\r\r# include + 1\n" {
		t.Fatalf("stale loader directive safeguard = %q", got)
	}
	if len(NewLayout([]byte(got), false).Code.Directives) != 0 {
		t.Fatalf("stale loader formatting created a directive: %q", got)
	}

	staleCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na\r \r  -->8\rb\nc\n"
	res, err = FormatWhitespaceDocument([]byte(staleCart), true, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatalf("stale loader cart format: %v", err)
	}
	got = applyEdits(staleCart, res.Edits)
	if len(NewLayout([]byte(got), true).Cart.Tabs) != 1 ||
		!strings.Contains(got, "\r  -->8\r") {
		t.Fatalf("stale loader marker safeguard failed: %q", got)
	}

	rangeDirective := "local x = y +\r \r#include   .. lib\n"
	res, err = FormatWhitespaceRange([]byte(rangeDirective), false, Options{TabSize: 2, InsertSpaces: true}, 1, 1)
	if err != nil {
		t.Fatalf("range loader directive format: %v", err)
	}
	got = applyEdits(rangeDirective, res.Edits)
	if len(NewLayout([]byte(got), false).Code.Directives) != 0 {
		t.Fatalf("range formatting created a directive: %q", got)
	}
	if len(res.Edits) != 0 {
		t.Fatalf("unsafe range edit should be dropped: %+v", res.Edits)
	}

	rangeCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na\r \r-->8\rb\nc\n"
	res, err = FormatWhitespaceRange([]byte(rangeCart), true, Options{TabSize: 2, InsertSpaces: true}, 1, 1)
	if err != nil {
		t.Fatalf("range loader cart format: %v", err)
	}
	got = applyEdits(rangeCart, res.Edits)
	if len(NewLayout([]byte(got), true).Cart.Tabs) != 1 {
		t.Fatalf("range formatting changed cart tabs: %q", got)
	}
}

func TestFormatLongTokensAreByteUntouched(t *testing.T) {
	in := "local s=[[multi\n  line   keep]]\nlocal c=--[[ long\n   comment ]]x\nlocal y=2--[[ inline ]]+3\n"
	res, err := FormatWhitespaceDocument([]byte(in), false, Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	want := "local s=[[multi\n  line   keep]]\nlocal c=--[[ long\n   comment ]]x\nlocal y = 2 --[[ inline ]] + 3\n"
	if got := applyEdits(in, res.Edits); got != want {
		t.Fatalf("long token formatting = %q, want %q", got, want)
	}
	// No edits target any byte on a long-token line.
	for _, e := range res.Edits {
		if e.Span.Start >= 0 && e.Span.Start < len("local s=[[multi\n  line   keep]]\nlocal c=--[[ long\n   comment ]]x\n") {
			t.Fatalf("edit touched long-token line: %+v", e)
		}
	}
}
