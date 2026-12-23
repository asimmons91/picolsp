// Package cart implements a lossless, code-focused parser/model for PICO-8
// text cartridges (.p8). It has no filesystem or LSP dependencies.
package cart

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/asimmons91/picolsp/internal/source"
)

// MaxKnownFormatVersion is the highest .p8 cartridge format version written by
// PICO-8 0.2.7 (CART-004 probe: version 43).
const MaxKnownFormatVersion = 43

// Finding is a structural cart diagnostic in original-file byte offsets.
type Finding struct {
	Code     string
	Severity source.Severity
	Message  string
	Span     source.Span
}

// Section is one recognized cartridge section. DelimiterSpan covers the
// delimiter line content (excluding its line ending); PayloadSpan covers the
// exact payload bytes up to the next delimiter line or EOF.
type Section struct {
	Kind          string
	DelimiterSpan source.Span
	PayloadSpan   source.Span
}

// CodeRegion is an __lua__ payload region in original-file byte offsets.
type CodeRegion struct {
	DelimiterSpan source.Span
	PayloadSpan   source.Span
}

// Tab is a root-code tab. CodeSpan is a byte range in the concatenated root
// code stream (all __lua__ payloads in file order). AnchorSpan is the original
// cart span used for budget related-information locations: the first __lua__
// delimiter line for tab 0, or the marker line for later tabs.
type Tab struct {
	Ordinal    int
	CodeSpan   source.Span
	AnchorSpan source.Span
	Name       string
}

// Label returns the 1-based display label, including the tab name when known.
func (t Tab) Label() string {
	if t.Name != "" {
		return fmt.Sprintf("Tab %d (%s)", t.Ordinal+1, t.Name)
	}
	return fmt.Sprintf("Tab %d", t.Ordinal+1)
}

// Cart is an immutable lossless model of a text cartridge.
type Cart struct {
	Source          []byte
	HeaderPresent   bool
	FormatVersion   int
	VersionParsed   bool
	FirstLineSpan   source.Span
	VersionLineSpan source.Span
	Sections        []Section
	CodeRegions     []CodeRegion
	Tabs            []Tab
	Findings        []Finding
}

type lineSpan struct {
	start, contentEnd, end int
}

func scanLines(src []byte) []lineSpan {
	var lines []lineSpan
	for i := 0; i < len(src); {
		start := i
		for i < len(src) && src[i] != '\n' && src[i] != '\r' {
			i++
		}
		contentEnd := i
		if i < len(src) {
			if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
				i += 2
			} else {
				i++
			}
		}
		lines = append(lines, lineSpan{start: start, contentEnd: contentEnd, end: i})
	}
	return lines
}

// IsSectionDelimiter reports whether line (without its line ending) is a
// recognized cart section delimiter line, including __meta:*__ delimiters.
func IsSectionDelimiter(line []byte) bool {
	_, ok := sectionKind(line)
	return ok
}

func sectionKind(line []byte) (string, bool) {
	known := []string{
		"__lua__", "__gfx__", "__gff__", "__label__", "__map__", "__sfx__",
		"__music__", "__change_mask__",
	}
	for _, k := range known {
		if bytes.HasPrefix(line, []byte(k)) {
			return k, true
		}
	}
	if bytes.HasPrefix(line, []byte("__meta:")) {
		rest := line[len("__meta:"):]
		if idx := bytes.Index(rest, []byte("__")); idx > 0 {
			return string(line[:len("__meta:")+idx+2]), true
		}
		return "", false
	}
	return "", false
}

// Parse parses a text cart losslessly and tolerantly.
func Parse(src []byte) *Cart {
	c := &Cart{Source: append([]byte(nil), src...)}
	lines := scanLines(c.Source)
	if len(lines) > 0 {
		first := lines[0]
		c.FirstLineSpan = source.Span{Start: first.start, End: first.contentEnd}
		c.HeaderPresent = bytes.Contains(c.Source[first.start:first.contentEnd], []byte("pico-8 cartridge"))
		if len(lines) > 1 {
			vl := lines[1]
			c.VersionLineSpan = source.Span{Start: vl.start, End: vl.contentEnd}
			fields := strings.Fields(string(c.Source[vl.start:vl.contentEnd]))
			if len(fields) >= 2 && fields[0] == "version" {
				if v, err := strconv.Atoi(fields[1]); err == nil {
					c.FormatVersion = v
					c.VersionParsed = true
				}
			}
		}
	}
	if !c.HeaderPresent {
		span := c.FirstLineSpan
		if len(c.Source) == 0 {
			span = source.Span{}
		}
		c.Findings = append(c.Findings, Finding{
			Code: "cart-header-missing", Severity: source.SeverityWarning,
			Message: "Missing 'pico-8 cartridge' header", Span: span,
		})
	}
	if c.VersionParsed && c.FormatVersion > MaxKnownFormatVersion {
		c.Findings = append(c.Findings, Finding{
			Code: "cart-future-version", Severity: source.SeverityWarning,
			Message: fmt.Sprintf("Cartridge format version %d is newer than supported version %d", c.FormatVersion, MaxKnownFormatVersion),
			Span:    c.VersionLineSpan,
		})
	}

	type pendingSection struct {
		kind string
		line lineSpan
	}
	var pending []pendingSection
	for _, ln := range lines {
		if kind, ok := sectionKind(c.Source[ln.start:ln.contentEnd]); ok {
			pending = append(pending, pendingSection{kind: kind, line: ln})
		}
	}
	for i, p := range pending {
		payloadStart := p.line.end
		payloadEnd := len(c.Source)
		if i+1 < len(pending) {
			payloadEnd = pending[i+1].line.start
		}
		sec := Section{
			Kind:          p.kind,
			DelimiterSpan: source.Span{Start: p.line.start, End: p.line.contentEnd},
			PayloadSpan:   source.Span{Start: payloadStart, End: payloadEnd},
		}
		c.Sections = append(c.Sections, sec)
		if p.kind == "__lua__" {
			c.CodeRegions = append(c.CodeRegions, CodeRegion{
				DelimiterSpan: sec.DelimiterSpan, PayloadSpan: sec.PayloadSpan,
			})
		}
	}
	if len(c.CodeRegions) == 0 {
		c.Findings = append(c.Findings, Finding{
			Code: "cart-missing-lua", Severity: source.SeverityWarning,
			Message: "Cartridge has no __lua__ section", Span: source.Span{},
		})
	}
	c.Tabs = buildTabs(c)
	return c
}

// HasLua reports whether the cart has at least one __lua__ region.
func (c *Cart) HasLua() bool { return c != nil && len(c.CodeRegions) > 0 }

// RootCode returns the concatenated raw __lua__ payloads in file order.
func (c *Cart) RootCode() []byte {
	if c == nil {
		return nil
	}
	var n int
	for _, r := range c.CodeRegions {
		n += r.PayloadSpan.Len()
	}
	out := make([]byte, 0, n)
	for _, r := range c.CodeRegions {
		out = append(out, r.PayloadSpan.Slice(c.Source)...)
	}
	return out
}

// OriginAtCodeOffset maps an offset in RootCode to a raw cart file offset.
func (c *Cart) OriginAtCodeOffset(off int) (int, bool) {
	if c == nil {
		return 0, false
	}
	base := 0
	for _, r := range c.CodeRegions {
		n := r.PayloadSpan.Len()
		if off >= base && off < base+n {
			return r.PayloadSpan.Start + (off - base), true
		}
		base += n
	}
	return 0, false
}

// AnchorForCodeOffset maps an offset in RootCode to the raw cart line-content
// span containing it (excluding the line ending).
func (c *Cart) AnchorForCodeOffset(off int) source.Span {
	origin, ok := c.OriginAtCodeOffset(off)
	if !ok {
		if len(c.CodeRegions) > 0 {
			return c.CodeRegions[0].DelimiterSpan
		}
		return source.Span{}
	}
	for _, ln := range scanLines(c.Source) {
		if origin >= ln.start && origin <= ln.contentEnd {
			return source.Span{Start: ln.start, End: ln.contentEnd}
		}
	}
	return source.Span{Start: origin, End: origin}
}

type loaderLine struct {
	rawStart int
	content  []byte
}

// scanLoaderLines mirrors the .p8 loader's line splitting/normalization for
// marker and tab-name recognition: CRLF and bare CR line endings (a bare CR
// consumes the following byte), NUL truncates line content, and a trailing
// bare CR at EOF drops the CR plus the preceding byte (CHAR-003/CHAR-008).
func scanLoaderLines(code []byte) []loaderLine {
	limit := len(code)
	if limit > 0 && code[limit-1] == '\r' {
		limit--
		if limit > 0 {
			limit--
		}
	}
	var lines []loaderLine
	for i := 0; i < limit; {
		start := i
		for i < limit && code[i] != '\n' && code[i] != '\r' {
			i++
		}
		contentEnd := i
		for j := start; j < contentEnd; j++ {
			if code[j] == 0 {
				contentEnd = j
				break
			}
		}
		lines = append(lines, loaderLine{rawStart: start, content: code[start:contentEnd]})
		if i < limit {
			if code[i] == '\r' {
				i += 2 // CRLF or bare CR consuming the next byte
			} else {
				i++
			}
		}
	}
	return lines
}

func longCommentOpener(s string) bool {
	if !strings.HasPrefix(s, "[") {
		return false
	}
	i := 1
	for i < len(s) && s[i] == '=' {
		i++
	}
	return i < len(s) && s[i] == '['
}

func buildTabs(c *Cart) []Tab {
	if len(c.CodeRegions) == 0 {
		return nil
	}
	code := c.RootCode()
	clines := scanLoaderLines(code)
	var markers []int
	contentLines := 0
	for i, ln := range clines {
		// Probed CART-005: exact "-->8" line, only when the current tab has
		// content and at least one line follows; otherwise ordinary comment.
		if i > 0 && i < len(clines)-1 && contentLines > 0 &&
			bytes.Equal(ln.content, []byte("-->8")) {
			markers = append(markers, i)
			contentLines = 0
			continue
		}
		contentLines++
	}
	nameFor := func(lineIdx int) string {
		if lineIdx < 0 || lineIdx >= len(clines) {
			return ""
		}
		text := string(clines[lineIdx].content)
		if text == "-->8" {
			return ""
		}
		trimmed := strings.TrimLeft(text, " \t")
		switch {
		case strings.HasPrefix(trimmed, "--"):
			if longCommentOpener(trimmed[2:]) {
				return ""
			}
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "--"))
		case strings.HasPrefix(trimmed, "//"):
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		default:
			return ""
		}
	}
	if len(markers) == 0 {
		return []Tab{{
			Ordinal: 0, CodeSpan: source.Span{Start: 0, End: len(code)},
			AnchorSpan: c.CodeRegions[0].DelimiterSpan,
		}}
	}
	var tabs []Tab
	first := markers[0]
	tabs = append(tabs, Tab{
		Ordinal: 0, CodeSpan: source.Span{Start: 0, End: clines[first].rawStart},
		AnchorSpan: c.CodeRegions[0].DelimiterSpan,
	})
	for i, markerLineIdx := range markers {
		ml := clines[markerLineIdx]
		end := len(code)
		if i+1 < len(markers) {
			end = clines[markers[i+1]].rawStart
		}
		ord := i + 1
		tabs = append(tabs, Tab{
			Ordinal: ord, CodeSpan: source.Span{Start: ml.rawStart, End: end},
			AnchorSpan: c.AnchorForCodeOffset(ml.rawStart), Name: nameFor(markerLineIdx + 1),
		})
	}
	return tabs
}

// ReplaceCodeRegion returns a copy of the cart bytes with the selected __lua__
// payload replaced. Non-code bytes are untouched.
func (c *Cart) ReplaceCodeRegion(region int, replacement []byte) ([]byte, error) {
	if c == nil || region < 0 || region >= len(c.CodeRegions) {
		return nil, fmt.Errorf("code region %d out of range", region)
	}
	sp := c.CodeRegions[region].PayloadSpan
	out := make([]byte, 0, len(c.Source)-sp.Len()+len(replacement))
	out = append(out, c.Source[:sp.Start]...)
	out = append(out, replacement...)
	out = append(out, c.Source[sp.End:]...)
	return out, nil
}

// IsCodeOffset reports whether a raw cart offset lies inside a __lua__ payload.
func (c *Cart) IsCodeOffset(off int) bool {
	if c == nil {
		return false
	}
	for _, r := range c.CodeRegions {
		if off >= r.PayloadSpan.Start && off < r.PayloadSpan.End {
			return true
		}
	}
	return false
}
