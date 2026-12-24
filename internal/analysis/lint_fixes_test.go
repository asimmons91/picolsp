package analysis

import (
	"sort"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/lint"
)

func TestLintTypeCheckFixSkipsUnsafeParents(t *testing.T) {
	unsafe := []string{
		"local x=1\nlocal b = type(x == \"number\") == \"boolean\"\nprint(b)\n",
		"local x=1\nlocal s = type(x == \"number\") .. \"!\"\nprint(s)\n",
		"local x=1\nlocal b = not type(x == \"number\")\nprint(b)\n",
		"local x=1\ntype(x == \"number\")\n",
	}
	for _, src := range unsafe {
		u := lintTestUnit(src, nil)
		d := hasLintDiag(u, "type-check-inside-call")
		if d == nil {
			t.Fatalf("missing diagnostic for %q: %v", src, diagCodes(u))
		}
		if d.Fix != nil {
			t.Fatalf("unsafe fix offered for %q: %+v", src, d.Fix)
		}
	}
	safe := []string{
		"local x=1\nif type(x == \"number\") then print(1) end\n",
		"local x=1\nlocal b = type(x == \"number\")\nprint(b)\n",
		"local x=1\nprint(type(x == \"number\"))\n",
	}
	for _, src := range safe {
		u := lintTestUnit(src, nil)
		d := hasLintDiag(u, "type-check-inside-call")
		if d == nil || d.Fix == nil {
			t.Fatalf("safe fix missing for %q: d=%+v", src, d)
		}
	}
}

func TestLintRejectsMalformedAndMultiLineFixes(t *testing.T) {
	u := lintTestUnit("print(1 +)\n", nil)
	if d := hasLintDiag(u, "print-shorthand"); d != nil && d.Fix != nil {
		t.Fatalf("malformed print received fix: %+v", d.Fix)
	}
	u = lintTestUnit("local t={a=1, a=}\nprint(t)\n", nil)
	if d := hasLintDiag(u, "duplicate-keys"); d != nil && d.Fix != nil {
		t.Fatalf("malformed table received fix: %+v", d.Fix)
	}
	u = lintTestUnit("print([[\nfoo\n]])\n", nil)
	for _, code := range []string{"print-shorthand", "call-sugar-parens"} {
		if d := hasLintDiag(u, code); d != nil && d.Fix != nil {
			t.Fatalf("multi-line token received %s fix: %+v", code, d.Fix)
		}
	}
}

func TestLintUnusedFixesAvoidCaptureAndAnnotations(t *testing.T) {
	u := lintTestUnit("local x = 1\nprint(_x)\n", nil)
	if d := hasLintDiag(u, "unused-local"); d == nil || d.Fix != nil {
		t.Fatalf("unused-local capture fix = %+v (diag=%+v)", d, d)
	}
	u = lintTestUnit("local function f(x)\nprint(_x)\nend\nf(1)\n", nil)
	if d := hasLintDiag(u, "unused-parameter"); d == nil || d.Fix != nil {
		t.Fatalf("unused-parameter capture fix = %+v", d)
	}
	u = lintTestUnit("---@param value number\nlocal function f(value)\nend\nf(1)\n", nil)
	if d := hasLintDiag(u, "unused-parameter"); d == nil || d.Fix != nil {
		t.Fatalf("documented parameter fix = %+v", d)
	}
	u = lintTestUnit("---@class A\nlocal A={}\nfunction A:f()\nend\nprint(A)\n", func(c *config.Config) {
		c.Lint.UnusedParameterAllowUnusedSelf = false
	})
	if d := hasLintDiag(u, "unused-parameter"); d == nil || d.Fix != nil {
		t.Fatalf("implicit self fix = %+v", d)
	}
}

func TestLintAnnotationParamsScopesAndAssignments(t *testing.T) {
	u := lintTestUnit("---@generic T\n---@param x T\n---@return T\nlocal function id(x) return x end\nprint(id(1))\n", nil)
	if d := hasLintDiag(u, "unused-local"); d != nil {
		t.Fatalf("generic annotation parameter reported as local: %+v", d)
	}
	if d := hasLintDiag(u, "shadowed-local"); d != nil {
		t.Fatalf("generic annotation parameter reported shadowed: %+v", d)
	}

	u = lintTestUnit("local function f()\nlocal x=1\nprint(x)\nend\nlocal x=2\nprint(x)\nf()\n", nil)
	if d := hasLintDiag(u, "shadowed-local"); d != nil {
		t.Fatalf("later outer declaration reported as shadowing: %+v", d)
	}

	u = lintTestUnit("local function f() return 1, 2 end\nlocal a,b,c = 1, f()\nprint(a,b,c)\n", nil)
	if d := hasLintDiag(u, "unbalanced-assignments"); d != nil {
		t.Fatalf("multi-return assignment reported unbalanced: %+v", d)
	}
	u = lintTestUnit("local function f(...)\nlocal a,b,c = 1, ...\nprint(a,b,c)\nend\nf(1,2)\n", nil)
	if d := hasLintDiag(u, "unbalanced-assignments"); d != nil {
		t.Fatalf("multi-vararg assignment reported unbalanced: %+v", d)
	}

	u = lintTestUnit("local function f() end\nlocal function f() end\nprint(f)\n", nil)
	if d := hasLintDiag(u, "same-scope-redeclaration"); d == nil {
		t.Fatalf("local function redeclaration missing: %v", diagCodes(u))
	}

	u = lintTestUnit("while nil do\nprint(1)\nend\n", func(c *config.Config) {
		c.Lint.Preset = "strict"
	})
	if d := hasLintDiag(u, "constant-condition"); d == nil {
		t.Fatalf("while nil constant-condition missing: %v", diagCodes(u))
	}
}

func applyLintFixToString(t *testing.T, src string, fix *lint.Fix) string {
	t.Helper()
	if fix == nil {
		return src
	}
	edits := append([]lint.Edit(nil), fix.Edits...)
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].Span.Start != edits[j].Span.Start {
			return edits[i].Span.Start > edits[j].Span.Start
		}
		return edits[i].Span.End > edits[j].Span.End
	})
	buf := []byte(src)
	for _, ed := range edits {
		if ed.Span.Start < 0 || ed.Span.End < ed.Span.Start || ed.Span.End > len(buf) {
			t.Fatalf("invalid fix edit span %+v for source %q", ed, src)
		}
		buf = append(buf[:ed.Span.Start], append([]byte(ed.NewText), buf[ed.Span.End:]...)...)
	}
	return string(buf)
}

func TestLintCompoundFixDoesNotReportUnusedLocal(t *testing.T) {
	src := "local x=1\nx=x+1\nprint(x)\n"
	u := lintTestUnit(src, nil)
	d := hasLintDiag(u, "compound-assignment")
	if d == nil || d.Fix == nil {
		t.Fatalf("compound fix missing: %+v", d)
	}
	fixed := applyLintFixToString(t, src, d.Fix)
	if !strings.Contains(fixed, "x += 1") {
		t.Fatalf("compound fix result = %q", fixed)
	}
	u2 := lintTestUnit(fixed, nil)
	if d := hasLintDiag(u2, "unused-local"); d != nil {
		t.Fatalf("compound fix introduced unused-local: %+v", *d)
	}
}

func TestLintCRLFFixesNeverCorruptOriginBytes(t *testing.T) {
	// The unfolded-sign case crosses a CRLF normalization gap where the raw
	// CR is not represented in the flat text.
	critical := "local x = -\r\n1\r\nprint(x)\r\n"
	u := lintTestUnit(critical, nil)
	d := hasLintDiag(u, "unfolded-sign-literal")
	if d == nil {
		t.Fatalf("critical CRLF unfolded-sign diagnostic missing: %v", diagCodes(u))
	}
	if d.Fix == nil {
		t.Fatalf("critical CRLF unfolded-sign fix missing: %+v", u.Diagnostics)
	}
	if got := applyLintFixToString(t, critical, d.Fix); got != "local x = -1\r\nprint(x)\r\n" {
		t.Fatalf("critical CRLF unfolded-sign fix = %q", got)
	}
	// A gap that spans a whitespace line-content byte and a CRLF segment is
	// rejected rather than mapped corruptly.
	if u2 := lintTestUnit("local x = - \r\n1\r\nprint(x)\r\n", nil); u2 != nil {
		if d2 := hasLintDiag(u2, "unfolded-sign-literal"); d2 != nil && d2.Fix != nil {
			t.Fatalf("multi-segment CRLF sign fix should be rejected: %+v", *d2.Fix)
		}
	}

	cases := []struct {
		code string
		src  string
	}{
		{"almost-swapped", "local a,b=1,2\r\na=b\r\nb=a\r\nprint(a,b)\r\n"},
		{"type-check-inside-call", "local x=1\r\nlocal b = type(x == \"number\")\r\nprint(b)\r\n"},
		{"suspicious-reverse-loop", "local t={1,2}\r\nfor i=#t,1 do\r\nprint(i)\r\nend\r\n"},
		{"compound-assignment", "local x=1\r\nx=x+1\r\nprint(x)\r\n"},
		{"list-append-idiom", "local t={}\r\nlocal v=1\r\nt[#t+1]=v\r\nprint(t,v)\r\n"},
		{"print-shorthand", "print(1)\r\n"},
		{"unfolded-sign-literal", "local x = -\r\n1\r\nprint(x)\r\n"},
		{"call-sugar-parens", "local function f(s) end\r\nf(\"x\")\r\n"},
		{"unused-local", "local x=1\r\nprint(1)\r\n"},
		{"unused-parameter", "local function f(x) end\r\nf(1)\r\n"},
	}
	for _, tc := range cases {
		u := lintTestUnit(tc.src, nil)
		d := hasLintDiag(u, tc.code)
		if d == nil {
			t.Fatalf("%s CRLF diagnostic missing: %v", tc.code, diagCodes(u))
		}
		if d.Fix == nil {
			continue
		}
		got := applyLintFixToString(t, tc.src, d.Fix)
		for i := 0; i < len(got); i++ {
			if got[i] == '\r' && (i+1 >= len(got) || got[i+1] != '\n') {
				t.Fatalf("%s CRLF fix corrupted origin bytes: %q", tc.code, got)
			}
		}
		u2 := lintTestUnit(got, nil)
		if sd := hasLintDiag(u2, "syntax-error"); sd != nil {
			t.Fatalf("%s CRLF fix produced syntax error %q: %+v", tc.code, got, *sd)
		}
	}
}

func TestLintFixAllTracksPerEditDeltas(t *testing.T) {
	u := lintTestUnit("local x=1\nx=x+1\nprint(x)\n", nil)
	fix := u.LintFixAll["file:///tmp/lint_test.lua"]
	if fix == nil || len(fix.Edits) == 0 {
		t.Fatalf("fix all missing: %+v", u.LintFixAll)
	}
	if len(fix.EditDeltas) != len(fix.Edits) {
		t.Fatalf("edit deltas = %v, edits = %d", fix.EditDeltas, len(fix.Edits))
	}
}
