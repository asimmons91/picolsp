package assembly

import (
	"bytes"
	"strings"
)

type rawChunk struct {
	data []byte
	base int
}

type normText struct {
	data    []byte
	origins []int // raw origin offset per output byte; -1 synthetic
}

// NormalizeRootCode returns loader-normalized root code bytes and the raw input
// byte offset for each output byte (-1 for synthetic newlines).
func NormalizeRootCode(data []byte) ([]byte, []int) {
	nt := normalizeChunks([]rawChunk{{data: data, base: 0}}, true, true, false)
	return nt.data, nt.origins
}

func normalizeChunks(chunks []rawChunk, truncateNUL, stripFinalNL, ensureFinalNL bool) normText {
	var raw []byte
	var rawOrig []int
	for _, ch := range chunks {
		raw = append(raw, ch.data...)
		for i := range ch.data {
			rawOrig = append(rawOrig, ch.base+i)
		}
	}
	// Loader quirk (CHAR-003): a bare CR at EOF drops the CR together with
	// the preceding byte (PICO-8's line-ending trim assumes CRLF).
	if len(raw) > 0 && raw[len(raw)-1] == '\r' {
		raw = raw[:len(raw)-1]
		rawOrig = rawOrig[:len(rawOrig)-1]
		if len(raw) > 0 {
			raw = raw[:len(raw)-1]
			rawOrig = rawOrig[:len(rawOrig)-1]
		}
	}
	var out normText
	out.data = make([]byte, 0, len(raw)+1)
	out.origins = make([]int, 0, len(raw)+1)
	for i := 0; i < len(raw); {
		lineStart := i
		for i < len(raw) && raw[i] != '\n' && raw[i] != '\r' {
			i++
		}
		contentEnd := i
		effEnd := contentEnd
		if truncateNUL {
			for j := lineStart; j < contentEnd; j++ {
				if raw[j] == 0 {
					effEnd = j
					break
				}
			}
		}
		for j := lineStart; j < effEnd; j++ {
			out.data = append(out.data, raw[j])
			out.origins = append(out.origins, rawOrig[j])
		}
		if i < len(raw) {
			if raw[i] == '\r' {
				if i+1 < len(raw) && raw[i+1] == '\n' {
					// CRLF normalizes to LF. Map the normalized LF to the origin
					// LF byte so non-synthetic segments stay verbatim byte maps;
					// the CR byte is the dropped gap.
					out.data = append(out.data, '\n')
					out.origins = append(out.origins, rawOrig[i+1])
					i += 2
				} else {
					// Bare CR in loader input acts as a line break and also
					// consumes the following byte (probed CHAR-003 quirk).
					out.data = append(out.data, '\n')
					out.origins = append(out.origins, -1)
					i += 2
				}
			} else {
				out.data = append(out.data, '\n')
				out.origins = append(out.origins, rawOrig[i])
				i++
			}
		}
	}
	if stripFinalNL && len(out.data) > 0 && out.data[len(out.data)-1] == '\n' {
		out.data = out.data[:len(out.data)-1]
		out.origins = out.origins[:len(out.origins)-1]
	}
	if ensureFinalNL && len(out.data) > 0 && out.data[len(out.data)-1] != '\n' {
		out.data = append(out.data, '\n')
		out.origins = append(out.origins, -1)
	}
	return out
}

type normLine struct {
	start, contentEnd, end int
}

func splitNormLines(data []byte) []normLine {
	var lines []normLine
	for i := 0; i < len(data); {
		start := i
		for i < len(data) && data[i] != '\n' {
			i++
		}
		contentEnd := i
		if i < len(data) {
			i++
		}
		lines = append(lines, normLine{start: start, contentEnd: contentEnd, end: i})
	}
	return lines
}

// recognizedMarkers returns line indexes of ==>8 markers that act as tab
// separators. Probed behavior (INC-004/INC-006/CART-005): the exact line
// "-->8" is a separator only when the current tab already has a line and at
// least one line follows; otherwise it is an ordinary comment line.
func recognizedMarkers(data []byte, lines []normLine) map[int]bool {
	markers := make(map[int]bool)
	contentLines := 0
	for i, ln := range lines {
		if i > 0 && i < len(lines)-1 && contentLines > 0 &&
			string(data[ln.start:ln.contentEnd]) == "-->8" {
			markers[i] = true
			contentLines = 0
			continue
		}
		contentLines++
	}
	return markers
}

// DirectiveSite is a recognized #include line in normalized bytes.
type DirectiveSite struct {
	LineStart     int
	ContentEnd    int
	LineEnd       int
	Filename      string
	FilenameStart int // offset of filename in normalized text
	FilenameEnd   int
}

// parseDirectiveLine checks PICO-8's #include line grammar: optional leading
// spaces/tabs, lowercase "#include", one or more ASCII spaces, then a non-empty
// filename (trailing spaces/tabs trimmed; quotes and trailing comments are not
// stripped). Probed INC-001/INC-003.
func parseDirectiveLine(content []byte) (string, bool) {
	fn, _, _, ok := parseDirectiveLineInfo(content)
	return fn, ok
}

func parseDirectiveLineInfo(content []byte) (string, int, int, bool) {
	i := 0
	for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
		i++
	}
	const kw = "#include"
	if !bytes.HasPrefix(content[i:], []byte(kw)) {
		return "", 0, 0, false
	}
	i += len(kw)
	if i >= len(content) || content[i] != ' ' {
		return "", 0, 0, false
	}
	for i < len(content) && content[i] == ' ' {
		i++
	}
	rest := bytes.TrimRight(content[i:], " \t")
	if len(rest) == 0 {
		return "", 0, 0, false
	}
	return string(rest), i, i + len(rest), true
}

type lexMode int

const (
	modeNormal lexMode = iota
	modeShortString
	modeLongBracket
)

type scanState struct {
	mode      lexMode
	quote     byte
	longLevel int
	escaped   bool
	zSkip     bool // after a \z escape, skip following whitespace/newlines
}

func longBracketOpenAt(data []byte, i int) (level, openEnd int, ok bool) {
	if i >= len(data) || data[i] != '[' {
		return 0, 0, false
	}
	j := i + 1
	for j < len(data) && data[j] == '=' {
		level++
		j++
	}
	if j < len(data) && data[j] == '[' {
		return level, j + 1, true
	}
	return 0, 0, false
}

func longBracketCloseAt(data []byte, i, level int) (int, bool) {
	if i >= len(data) || data[i] != ']' {
		return 0, false
	}
	j := i + 1
	for k := 0; k < level; k++ {
		if j >= len(data) || data[j] != '=' {
			return 0, false
		}
		j++
	}
	if j < len(data) && data[j] == ']' {
		return j + 1, true
	}
	return 0, false
}

// scanDirectiveSites scans normalized text line by line, tracking Lua long
// strings/comments and short strings so directive-like text inside strings or
// comments is not recognized (INC-002 probe).
func scanDirectiveSites(text []byte) []DirectiveSite {
	scanText := text
	if len(scanText) >= 3 && bytes.Equal(scanText[:3], []byte{0xEF, 0xBB, 0xBF}) {
		// Ignore a leading UTF-8 BOM when matching directives without shifting
		// any byte offsets.
		scanText = append([]byte(nil), text...)
		scanText[0], scanText[1], scanText[2] = ' ', ' ', ' '
	}
	lines := splitNormLines(scanText)
	var sites []DirectiveSite
	st := scanState{mode: modeNormal}
	for _, ln := range lines {
		content := scanText[ln.start:ln.contentEnd]
		if st.mode == modeNormal {
			if fn, fstart, fend, ok := parseDirectiveLineInfo(content); ok {
				sites = append(sites, DirectiveSite{
					LineStart: ln.start, ContentEnd: ln.contentEnd, LineEnd: ln.end,
					Filename: fn, FilenameStart: ln.start + fstart, FilenameEnd: ln.start + fend,
				})
				continue
			}
		}
		scanLineState(scanText, ln.start, content, &st)
		// Process newline for short strings / line comments.
		if st.mode == modeShortString {
			if st.escaped {
				st.escaped = false
			} else if !st.zSkip {
				st.mode = modeNormal
			}
		}
	}
	return sites
}

func hasLongBracketClose(data []byte, level int) bool {
	for i := 0; i < len(data); i++ {
		if data[i] == ']' {
			if _, ok := longBracketCloseAt(data, i, level); ok {
				return true
			}
		}
	}
	return false
}

func scanLineState(text []byte, lineStart int, line []byte, st *scanState) {
	i := 0
	for i < len(line) {
		switch st.mode {
		case modeNormal:
			c := line[i]
			switch {
			case c == '"' || c == '\'':
				st.mode = modeShortString
				st.quote = c
				st.escaped = false
				i++
			case c == '-' && i+1 < len(line) && line[i+1] == '-':
				if level, openEnd, ok := longBracketOpenAt(line, i+2); ok {
					// TOK-010 fallback: an unmatched long-comment opener acts as a
					// line comment, so following lines return to normal context.
					if hasLongBracketClose(text[lineStart+openEnd:], level) {
						st.mode = modeLongBracket
						st.longLevel = level
						i = openEnd
						st.escaped = false
					} else {
						return
					}
				} else {
					return
				}
			case c == '/' && i+1 < len(line) && line[i+1] == '/':
				return
			case c == '[':
				if level, openEnd, ok := longBracketOpenAt(line, i); ok {
					st.mode = modeLongBracket
					st.longLevel = level
					i = openEnd
				} else {
					i++
				}
			default:
				i++
			}
		case modeShortString:
			if st.escaped {
				st.escaped = false
				i++
				continue
			}
			if st.zSkip {
				for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r' || line[i] == '\v' || line[i] == '\f') {
					i++
				}
				if i >= len(line) {
					return
				}
				st.zSkip = false
			}
			c := line[i]
			if c == '\\' {
				if i+1 >= len(line) {
					st.escaped = true
					return
				}
				if line[i+1] == 'z' {
					st.zSkip = true
				}
				st.escaped = false
				i += 2
				continue
			}
			if c == st.quote {
				st.mode = modeNormal
				i++
				continue
			}
			i++
		case modeLongBracket:
			if line[i] == ']' {
				if end, ok := longBracketCloseAt(line, i, st.longLevel); ok {
					st.mode = modeNormal
					i = end
					continue
				}
			}
			i++
		}
	}
}

// NestedDirectiveSites scans included normalized content, using the same
// lexical context rules as root directives.
func NestedDirectiveSites(data []byte) []DirectiveSite {
	return scanDirectiveSites(data)
}

// TrimDirectiveFilename is a helper for tests/callers.
func TrimDirectiveFilename(s string) string { return strings.TrimSpace(s) }
