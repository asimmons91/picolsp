package format

import "testing"

func TestCallParenthesesAllowsOmission(t *testing.T) {
	cases := []struct {
		mode string
		kind string
		want bool
	}{
		{"always", "string", false},
		{"always", "table", false},
		{"noSingleString", "string", true},
		{"noSingleString", "table", false},
		{"noSingleTable", "string", false},
		{"noSingleTable", "table", true},
		{"none", "string", true},
		{"none", "table", true},
		{"input", "string", true},
		{"input", "table", true},
	}
	for _, tc := range cases {
		if got := CallParenthesesAllowsOmission(tc.mode, tc.kind); got != tc.want {
			t.Errorf("CallParenthesesAllowsOmission(%q, %q) = %v, want %v", tc.mode, tc.kind, got, tc.want)
		}
	}
}
