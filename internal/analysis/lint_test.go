package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/types"
)

func testConfigNoLint() config.Config {
	cfg := config.Default()
	cfg.Lint.Preset = "off"
	return cfg
}

func lintTestUnit(src string, mutate func(*config.Config)) *Unit {
	cfg := config.Default()
	if mutate != nil {
		mutate(&cfg)
	}
	uri := "file:///tmp/lint_test.lua"
	return Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: "/tmp/lint_test.lua", Data: []byte(src)}, nil, cfg)
}

func hasLintDiag(u *Unit, code string) *Diagnostic {
	for i := range u.Diagnostics {
		if u.Diagnostics[i].Code == code {
			return &u.Diagnostics[i]
		}
	}
	return nil
}

func TestLintRecommendedRules(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code string
		fix  bool
	}{
		{"almost-swapped", "local a,b=1,2\na=b\nb=a\nprint(a,b)\n", "almost-swapped", true},
		{"duplicate-keys", "local t={a=1,[\"a\"]=2}\nprint(t)\n", "duplicate-keys", false},
		{"constant-table-comparison", "local x={}\nif x == {} then print(1) end\n", "constant-table-comparison", false},
		{"if-same-then-else", "local x=1\nif x then x=2 elseif x then x=2 end\nprint(x)\n", "if-same-then-else", false},
		{"ifs-same-cond", "local x=1\nif x then x=2 elseif x then x=3 end\nprint(x)\n", "ifs-same-cond", false},
		{"type-check-inside-call", "local x=1\nif type(x == \"number\") then print(1) end\n", "type-check-inside-call", true},
		{"suspicious-reverse-loop", "local t={1,2}\nfor i=#t,1 do print(i) end\n", "suspicious-reverse-loop", true},
		{"unbalanced-assignments", "local a,b,c=1\nprint(a,b,c)\n", "unbalanced-assignments", false},
		{"unreachable-code", "local function f()\nreturn 1\nprint(2)\nend\nf()\n", "unreachable-code", false},
		{"same-scope-redeclaration", "local x=1\nlocal x=2\nprint(x)\n", "same-scope-redeclaration", false},
		{"and-or-fallback", "---@type boolean\nlocal flag=false\nlocal v = 1 and flag or 2\nprint(v)\n", "and-or-fallback", false},
		{"empty-if", "local x=1\nif x then\nend\nprint(x)\n", "empty-if", false},
		{"empty-loop", "while false do end\n", "empty-loop", false},
		{"conflicting-callbacks", "function _update() end\nfunction _update60() end\n", "conflicting-callbacks", false},
		{"non-global-callback", "local function _draw() end\n", "non-global-callback", false},
		{"must-use-call", "btn(0)\n", "must-use-call", false},
		{"unused-local", "local x=1\nprint(1)\n", "unused-local", true},
		{"unused-parameter", "local function f(x) end\nf(1)\n", "unused-parameter", true},
		{"shadowed-local", "local x=1\nlocal function f()\nlocal x=2\nprint(x)\nend\nf()\n", "shadowed-local", false},
		{"compound-assignment", "local x=1\nx=x+1\nprint(x)\n", "compound-assignment", true},
		{"list-append-idiom", "local t={}\nlocal v=1\nt[#t+1]=v\nprint(t,v)\n", "list-append-idiom", true},
		{"print-shorthand", "print(1)\n", "print-shorthand", true},
		{"unfolded-sign-literal", "local x=- 3\nprint(x)\n", "unfolded-sign-literal", true},
		{"call-sugar-parens", "local function f(s) end\nf(\"x\")\n", "call-sugar-parens", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := lintTestUnit(tc.src, nil)
			d := hasLintDiag(u, tc.code)
			if d == nil {
				t.Fatalf("missing %s; diagnostics=%+v", tc.code, diagCodes(u))
			}
			if tc.fix && d.Fix == nil {
				t.Fatalf("%s ignored; no fix; message=%q", tc.code, d.Message)
			}
			if tc.fix && d.Fix != nil {
				if d.Fix.Title == "" || len(d.Fix.Edits) == 0 {
					t.Fatalf("invalid fix: %+v", d.Fix)
				}
				if strings.Contains(tc.code, "compound") || tc.code == "print-shorthand" || tc.code == "call-sugar-parens" || tc.code == "unfolded-sign-literal" || tc.code == "list-append-idiom" || tc.code == "almost-swapped" {
					if d.Fix.TokenDelta >= 0 {
						t.Fatalf("token-saving fix delta = %d", d.Fix.TokenDelta)
					}
				}
			}
		})
	}
}

func TestLintStrictRules(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code string
		opt  func(*config.Config)
	}{
		{"unscoped-global-write", "x=1\nprint(x)\n", "unscoped-global-write", nil},
		{"misspelled-global", "prnt(\"x\")\n", "misspelled-global", nil},
		{"shadowed-builtin", "local print=1\nprint(print)\n", "shadowed-builtin", nil},
		{"callback-typo", "function _updat() end\n", "callback-typo", nil},
		{"self-comparison", "local x=1\nif x==x then print(1) end\n", "self-comparison", nil},
		{"constant-condition", "if true then print(1) end\n", "constant-condition", nil},
		{"cyclomatic-complexity", "local function f(a)\nif a then a=1 end\nreturn a\nend\nprint(f(1))\n", "cyclomatic-complexity", func(c *config.Config) { c.Lint.CyclomaticMaximumComplexity = 1 }},
		{"parenthese-conditions", "local x=1\nif (x) then print(1) end\n", "parenthese-conditions", nil},
		{"multiple-statements", "print(1) print(2)\n", "multiple-statements", nil},
		{"mixed-table", "local t={1,a=2}\nprint(t)\n", "mixed-table", nil},
		{"unnecessary-string-escape", "local s='a\\\"b'\nprint(s)\n", "unnecessary-string-escape", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := lintTestUnit(tc.src, func(c *config.Config) {
				c.Lint.Preset = "strict"
				if tc.opt != nil {
					tc.opt(c)
				}
			})
			if d := hasLintDiag(u, tc.code); d == nil {
				t.Fatalf("missing %s; diagnostics=%+v", tc.code, diagCodes(u))
			}
		})
	}
}

func diagCodes(u *Unit) []string {
	var out []string
	for _, d := range u.Diagnostics {
		out = append(out, d.Code)
	}
	return out
}

func TestLintOptionsAndSeverityOverrides(t *testing.T) {
	// commentsCount default false flags comment-only empty blocks; true keeps them.
	src := "local x=1\nif x then\n-- intentionally empty\nend\nwhile false do\n-- wait\nend\n"
	u := lintTestUnit(src, nil)
	if d := hasLintDiag(u, "empty-if"); d == nil {
		t.Fatalf("empty-if with comments default false missing: %+v", diagCodes(u))
	}
	if d := hasLintDiag(u, "empty-loop"); d == nil {
		t.Fatalf("empty-loop with comments default false missing: %+v", diagCodes(u))
	}
	u = lintTestUnit(src, func(c *config.Config) {
		c.Lint.EmptyIfCommentsCount = true
		c.Lint.EmptyLoopCommentsCount = true
	})
	if d := hasLintDiag(u, "empty-if"); d != nil {
		t.Fatalf("empty-if commentsCount=true still reported: %+v", d)
	}
	if d := hasLintDiag(u, "empty-loop"); d != nil {
		t.Fatalf("empty-loop commentsCount=true still reported: %+v", d)
	}

	// allowUnusedSelf false enables unused self.
	u = lintTestUnit("---@class A\nlocal A={}\nfunction A:f()\nend\nprint(A)\n", func(c *config.Config) {
		c.Lint.UnusedParameterAllowUnusedSelf = false
	})
	if d := hasLintDiag(u, "unused-parameter"); d == nil {
		t.Fatalf("unused self with allowUnusedSelf=false missing: %+v", diagCodes(u))
	}
	u = lintTestUnit("---@class A\nlocal A={}\nfunction A:f()\nend\nprint(A)\n", nil)
	if d := hasLintDiag(u, "unused-parameter"); d != nil && strings.Contains(d.Message, "'self'") {
		t.Fatalf("unused self reported by default: %+v", d)
	}

	// Preset off disables rules; severity override re-enables and can change severity.
	u = lintTestUnit("print(1)\n", func(c *config.Config) { c.Lint.Preset = "off" })
	if d := hasLintDiag(u, "print-shorthand"); d != nil {
		t.Fatalf("preset off still reported lint: %+v", d)
	}
	u = lintTestUnit("print(1)\n", func(c *config.Config) {
		c.Lint.Preset = "off"
		c.Diagnostics.Severities["print-shorthand"] = "warning"
	})
	d := hasLintDiag(u, "print-shorthand")
	if d == nil || d.Severity != "warning" {
		t.Fatalf("severity override did not enable rule at preset off: %+v", d)
	}
	// Strict enables deprecated warning default; explicit override wins.
	dep := "---@deprecated use newf\nlocal function oldf() end\nprint(oldf)\n"
	u = lintTestUnit(dep, func(c *config.Config) { c.Lint.Preset = "strict" })
	if d := hasLintDiag(u, "deprecated"); d == nil || d.Severity != "warning" {
		t.Fatalf("strict deprecated = %+v", d)
	}
	u = lintTestUnit(dep, func(c *config.Config) {
		c.Lint.Preset = "strict"
		c.Diagnostics.Severities["deprecated"] = "off"
	})
	if d := hasLintDiag(u, "deprecated"); d != nil {
		t.Fatalf("deprecated override off ignored: %+v", d)
	}

	// call-sugar-parens is gated by formatter.callParentheses.
	src = "local function f(s) end\nf(\"x\")\n"
	u = lintTestUnit(src, func(c *config.Config) { c.Formatter.CallParentheses = "always" })
	if d := hasLintDiag(u, "call-sugar-parens"); d != nil {
		t.Fatalf("call-sugar-parens emitted when formatter always re-parenthesizes: %+v", d)
	}
	u = lintTestUnit(src, func(c *config.Config) { c.Formatter.CallParentheses = "input" })
	if d := hasLintDiag(u, "call-sugar-parens"); d == nil {
		t.Fatalf("call-sugar-parens missing under formatter input: %+v", diagCodes(u))
	}

	// Suppression directives cover lint codes.
	suppressed := "---@diagnostic disable-next-line: print-shorthand\nprint(1)\n"
	u = lintTestUnit(suppressed, nil)
	if d := hasLintDiag(u, "print-shorthand"); d != nil {
		t.Fatalf("disable-next-line did not suppress lint: %+v", d)
	}
	u = lintTestUnit("---@diagnostic disable: all\nprint(1)\n", nil)
	if d := hasLintDiag(u, "print-shorthand"); d != nil {
		t.Fatalf("disable all did not suppress lint: %+v", d)
	}
}

func lintTestUnitWithMeta(t *testing.T, metaSrc, src string, mutate func(*config.Config)) *Unit {
	t.Helper()
	env, metaDiags := types.BuildEnvironment(catalog.Default(), []types.MetaSource{{
		URI: "file:///tmp/lint_meta.lua", Source: []byte(metaSrc),
	}})
	if len(metaDiags) != 0 {
		t.Fatalf("meta diagnostics = %+v", metaDiags)
	}
	cfg := config.Default()
	if mutate != nil {
		mutate(&cfg)
	}
	uri := "file:///tmp/lint_test.lua"
	return AnalyzeWithOptions(assembly.Root{
		Kind: assembly.RootStandalone, URI: uri, Path: "/tmp/lint_test.lua", Data: []byte(src),
	}, nil, cfg, Options{MetaEnv: env})
}

func lintDiagsWithCode(u *Unit, code string) []Diagnostic {
	var out []Diagnostic
	for _, d := range u.Diagnostics {
		if d.Code == code {
			out = append(out, d)
		}
	}
	return out
}

func strictLintConfig(c *config.Config) { c.Lint.Preset = "strict" }

func TestLintCompoundReadsAndFieldChainBases(t *testing.T) {
	u := lintTestUnit("local x = 1\nx += 1\nprint(x)\n", nil)
	if d := hasLintDiag(u, "unused-local"); d != nil {
		t.Fatalf("compound assignment target reported unused: %+v", *d)
	}

	u = lintTestUnit("local t = {}\nt.x = 1\nprint(1)\n", nil)
	if d := hasLintDiag(u, "unused-local"); d != nil {
		t.Fatalf("field-chain base reported unused: %+v", *d)
	}

	u = lintTestUnit("blob.x = 1\n", func(c *config.Config) { c.Lint.Preset = "strict" })
	if d := hasLintDiag(u, "unscoped-global-write"); d != nil {
		t.Fatalf("field-chain base reported unscoped global write: %+v", *d)
	}
}

func TestLintFunctionAssignmentPreservesDeclarationCategory(t *testing.T) {
	u := lintTestUnit("local function f(x)\n  x = function() return 1 end\nend\nf(1)\n", nil)
	if d := hasLintDiag(u, "unused-parameter"); d == nil || !strings.Contains(d.Message, "'x'") {
		t.Fatalf("assigned parameter not reported unused-parameter: %v", diagCodes(u))
	}
	if d := hasLintDiag(u, "unused-local"); d != nil && strings.Contains(d.Message, "'x'") {
		t.Fatalf("assigned parameter reported unused-local: %+v", *d)
	}

	u = lintTestUnit("for i=1,3 do\n  i = function() return 1 end\nend\n", nil)
	if u.LintContext == nil || u.LintContext.Facts == nil {
		t.Fatal("missing lint facts")
	}
	found := false
	for _, b := range u.LintContext.Facts.Bindings {
		if b.Name == "i" && b.BaseKind == "loop-variable" && b.IsLoopVariable {
			found = true
		}
	}
	if !found {
		t.Fatalf("loop variable facts lost declaration category: %+v", u.LintContext.Facts.Bindings)
	}
}

func TestLintFunctionStmtTargetsAreWrites(t *testing.T) {
	u := lintTestUnit("local f\nfunction f() end\n", nil)
	if d := hasLintDiag(u, "unused-local"); d == nil || !strings.Contains(d.Message, "'f'") {
		t.Fatalf("local function statement target not treated as write: %v", diagCodes(u))
	}
	u = lintTestUnit("local f\nf = function() end\n", nil)
	if d := hasLintDiag(u, "unused-local"); d == nil || !strings.Contains(d.Message, "'f'") {
		t.Fatalf("plain assignment control did not report unused-local: %v", diagCodes(u))
	}
	u = lintTestUnit("function helper() end\n", func(c *config.Config) { c.Lint.Preset = "strict" })
	if d := hasLintDiag(u, "unscoped-global-write"); d == nil || !strings.Contains(d.SpanText("function helper() end"), "helper") {
		t.Fatalf("global function declaration not treated as write: %v", diagCodes(u))
	}
}

func (d Diagnostic) SpanText(src string) string {
	if d.Span.Start < 0 || d.Span.End < d.Span.Start || d.Span.End > len(src) {
		return ""
	}
	return src[d.Span.Start:d.Span.End]
}

func TestLintBuiltinShadowingResolution(t *testing.T) {
	u := lintTestUnit("local t={print=1}\nprint(\"hi\")\n", nil)
	if d := hasLintDiag(u, "print-shorthand"); d == nil {
		t.Fatalf("table key print suppressed print-shorthand: %v", diagCodes(u))
	}

	src := "local function f(print)\n  print(\"inside\")\nend\nprint(\"top\")\nf(1)\n"
	u = lintTestUnit(src, nil)
	var spans []string
	for _, d := range lintDiagsWithCode(u, "print-shorthand") {
		spans = append(spans, src[d.Span.Start:d.Span.End])
	}
	if len(spans) != 1 || !strings.HasPrefix(spans[0], "print(\"top\")") {
		t.Fatalf("parameter print shadowing scope wrong: %v", spans)
	}

	src = "local function f(add)\n  local t={}\n  t[#t+1]=1\n  return t\nend\nlocal s={}\ns[#s+1]=2\nprint(s)\nf(nil)\n"
	u = lintTestUnit(src, nil)
	listDiags := lintDiagsWithCode(u, "list-append-idiom")
	if len(listDiags) != 1 || !strings.Contains(src[listDiags[0].Span.Start:listDiags[0].Span.End], "s[#s+1]") {
		t.Fatalf("parameter add shadowing scope wrong: %+v", listDiags)
	}

	u = lintTestUnit("local t={add=1}\nlocal s={}\ns[#s+1]=2\nprint(t,s)\n", nil)
	if d := hasLintDiag(u, "list-append-idiom"); d == nil {
		t.Fatalf("table field add suppressed list-append-idiom: %v", diagCodes(u))
	}
}

func TestLintMetaGlobalsProjection(t *testing.T) {
	u := lintTestUnitWithMeta(t, "---@meta\nscore = 0\n", "score = 1\nprint(score)\n", strictLintConfig)
	if d := hasLintDiag(u, "unscoped-global-write"); d != nil {
		t.Fatalf("meta-declared global reported unscoped write: %+v", *d)
	}

	u = lintTestUnitWithMeta(t, "---@meta\nscore = 0\n", "local x = 1\nscor = 1\nprint(x)\n", strictLintConfig)
	d := hasLintDiag(u, "misspelled-global")
	if d == nil || !strings.Contains(d.Message, "score") {
		t.Fatalf("meta global missing from misspelled write candidates: %+v", u.Diagnostics)
	}
	u = lintTestUnitWithMeta(t, "---@meta\nscore = 0\n", "print(scor)\n", strictLintConfig)
	d = hasLintDiag(u, "misspelled-global")
	if d == nil || !strings.Contains(d.Message, "score") {
		t.Fatalf("meta global missing from misspelled read candidates: %+v", u.Diagnostics)
	}

	u = lintTestUnitWithMeta(t, "---@meta\nfunction add() end\n", "local t={}\nt[#t+1]=1\nprint(t)\n", strictLintConfig)
	if d := hasLintDiag(u, "list-append-idiom"); d != nil {
		t.Fatalf("meta override of add ignored: %+v", *d)
	}
}

func TestLintShadowedBuiltinSkipsMembers(t *testing.T) {
	for _, src := range []string{
		"local t={print=function() end}\nprint(t)\n",
		"local t={}\nfunction t:print() end\nprint(t)\n",
	} {
		u := lintTestUnit(src, strictLintConfig)
		if d := hasLintDiag(u, "shadowed-builtin"); d != nil && strings.Contains(d.Message, "'print'") {
			t.Fatalf("table member print flagged as shadowing builtin for %q: %+v", src, *d)
		}
	}
	u := lintTestUnit("local print=function() end\nprint(print)\n", strictLintConfig)
	if d := hasLintDiag(u, "shadowed-builtin"); d == nil {
		t.Fatalf("local value binding print not reported: %v", diagCodes(u))
	}
}

func TestLintCallbackUncertaintyAndLocals(t *testing.T) {
	for _, src := range []string{
		"local t={_draw=function() end}\nprint(t)\n",
		"local t={}\nt._draw=function() end\nprint(t)\n",
	} {
		u := lintTestUnit(src, nil)
		if hasLintDiag(u, "non-global-callback") == nil {
			t.Fatalf("missing non-global-callback for %q: %v", src, diagCodes(u))
		}
	}
	for _, src := range []string{
		"local t={_draw=1}\nprint(t)\n",
		"local _draw=1\nprint(_draw)\n",
	} {
		u := lintTestUnit(src, nil)
		if d := hasLintDiag(u, "non-global-callback"); d != nil {
			t.Fatalf("non-function callback flagged for %q: %+v", src, *d)
		}
	}

	u := lintTestUnit("local _update\nfunction _update() end\nfunction _update60() end\n", strictLintConfig)
	if d := hasLintDiag(u, "conflicting-callbacks"); d != nil {
		t.Fatalf("local-shadowed callback treated as global conflict: %+v", *d)
	}
	u = lintTestUnit("local _updat\nfunction _updat() end\n", strictLintConfig)
	if d := hasLintDiag(u, "callback-typo"); d != nil {
		t.Fatalf("local-shadowed callback typo reported: %+v", *d)
	}
	u = lintTestUnit("function _updat() end\n", strictLintConfig)
	if d := hasLintDiag(u, "callback-typo"); d == nil {
		t.Fatalf("global callback typo missing: %v", diagCodes(u))
	}
}

func TestLintMisspelledGlobalScopeAndWrites(t *testing.T) {
	u := lintTestUnit("local function f()\n  local score=1\n  return score\nend\nlocal function g()\n  print(scor)\nend\nf()\ng()\n", strictLintConfig)
	if d := hasLintDiag(u, "misspelled-global"); d != nil {
		t.Fatalf("out-of-scope sibling local suggested: %+v", *d)
	}
	u = lintTestUnit("local t={score=1}\nprint(scor)\nprint(t)\n", strictLintConfig)
	if d := hasLintDiag(u, "misspelled-global"); d != nil {
		t.Fatalf("table field suggested: %+v", *d)
	}
	src := "local player=0\nplyer=2\nprint(player)\n"
	u = lintTestUnit(src, strictLintConfig)
	d := hasLintDiag(u, "misspelled-global")
	if d == nil || !strings.Contains(d.Message, "player") || src[d.Span.Start:d.Span.End] != "plyer" {
		t.Fatalf("write typo not diagnosed: %+v", u.Diagnostics)
	}
}

func TestLintListAppendFixPreservesSemantics(t *testing.T) {
	unsafe := []string{
		"local t={}\nlocal function f() return 1, 2 end\nt[#t+1]=f()\nprint(t)\n",
		"local function g(...)\n  local t={}\n  t[#t+1]=...\n  return t\nend\nprint(g(1))\n",
		"local t={}\nlocal function mutate() t[1]=9 return 1 end\nt[#t+1]=mutate()\nprint(t)\n",
	}
	for _, src := range unsafe {
		u := lintTestUnit(src, nil)
		d := hasLintDiag(u, "list-append-idiom")
		if d == nil {
			t.Fatalf("missing list-append diagnostic for %q: %v", src, diagCodes(u))
		}
		if d.Fix != nil {
			t.Fatalf("unsafe list-append fix offered for %q: %+v", src, *d.Fix)
		}
	}
	u := lintTestUnit("local t={}\nlocal v=1\nt[#t+1]=v\nprint(t,v)\n", nil)
	d := hasLintDiag(u, "list-append-idiom")
	if d == nil || d.Fix == nil {
		t.Fatalf("safe list-append fix missing: %+v", d)
	}
}

func TestLintIfSameThenElseShorthandBoundaries(t *testing.T) {
	src := "local a,c,d=1,1,1\nif c then\n  if (a) print(1)\n  print(2)\nelseif d then\n  if (a) print(1) print(2)\nend\n"
	u := lintTestUnit(src, nil)
	if d := hasLintDiag(u, "if-same-then-else"); d != nil {
		t.Fatalf("shorthand line boundary false positive: %+v", *d)
	}
}

func TestLintShadowedLocalParamsAndLoopVars(t *testing.T) {
	u := lintTestUnit("local function f(x)\n  local x=2\n  print(x)\nend\nf(1)\n", nil)
	if d := hasLintDiag(u, "shadowed-local"); d == nil || !strings.Contains(d.Message, "'x'") {
		t.Fatalf("body local shadowing parameter missing: %v", diagCodes(u))
	}
	u = lintTestUnit("for i=1,3 do\n  local i=2\n  print(i)\nend\n", nil)
	if d := hasLintDiag(u, "shadowed-local"); d == nil || !strings.Contains(d.Message, "'i'") {
		t.Fatalf("body local shadowing loop variable missing: %v", diagCodes(u))
	}
}

func TestLintMultipleStatementsAllowedOneLineIf(t *testing.T) {
	u := lintTestUnit("local function f(x)\n  if x then return end print(2)\nend\nf(1)\n", strictLintConfig)
	d := hasLintDiag(u, "multiple-statements")
	if d == nil || !strings.Contains(d.Message, "multiple statements on one line") {
		t.Fatalf("trailing statement after allowed one-line if not diagnosed: %+v", u.Diagnostics)
	}
	u = lintTestUnit("local function f(x)\n  if x then return end\nend\nf(1)\n", strictLintConfig)
	if d := hasLintDiag(u, "multiple-statements"); d != nil {
		t.Fatalf("lone allowed one-line if diagnosed: %+v", *d)
	}
}

func TestLintDuplicateKeysUnaryAndLongString(t *testing.T) {
	u := lintTestUnit("local t={[-1]=1,[- 1]=2,[ [[a]] ]=1,a=2}\nprint(t)\n", nil)
	diags := lintDiagsWithCode(u, "duplicate-keys")
	if len(diags) != 2 {
		t.Fatalf("duplicate-keys diagnostics = %d, want 2: %+v", len(diags), u.Diagnostics)
	}
	msgs := diags[0].Message + "|" + diags[1].Message
	if !strings.Contains(msgs, "-1") || !strings.Contains(msgs, "a") {
		t.Fatalf("duplicate key normalization wrong: %s", msgs)
	}
}

func TestLintSelfComparisonNaN(t *testing.T) {
	src := "local x=1\nif x~=x then print(x) end\n"
	u := lintTestUnit(src, strictLintConfig)
	if d := hasLintDiag(u, "self-comparison"); d != nil {
		t.Fatalf("x ~= x NaN guard flagged: %+v", *d)
	}
	u = lintTestUnit("local x=1\nif x==x then print(x) end\n", strictLintConfig)
	d := hasLintDiag(u, "self-comparison")
	if d == nil || !strings.Contains(d.Message, "except NaN") {
		t.Fatalf("x == x message not NaN-aware: %+v", d)
	}
}

func TestLintCyclomaticQualifiedFunctionName(t *testing.T) {
	src := "local t={}\nfunction t:foo(a)\n  if a then a=1 end\n  return a\nend\nprint(t)\n"
	u := lintTestUnit(src, func(c *config.Config) {
		c.Lint.Preset = "strict"
		c.Lint.CyclomaticMaximumComplexity = 1
	})
	d := hasLintDiag(u, "cyclomatic-complexity")
	if d == nil || !strings.Contains(d.Message, "function t:foo has cyclomatic complexity") {
		t.Fatalf("qualified function name wrong: %+v", d)
	}
}

func TestLintRecommendedFalsePositives(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code string
	}{
		{"shorthand condition is not redundant parens", "local x=1\nif (x) print(x)\n", "parenthese-conditions"},
		{"shorthand line is not multiple statements", "local x=1\nif (x) x=2 x=3\nprint(x)\n", "multiple-statements"},
		{"non-commutative compound shape", "local x=1\nx=2+x\nprint(x)\n", "compound-assignment"},
		{"shadowed print is not builtin shorthand", "local function f(print)\nprint(1)\nend\nf(print)\n", "print-shorthand"},
		{"truthy and-or fallback", "local flag=1\nlocal v = 1 and flag or 2\nprint(v)\n", "and-or-fallback"},
		{"underscore unused ignored", "local _x=1\nprint(1)\n", "unused-local"},
		{"normal ascending loop", "for i=1,3 do print(i) end\n", "suspicious-reverse-loop"},
		{"unused parameter read", "local function f(x)\nprint(x)\nend\nf(1)\n", "unused-parameter"},
		{"non-duplicate table keys", "local t={a=1,b=2,[3]=\"x\",\"y\"}\nprint(t)\n", "duplicate-keys"},
		{"call with multiple args not sugar", "local function f(a,b) end\nf(\"x\", 2)\n", "call-sugar-parens"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, preset := range []string{"recommended", "strict"} {
				u := lintTestUnit(tc.src, func(c *config.Config) { c.Lint.Preset = preset })
				if d := hasLintDiag(u, tc.code); d != nil {
					t.Fatalf("preset %s unexpected %s: %+v", preset, tc.code, *d)
				}
			}
		})
	}
}
