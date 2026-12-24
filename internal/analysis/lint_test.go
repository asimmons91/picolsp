package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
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
