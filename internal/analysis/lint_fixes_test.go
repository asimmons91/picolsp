package analysis

import (
	"testing"

	"github.com/asimmons91/picolsp/internal/config"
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
