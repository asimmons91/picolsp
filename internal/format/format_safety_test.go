package format

import (
	"strings"
	"testing"
)

func TestFormatterPreservesLongTokenInteriorsAndMixedLineEndings(t *testing.T) {
	cases := []struct {
		name, in, want string
		opts           Options
	}{
		{
			name: "unix preserves long string CRLF interiors",
			in:   "local s=[[a\r\n  b]]\n",
			want: "local s = [[a\r\n  b]]\n",
			opts: Options{LineEndings: LineEndingsUnix},
		},
		{
			name: "mixed endings survive blank line collapse",
			in:   "local a=1\r\nlocal b=2\n\nlocal c=3\r\n",
			want: "local a = 1\r\nlocal b = 2\n\nlocal c = 3\r\n",
			opts: Options{},
		},
		{
			name: "mixed endings inside long strings stay raw",
			in:   "local s=[[a\n  b]]\r\nlocal x=1\n",
			want: "local s = [[a\n  b]]\r\nlocal x = 1\n",
			opts: Options{},
		},
		{
			name: "whitespace only keeps final newline",
			in:   "  \n",
			want: "\n",
			opts: Options{},
		},
		{
			name: "whitespace only without final newline",
			in:   "  ",
			want: "",
			opts: Options{},
		},
		{
			name: "BOM whitespace only keeps final newline",
			in:   "\xef\xbb\xbf  \n",
			want: "\xef\xbb\xbf\n",
			opts: Options{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := FormatDocument([]byte(tc.in), false, tc.opts)
			if err != nil {
				t.Fatalf("format: %v", err)
			}
			got := applyEdits(tc.in, res.Edits)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatterRangePreservesLongTokenInteriorsAndBytes(t *testing.T) {
	in := "function f()\r\nlocal s=[[a\r\n  b]]\r\nreturn s\r\nend\r\n"
	start := strings.Index(in, "local s")
	end := strings.Index(in, "return s")
	res, err := FormatRange([]byte(in), false, Options{}, start, end)
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "function f()\r\n  local s = [[a\r\n  b]]\r\nreturn s\r\nend\r\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	res, err = FormatRange([]byte("local x=1\nlocal y=2\n"), false, Options{}, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Edits) != 0 {
		t.Fatalf("partial selection changed bytes: %+v", res.Edits)
	}
}

func TestFormatterMalformedEOFWithTrailingNewline(t *testing.T) {
	in := "local x=1\nif broken then\n"
	got := formatSource(t, in, Options{})
	want := "local x = 1\nif broken then\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if again := formatSource(t, got, Options{}); again != got {
		t.Fatalf("not idempotent: %q -> %q", got, again)
	}
}

func TestFormatterRequireSortRespectsIgnoreDirectives(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			name: "ignore next protected statement stays in place",
			in:   "-- picolsp: ignore\nlocal Z=require(\"z\")\nlocal A=require(\"a\")\n",
			want: "-- picolsp: ignore\nlocal Z=require(\"z\")\nlocal A = require \"a\"\n",
		},
		{
			name: "ignore start/end region is not reordered",
			in:   "-- picolsp: ignore start\nlocal C=require(\"c\")\nlocal A=require(\"a\")\n-- picolsp: ignore end\nlocal D=require(\"d\")\nlocal B=require(\"b\")\n",
			want: "-- picolsp: ignore start\nlocal C=require(\"c\")\nlocal A=require(\"a\")\n-- picolsp: ignore end\nlocal B = require \"b\"\nlocal D = require \"d\"\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatSource(t, tc.in, Options{SortRequires: true})
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatterRequireSortCommentsAndShadowing(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			name: "trailing comments move with statements",
			in:   "local C=require(\"c\") -- c\nlocal A=require(\"a\") -- a\nlocal B=require(\"b\")\n",
			want: "local A = require \"a\" -- a\nlocal B = require \"b\"\nlocal C = require \"c\" -- c\n",
		},
		{
			name: "shadowed require is not sorted",
			in:   "local C=require(\"c\")\nlocal require=require(\"self\")\nlocal A=require(\"a\")\nlocal B=require(\"b\")\n",
			want: "local C = require \"c\"\nlocal require = require \"self\"\nlocal A = require \"a\"\nlocal B = require \"b\"\n",
		},
		{
			name: "standalone comment splits groups",
			in:   "local C=require(\"c\")\n-- keep\nlocal A=require(\"a\")\nlocal B=require(\"b\")\n",
			want: "local C = require \"c\"\n-- keep\nlocal A = require \"a\"\nlocal B = require \"b\"\n",
		},
		{
			name: "leading header stays at block start",
			in:   "-- header\nlocal C=require(\"c\")\nlocal A=require(\"a\")\n",
			want: "-- header\nlocal A = require \"a\"\nlocal C = require \"c\"\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatSource(t, tc.in, Options{SortRequires: true})
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatterStandaloneDirectiveLineUntouched(t *testing.T) {
	in := "#include lib.lua\nlocal x=1\n"
	res, err := FormatDocument([]byte(in), false, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "#include lib.lua\nlocal x = 1\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatterPreservesLongCommentInterior(t *testing.T) {
	in := "--[[a\r\n  b]]\n"
	res, err := FormatDocument([]byte(in), false, Options{LineEndings: LineEndingsWindows})
	if err != nil {
		t.Fatal(err)
	}
	got := applyEdits(in, res.Edits)
	want := "--[[a\r\n  b]]\r\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatterVerificationRejectsLongTokenMutation(t *testing.T) {
	if err := verifyFormattedOutput([]byte("local s=[[a\n  b]]\n"), []byte("local s = [[a\n   b]]\n"), Options{}); err == nil {
		t.Fatal("verification accepted changed long-string bytes")
	}
	if err := verifyFormattedOutput([]byte("local s=1\n"), []byte("local s=2\n"), Options{}); err == nil {
		t.Fatal("verification accepted changed numeric literal")
	}
	if err := verifyFormattedOutput([]byte("local s=1\n"), []byte("local s = 1"), Options{}); err == nil {
		t.Fatal("verification accepted changed final newline")
	}
}

func TestFormatterBlockNewlineGapsLoopsAndEmptyBlocks(t *testing.T) {
	opts := Options{BlockNewlineGaps: BlockGapsPreserve}
	cases := []struct{ in, want string }{
		{"while x do\n\ny = 1\n\nend\n", "while x do\n\n  y = 1\n\nend\n"},
		{"for i=1,3 do\n\ny = i\n\nend\n", "for i = 1, 3 do\n\n  y = i\n\nend\n"},
		{"repeat\n\ny = 1\n\nuntil x\n", "repeat\n\n  y = 1\n\nuntil x\n"},
		{"do\n\ny = 1\n\nend\n", "do\n\n  y = 1\n\nend\n"},
		{"if x then\n\nend\n", "if x then\n\nend\n"},
		{"while x do\n\nend\n", "while x do\n\nend\n"},
		{"local function f()\n\nend\n", "local function f()\n\nend\n"},
	}
	for _, tc := range cases {
		if got := formatSource(t, tc.in, opts); got != tc.want {
			t.Errorf("in %q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}
