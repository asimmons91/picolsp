package format

// CallParenthesesAllowsOmission reports whether the effective formatter
// callParentheses mode will not re-parenthesize a single string/table call
// sugar form. It is the shared conflict-gating policy for lint suggestions.
func CallParenthesesAllowsOmission(mode string, argKind string) bool {
	switch CallParentheses(mode) {
	case CallParensNone:
		return true
	case CallParensNoSingleString:
		return argKind == "string"
	case CallParensNoSingleTable:
		return argKind == "table"
	case CallParensInput:
		return true
	default:
		return false
	}
}
