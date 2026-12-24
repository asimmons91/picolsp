package lint

import "testing"

func TestRuleCatalogMetadata(t *testing.T) {
	if len(Rules) != 35 {
		t.Fatalf("rule count = %d, want 35", len(Rules))
	}
	seen := map[string]bool{}
	for _, r := range Rules {
		if seen[r.Code] {
			t.Fatalf("duplicate rule code %q", r.Code)
		}
		seen[r.Code] = true
		if !IsLintCode(r.Code) {
			t.Fatalf("IsLintCode(%q) = false", r.Code)
		}
		if _, ok := RuleMetaFor(r.Code); !ok {
			t.Fatalf("RuleMetaFor(%q) missing", r.Code)
		}
		if r.Preset != "recommended" && r.Preset != "strict" {
			t.Fatalf("%s preset = %q", r.Code, r.Preset)
		}
		if r.Fixable && !r.AutoFixable && r.TokenSaving {
			t.Fatalf("%s token-saving rule must be auto-fixable", r.Code)
		}
	}
	if IsLintCode("not-a-rule") {
		t.Fatal("unknown code reported as lint code")
	}
}
