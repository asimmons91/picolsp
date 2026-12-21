package types

import (
	"sort"

	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/source"
)

// SuppressionIndex evaluates ---@diagnostic directives for one source buffer.
type SuppressionIndex struct {
	directives []DirectiveSpec
	lines      source.LineIndex
	originKey  func(int) string
}

// NewSuppressionIndex builds a suppression index over a source buffer.
func NewSuppressionIndex(src []byte, directives []DirectiveSpec) *SuppressionIndex {
	return NewSuppressionIndexWithOrigin(src, directives, nil)
}

// NewSuppressionIndexWithOrigin partitions directives by origin document so
// file-scoped directives cannot affect diagnostics in other tabs/includes.
func NewSuppressionIndexWithOrigin(src []byte, directives []DirectiveSpec, originKey func(int) string) *SuppressionIndex {
	idx := &SuppressionIndex{directives: append([]DirectiveSpec(nil), directives...), lines: source.NewLineIndex(src), originKey: originKey}
	sort.SliceStable(idx.directives, func(i, j int) bool { return idx.directives[i].Offset < idx.directives[j].Offset })
	return idx
}

// Suppressed reports whether code at flat offset is suppressed by a directive.
func (s *SuppressionIndex) Suppressed(code string, offset int) bool {
	if s == nil || len(s.directives) == 0 || !IsTypeDiagnosticCode(code) {
		return false
	}
	line := s.lines.Line(offset)
	targetOrigin := ""
	if s.originKey != nil {
		targetOrigin = s.originKey(offset)
	}
	allCount := 0
	codeCounts := map[string]int{}
	codeEnabledOverride := map[string]bool{}
	for _, d := range s.directives {
		if s.originKey != nil && s.originKey(d.Offset) != targetOrigin {
			continue
		}
		dline := s.lines.Line(d.Offset)
		switch d.Dir.Kind {
		case "disable-line":
			if dline == line && directiveMatches(d.Dir, code) {
				return true
			}
			continue
		case "disable-next-line":
			if dline+1 == line && directiveMatches(d.Dir, code) {
				return true
			}
			continue
		}
		if d.Offset > offset {
			continue
		}
		switch d.Dir.Kind {
		case "disable":
			if d.Dir.All {
				allCount++
				codeEnabledOverride = map[string]bool{}
			} else {
				for _, c := range d.Dir.Codes {
					codeCounts[c]++
					delete(codeEnabledOverride, c)
				}
			}
		case "enable":
			if d.Dir.All {
				if allCount > 0 {
					allCount--
				}
				codeCounts = map[string]int{}
				codeEnabledOverride = map[string]bool{}
			} else {
				for _, c := range d.Dir.Codes {
					if codeCounts[c] > 0 {
						codeCounts[c]--
						if codeCounts[c] == 0 && allCount > 0 {
							codeEnabledOverride[c] = true
						} else if codeCounts[c] == 0 {
							delete(codeEnabledOverride, c)
						}
					} else if allCount > 0 {
						codeEnabledOverride[c] = true
					}
				}
			}
		}
	}
	if codeEnabledOverride[code] {
		return false
	}
	if codeCounts[code] > 0 || allCount > 0 {
		return true
	}
	return false
}

func directiveMatches(dir luacats.DiagnosticDirective, code string) bool {
	if dir.All {
		return true
	}
	for _, c := range dir.Codes {
		if c == code {
			return true
		}
	}
	return false
}
