package types

import "github.com/asimmons91/picolsp/internal/source"

// Related is related information attached to a diagnostic. URI empty means
// the span is in the unit's flat assembled coordinates; non-empty URI means
// an origin document span (used for meta declarations and cross-file links).
type Related struct {
	URI     string
	Span    source.Span
	Message string
}

// Diagnostic is a type/annotation diagnostic. URI empty means Span is in the
// current unit's flat coordinates; non-empty means origin coordinates in URI.
type Diagnostic struct {
	Code    string
	Message string
	Span    source.Span
	URI     string
	Related []Related
	Flat    bool // Span is flat even when URI is empty
}

// DefaultSeverity returns the default severity name for code.
func DefaultSeverity(code string) string {
	switch code {
	case "param-type-mismatch", "missing-parameter", "return-type-mismatch",
		"assign-type-mismatch", "operator-type-mismatch", "not-callable", "not-indexable":
		return "error"
	case "redundant-parameter", "unknown-field", "undefined-global",
		"cast-type-mismatch", "type-declaration-conflict", "malformed-annotation":
		return "warning"
	case "deprecated":
		return "off"
	default:
		return ""
	}
}

var typeDiagnosticCodes = []string{
	"assign-type-mismatch",
	"cast-type-mismatch",
	"deprecated",
	"malformed-annotation",
	"missing-parameter",
	"not-callable",
	"not-indexable",
	"operator-type-mismatch",
	"param-type-mismatch",
	"redundant-parameter",
	"return-type-mismatch",
	"type-declaration-conflict",
	"undefined-global",
	"unknown-field",
}

// DiagnosticCodes returns all stable type/annotation diagnostic codes in
// alphabetical order.
func DiagnosticCodes() []string {
	return append([]string(nil), typeDiagnosticCodes...)
}

// IsTypeDiagnosticCode reports whether code belongs to type/annotation
// diagnostics (the set suppressible via ---@diagnostic).
func IsTypeDiagnosticCode(code string) bool {
	return DefaultSeverity(code) != ""
}

// SeveritySymbol maps severity names to internal severity strings.
func SeverityName(code string) string {
	switch DefaultSeverity(code) {
	case "error":
		return string(source.SeverityError)
	case "warning":
		return string(source.SeverityWarning)
	case "off":
		return ""
	default:
		return ""
	}
}
