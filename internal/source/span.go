// Package source defines flat byte-offset spans and small source helpers shared
// by the Phase 1 front end. Spans are half-open: [Start, End).
package source

// Span is a half-open byte range in a flat source buffer.
type Span struct {
	Start int
	End   int
}

// Len reports the number of bytes covered by s.
func (s Span) Len() int {
	if s.End < s.Start {
		return 0
	}
	return s.End - s.Start
}

// Empty reports whether the span covers zero bytes.
func (s Span) Empty() bool { return s.End <= s.Start }

// Contains reports whether offset is within [Start, End).
func (s Span) Contains(offset int) bool {
	return offset >= s.Start && offset < s.End
}

// Slice returns src[Start:End] clamped to src bounds.
func (s Span) Slice(src []byte) []byte {
	start, end := s.Start, s.End
	if start < 0 {
		start = 0
	}
	if end < 0 {
		end = 0
	}
	if end > len(src) {
		end = len(src)
	}
	if start > end {
		start = end
	}
	return src[start:end]
}

// Severity is the diagnostic severity string used in Phase 1 diagnostics.
type Severity string

const (
	// SeverityError marks a syntax error.
	SeverityError Severity = "error"
	// SeverityWarning marks a warning diagnostic.
	SeverityWarning Severity = "warning"
	// SeverityInformation marks an informational diagnostic.
	SeverityInformation Severity = "information"
	// SeverityHint marks a hint diagnostic.
	SeverityHint Severity = "hint"
)

// Diagnostic is a front-end diagnostic anchored to a flat byte span.
type Diagnostic struct {
	Code     string
	Severity Severity
	Message  string
	Span     Span
}

// LineIndex maps byte offsets to zero-based line numbers for flat sources.
type LineIndex struct {
	Starts []int
}

// NewLineIndex builds a line index for LF, CRLF, and bare CR line endings.
func NewLineIndex(src []byte) LineIndex {
	starts := []int{0}
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			starts = append(starts, i+1)
		case '\n':
			starts = append(starts, i+1)
		}
	}
	return LineIndex{Starts: starts}
}

// Line returns the zero-based line number containing offset.
func (idx LineIndex) Line(offset int) int {
	if len(idx.Starts) == 0 {
		return 0
	}
	lo, hi := 0, len(idx.Starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if idx.Starts[mid] <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}
