package lsp

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func init() {
	for _, r := range lint.Rules {
		suppressibleDiagnosticCodes[r.Code] = true
	}
}

var suppressibleDiagnosticCodes = map[string]bool{
	"malformed-annotation":      true,
	"type-declaration-conflict": true,
	"cast-type-mismatch":        true,
	"param-type-mismatch":       true,
	"missing-parameter":         true,
	"redundant-parameter":       true,
	"return-type-mismatch":      true,
	"assign-type-mismatch":      true,
	"operator-type-mismatch":    true,
	"not-callable":              true,
	"not-indexable":             true,
	"unknown-field":             true,
	"undefined-global":          true,
	"deprecated":                true,
}

func protocolDiagnosticCodeString(d protocol.Diagnostic) string {
	switch c := d.Code.(type) {
	case protocol.String:
		return string(c)
	case *protocol.String:
		if c != nil {
			return string(*c)
		}
		return ""
	case protocol.Integer:
		return strconv.Itoa(int(c))
	case *protocol.Integer:
		if c != nil {
			return strconv.Itoa(int(*c))
		}
		return ""
	default:
		return ""
	}
}

func currentDiagnosticsFor(snap *workspace.Snapshot, docURI string) []analysis.Diagnostic {
	if snap == nil {
		return nil
	}
	for _, target := range snap.PublishTargets() {
		if target.URI == docURI {
			return target.Diagnostics
		}
	}
	return nil
}

func lineIndexContainingOffset(lines []format.Line, off int) int {
	if len(lines) == 0 {
		return -1
	}
	i := sort.Search(len(lines), func(i int) bool { return lines[i].End > off })
	if i >= len(lines) {
		i = len(lines) - 1
	}
	if off >= lines[i].Start && off <= lines[i].ContentEnd {
		return i
	}
	if i > 0 && off >= lines[i-1].Start && off <= lines[i-1].ContentEnd {
		return i - 1
	}
	return -1
}

// editableCodeLine reports whether an origin line may be modified by a quick
// fix: it must be code, not a directive/marker, and not part of a multi-line
// token whose bytes are immutable.
func editableCodeLine(layout *format.Layout, lineIdx int) bool {
	if layout == nil || layout.Code == nil || lineIdx < 0 {
		return false
	}
	if _, ok := layout.Code.LineByOrigin[lineIdx]; !ok {
		return false
	}
	if layout.Code.DirectiveLineSet[lineIdx] || layout.Code.MarkerLines[lineIdx] ||
		layout.Code.MultiLineTokenLines[lineIdx] {
		return false
	}
	return true
}

func leadingWhitespace(content []byte) string {
	i := 0
	for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
		i++
	}
	return string(content[:i])
}

func dominantEOL(text []byte) string {
	lines := format.SplitLines(text)
	counts := map[string]int{}
	for _, ln := range lines {
		if ln.End > ln.ContentEnd {
			counts[string(text[ln.ContentEnd:ln.End])]++
		}
	}
	best := "\n"
	bestCount := 0
	for _, order := range []string{"\r\n", "\n", "\r"} {
		if counts[order] > bestCount {
			best = order
			bestCount = counts[order]
		}
	}
	return best
}

func currentLineDiagnostics(all []analysis.Diagnostic, lines []format.Line, line int) []analysis.Diagnostic {
	var out []analysis.Diagnostic
	for _, d := range all {
		if lineIndexContainingOffset(lines, d.Span.Start) == line {
			out = append(out, d)
		}
	}
	return out
}

func (s *Server) makeCodeAction(docURI, title string, diag protocol.Diagnostic, span source.Span, newText string, preferred *bool, codec *PositionCodec) *protocol.CodeAction {
	kind := protocol.CodeActionKindQuickFix
	edit := protocol.TextEdit{Range: codec.RangeForSpan(span.Start, span.End), NewText: newText}
	return &protocol.CodeAction{
		Title:       title,
		Kind:        &kind,
		Diagnostics: []protocol.Diagnostic{diag},
		IsPreferred: preferred,
		Edit: &protocol.WorkspaceEdit{
			Changes: map[uri.URI][]protocol.TextEdit{uri.URI(docURI): {edit}},
		},
	}
}

func suppressActionFor(s *Server, snap *workspace.Snapshot, docURI string, text []byte, layout *format.Layout, codec *PositionCodec, selected analysis.Diagnostic, selectedProto protocol.Diagnostic, allCurrent []analysis.Diagnostic) *protocol.CodeAction {
	if !suppressibleDiagnosticCodes[selected.Code] {
		return nil
	}
	lines := layout.Lines
	lineIdx := lineIndexContainingOffset(lines, selected.Span.Start)
	if lineIdx < 0 || lineIdx >= len(lines) || !editableCodeLine(layout, lineIdx) {
		return nil
	}
	line := lines[lineIdx]
	// All suppressible codes on the target line (user decision: combine).
	codeSet := map[string]bool{selected.Code: true}
	for _, d := range currentLineDiagnostics(allCurrent, lines, lineIdx) {
		if suppressibleDiagnosticCodes[d.Code] {
			codeSet[d.Code] = true
		}
	}
	codes := make([]string, 0, len(codeSet))
	for c := range codeSet {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	content := text[line.Start:line.ContentEnd]
	bomLen := 0
	if lineIdx == 0 && len(layout.BOM) > 0 && len(content) >= len(layout.BOM) {
		bomLen = len(layout.BOM)
	}
	indent := leadingWhitespace(content[bomLen:])
	if lineIdx > 0 && editableCodeLine(layout, lineIdx-1) {
		prev := lines[lineIdx-1]
		prevRaw := string(text[prev.Start:prev.ContentEnd])
		check := prevRaw
		if lineIdx-1 == 0 && len(layout.BOM) > 0 && strings.HasPrefix(check, string(layout.BOM)) {
			check = check[len(layout.BOM):]
		}
		prevContent := strings.TrimSpace(check)
		if strings.HasPrefix(prevContent, "---@diagnostic disable-next-line:") {
			rest := strings.TrimSpace(strings.TrimPrefix(prevContent, "---@diagnostic disable-next-line:"))
			existing := map[string]bool{}
			for _, part := range strings.Split(rest, ",") {
				part = strings.TrimSpace(part)
				if part != "" {
					existing[part] = true
				}
			}
			if existing["all"] {
				return nil
			}
			missing := false
			union := map[string]bool{}
			for c := range existing {
				union[c] = true
				if c != "" {
					// preserve all existing codes
				}
			}
			for _, c := range codes {
				if !existing[c] {
					missing = true
					union[c] = true
				}
			}
			if !missing {
				return nil
			}
			allCodes := make([]string, 0, len(union))
			for c := range union {
				allCodes = append(allCodes, c)
			}
			sort.Strings(allCodes)
			prevLineContent := text[prev.Start:prev.ContentEnd]
			colon := strings.Index(string(prevLineContent), ":")
			if colon < 0 {
				return nil
			}
			prefix := string(prevLineContent[:colon+1])
			newLine := prefix + " " + strings.Join(allCodes, ", ")
			span := source.Span{Start: prev.Start, End: prev.ContentEnd}
			return s.makeCodeAction(docURI, "Suppress "+selected.Code+" with ---@diagnostic", selectedProto, span, newLine, nil, codec)
		}
	}
	// Insert a fresh directive immediately before the target line.
	eol := dominantEOL(text)
	if line.End > line.ContentEnd {
		eol = string(text[line.ContentEnd:line.End])
	}
	insertAt := line.Start
	if bomLen > 0 {
		insertAt += bomLen
	}
	insertText := indent + "---@diagnostic disable-next-line: " + strings.Join(codes, ", ") + eol
	span := source.Span{Start: insertAt, End: insertAt}
	return s.makeCodeAction(docURI, "Suppress "+selected.Code+" with ---@diagnostic", selectedProto, span, insertText, nil, codec)
}

func isIdentifierText(s string) bool {
	if s == "" {
		return false
	}
	res := lexer.Lex([]byte(s))
	count := 0
	for _, tok := range res.Tokens {
		if tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline || tok.Kind == lexer.TokenEOF {
			continue
		}
		if tok.Kind != lexer.TokenIdentifier {
			return false
		}
		count++
	}
	return count == 1
}

func identifierTokenForDiagnostic(text []byte, span source.Span) (string, source.Span, bool) {
	if span.Start < 0 || span.End > len(text) || span.Start >= span.End {
		return "", source.Span{}, false
	}
	raw := string(text[span.Start:span.End])
	if isIdentifierText(raw) {
		return raw, span, true
	}
	// Static string-key unknown fields report the whole string token; edit only
	// the inner key identifier.
	if openLen, closeLen, ok := types.StringLiteralContentBounds(raw); ok {
		inner := raw[openLen : len(raw)-closeLen]
		if isIdentifierText(inner) {
			return inner, source.Span{Start: span.Start + openLen, End: span.End - closeLen}, true
		}
	}
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'' || raw[0] == '[') && raw[len(raw)-1] == raw[0] {
		inner := raw[1 : len(raw)-1]
		if isIdentifierText(inner) {
			return inner, source.Span{Start: span.Start + 1, End: span.End - 1}, true
		}
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' || raw[i] == '\'' {
			quote := raw[i]
			j := strings.LastIndexByte(raw[i+1:], quote)
			if j >= 0 {
				inner := raw[i+1 : i+1+j]
				if isIdentifierText(inner) {
					return inner, source.Span{Start: span.Start + i + 1, End: span.Start + i + 1 + j}, true
				}
			}
			break
		}
	}
	return "", source.Span{}, false
}

const maxTypoCandidateRunes = 256

func damerauLevenshtein(a, b string) int {
	// Similarity candidates only care about small distances (threshold <= 2);
	// reject pathologically long identifiers before allocating a quadratic
	// matrix or running a pathological DP.
	if utf8.RuneCountInString(a) > maxTypoCandidateRunes || utf8.RuneCountInString(b) > maxTypoCandidateRunes {
		return maxTypoCandidateRunes * 2
	}
	ar := []rune(a)
	br := []rune(b)
	la, lb := len(ar), len(br)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	const inf = 1 << 30
	d := make([][]int, la+2)
	for i := range d {
		d[i] = make([]int, lb+2)
	}
	d[0][0] = inf
	for i := 0; i <= la; i++ {
		d[i+1][0] = inf
		d[i+1][1] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j+1] = inf
		d[1][j+1] = j
	}
	last := make(map[rune]int, la)
	for i := 1; i <= la; i++ {
		db := 0
		for j := 1; j <= lb; j++ {
			i1 := last[br[j-1]]
			j1 := db
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
				db = j
			}
			min := d[i][j] + cost
			if v := d[i+1][j] + 1; v < min {
				min = v
			}
			if v := d[i][j+1] + 1; v < min {
				min = v
			}
			if v := d[i1][j1] + (i - i1 - 1) + 1 + (j - j1 - 1); v < min {
				min = v
			}
			d[i+1][j+1] = min
		}
		last[ar[i-1]] = i
	}
	return d[la+1][lb+1]
}

func receiverTypeForDiagnostic(u *analysis.Unit, docURI string, diagSpan source.Span) *types.Type {
	if u == nil || u.Tree == nil || u.TypeInfo == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return nil
	}
	flatOffsets := u.Assembled.Map.OriginToFlat(docURI, diagSpan.Start)
	if len(flatOffsets) == 0 {
		return nil
	}
	for _, fp := range flatOffsets {
		off := fp.Offset
		var best *parser.Node
		var bestSpan int
		u.Tree.Walk(func(n *parser.Node) bool {
			if n == nil {
				return true
			}
			switch n.Kind {
			case parser.NodeFieldExpr, parser.NodeMethodCallExpr, parser.NodeIndexExpr:
				if n.Span.Start <= off && off < n.Span.End {
					span := n.Span.End - n.Span.Start
					if best == nil || span < bestSpan {
						best = n
						bestSpan = span
					}
				}
			}
			return true
		})
		if best == nil {
			continue
		}
		children := best.Children()
		if len(children) == 0 {
			continue
		}
		base := children[0]
		if t := u.TypeInfo.ExprType(base); t != nil {
			return t
		}
		if t := nodeTypeFromTokens(u, base); t != nil {
			return t
		}
		// Fallback to receiver type keyed by . or : trigger.
		for _, part := range best.Parts {
			if part.Node != nil || part.Token < 0 {
				continue
			}
			tok := u.Tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator && (tok.Text == "." || tok.Text == ":") {
				if t := u.TypeInfo.ReceiverType(tok.Span.Start); t != nil {
					return t
				}
			}
		}
	}
	return nil
}

func collectNodeTokenIndices(n *parser.Node, out *[]int) {
	if n == nil {
		return
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			collectNodeTokenIndices(part.Node, out)
		} else if part.Token >= 0 {
			*out = append(*out, part.Token)
		}
	}
}

// nodeTypeFromTokens recovers an expression's inferred type from token info
// when the checker only recorded tokens (for example assignment targets with
// a statement-level @type annotation instead of an ExprTypes entry).
func nodeTypeFromTokens(u *analysis.Unit, n *parser.Node) *types.Type {
	if u == nil || u.Tree == nil || u.TypeInfo == nil || n == nil {
		return nil
	}
	var toks []int
	collectNodeTokenIndices(n, &toks)
	for i := len(toks) - 1; i >= 0; i-- {
		idx := toks[i]
		if idx < 0 || idx >= len(u.Tree.Tokens) {
			continue
		}
		tok := u.Tree.Tokens[idx]
		switch tok.Kind {
		case lexer.TokenString, lexer.TokenLongString:
			if openLen, _, ok := types.StringLiteralContentBounds(tok.Text); ok {
				if info := u.TypeInfo.TypeAt(tok.Span.Start + openLen); info != nil && info.Type != nil {
					return info.Type
				}
			}
			if info := u.TypeInfo.TypeAt(tok.Span.Start); info != nil && info.Type != nil {
				return info.Type
			}
		case lexer.TokenIdentifier:
			if info := u.TypeInfo.TypeAt(tok.Span.Start); info != nil && info.Type != nil {
				return info.Type
			}
		}
	}
	return nil
}

func typoCandidates(units []*analysis.Unit, docURI string, diag analysis.Diagnostic, oldName string) []string {
	set := map[string]bool{}
	switch diag.Code {
	case "undefined-global":
		if cat := catalog.Default(); cat != nil {
			for _, e := range cat.Globals {
				if e != nil && e.Name != "" {
					set[e.Name] = true
				}
			}
		}
		for _, u := range units {
			if u == nil {
				continue
			}
			if u.Symbols != nil {
				for name := range u.Symbols.Globals {
					set[name] = true
				}
				for name := range u.Symbols.Types {
					set[name] = true
				}
			}
			if u.TypeEnv != nil {
				for name, gd := range u.TypeEnv.Globals {
					if name == "" {
						continue
					}
					if gd == nil || gd.Layer != types.LayerCatalog || gd.Kind == "function" || gd.Kind == "callback" {
						set[name] = true
					}
				}
				// Visible cart/meta type names (catalog pseudo-types such as
				// "string"/"pico8.*" are not code-level globals).
				for name, cd := range u.TypeEnv.Classes {
					if name != "" && cd != nil && cd.Layer != types.LayerCatalog {
						set[name] = true
					}
				}
				for name, ad := range u.TypeEnv.Aliases {
					if name != "" && ad != nil && ad.Layer != types.LayerCatalog {
						set[name] = true
					}
				}
				for name, ed := range u.TypeEnv.Enums {
					if name != "" && ed != nil && ed.Layer != types.LayerCatalog {
						set[name] = true
					}
				}
			}
		}
	case "unknown-field":
		for _, u := range units {
			if u == nil {
				continue
			}
			recv := receiverTypeForDiagnostic(u, docURI, diag.Span)
			if recv == nil || recv.IsAnyLike() || recv.Dynamic {
				continue
			}
			members, _ := types.EnumerateMembers(recv, u.TypeEnv)
			for _, m := range members {
				if m.Name != "" {
					set[m.Name] = true
				}
			}
		}
	default:
		return nil
	}
	oldLower := strings.ToLower(oldName)
	var out []string
	for cand := range set {
		if cand == "" || strings.EqualFold(cand, oldName) {
			continue
		}
		if strings.ToLower(cand) == oldLower {
			continue
		}
		out = append(out, cand)
	}
	sort.Strings(out)
	return out
}

func uniqueTypoCandidate(oldName string, candidates []string) (string, bool) {
	oldLower := strings.ToLower(oldName)
	normLen := utf8.RuneCountInString(oldLower)
	if normLen < 3 || normLen > maxTypoCandidateRunes {
		return "", false
	}
	threshold := 2
	if normLen == 3 {
		threshold = 1
	}
	type scored struct {
		name string
		dist int
	}
	var scoredList []scored
	for _, cand := range candidates {
		if strings.EqualFold(cand, oldName) {
			continue
		}
		candLower := strings.ToLower(cand)
		candLen := utf8.RuneCountInString(candLower)
		if candLen > maxTypoCandidateRunes {
			continue
		}
		diff := normLen - candLen
		if diff < 0 {
			diff = -diff
		}
		if diff > threshold {
			continue
		}
		d := damerauLevenshtein(oldLower, candLower)
		if d <= threshold {
			scoredList = append(scoredList, scored{name: cand, dist: d})
		}
	}
	if len(scoredList) == 0 {
		return "", false
	}
	sort.SliceStable(scoredList, func(i, j int) bool {
		if scoredList[i].dist != scoredList[j].dist {
			return scoredList[i].dist < scoredList[j].dist
		}
		return scoredList[i].name < scoredList[j].name
	})
	if len(scoredList) > 1 && scoredList[1].dist == scoredList[0].dist {
		return "", false
	}
	return scoredList[0].name, true
}

func typoActionFor(s *Server, snap *workspace.Snapshot, docURI string, text []byte, layout *format.Layout, codec *PositionCodec, units []*analysis.Unit, diag analysis.Diagnostic, protoDiag protocol.Diagnostic) *protocol.CodeAction {
	if diag.Code != "undefined-global" && diag.Code != "unknown-field" {
		return nil
	}
	oldName, tokenSpan, ok := identifierTokenForDiagnostic(text, diag.Span)
	if !ok {
		return nil
	}
	candidates := typoCandidates(units, docURI, diag, oldName)
	candidate, ok := uniqueTypoCandidate(oldName, candidates)
	if !ok {
		return nil
	}
	title := "Replace '" + oldName + "' with '" + candidate + "'"
	preferred := true
	return s.makeCodeAction(docURI, title, protoDiag, tokenSpan, candidate, &preferred, codec)
}

func annotationTagLike(args string) bool {
	for i := 0; i < len(args); i++ {
		if args[i] == '"' || args[i] == '\'' {
			quote := args[i]
			i++
			for i < len(args) {
				if args[i] == '\\' {
					i += 2
					continue
				}
				if args[i] == quote {
					break
				}
				i++
			}
			continue
		}
		if args[i] != '@' || i+1 >= len(args) {
			continue
		}
		next := args[i+1]
		if !((next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z')) {
			continue
		}
		if i == 0 {
			return true
		}
		switch args[i-1] {
		case ' ', '\t', ',', ';', '|', '&', '(', '[', '{':
			return true
		}
	}
	return false
}

func annotationProseWords(src string) bool {
	prevIdent := false
	for i := 0; i < len(src); {
		c := src[i]
		if c == ' ' || c == '\t' {
			i++
			continue
		}
		if c == '"' || c == '\'' {
			quote := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					break
				}
				i++
			}
			prevIdent = false
			continue
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			if prevIdent {
				return true
			}
			prevIdent = true
			i++
			for i < len(src) {
				d := src[i]
				if (d >= 'a' && d <= 'z') || (d >= 'A' && d <= 'Z') || (d >= '0' && d <= '9') || d == '_' || d == '.' {
					i++
					continue
				}
				break
			}
			continue
		}
		prevIdent = false
		i++
	}
	return false
}

func annotationTrailingAfterType(src string) bool {
	src = strings.TrimSpace(src)
	if src == "" {
		return false
	}
	_, rest, err := luacats.ParseTypePrefix(src)
	if err != nil {
		return annotationProseWords(src)
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return false
	}
	// Comma-separated type-like fragments are a malformed type annotation,
	// not prose; reject only if a fragment leaves prose behind or is itself
	// prose-shaped.
	for strings.HasPrefix(rest, ",") {
		rest = strings.TrimSpace(rest[1:])
		if rest == "" {
			return false
		}
		_, after, err := luacats.ParseTypePrefix(rest)
		if err != nil {
			return annotationProseWords(rest)
		}
		rest = strings.TrimSpace(after)
	}
	if rest == "" {
		return false
	}
	return true
}

func annotationTagTrailingProse(tagName, args string) bool {
	args = strings.TrimSpace(args)
	if args == "" {
		return false
	}
	switch tagName {
	case "type", "overload":
		return annotationTrailingAfterType(args)
	case "alias", "cast", "enum":
		sp := strings.IndexAny(args, " \t")
		if sp < 0 {
			return false
		}
		rest := strings.TrimSpace(args[sp:])
		if tagName == "enum" {
			rest = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
		}
		return annotationTrailingAfterType(rest)
	case "class":
		doc := luacats.ParseDocText([]string{"---@" + tagName + " " + args}, source.Span{})
		if len(doc.Tags) == 1 {
			_, err := luacats.ParseClassTag(doc.Tags[0])
			return err != nil && strings.Contains(err.Error(), "unexpected trailing text")
		}
	case "meta":
		return true
	}
	return false
}

func isSingleAnnotationLine(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "---@") {
		return false
	}
	rest := trimmed[4:]
	if rest == "" {
		return false
	}
	i := 0
	for i < len(rest) {
		c := rest[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && (c == '-' || (c >= '0' && c <= '9'))) {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return false
	}
	tagName := rest[:i]
	args := rest[i:]
	// Reject mixed content: an inline comment marker, another @tag, or
	// trailing prose that the annotation grammar does not accept.
	if strings.Contains(args, "--") || annotationTagLike(args) {
		return false
	}
	if annotationTagTrailingProse(tagName, args) {
		return false
	}
	return true
}

func malformedCleanupActionFor(s *Server, docURI string, text []byte, layout *format.Layout, codec *PositionCodec, diag analysis.Diagnostic, protoDiag protocol.Diagnostic) *protocol.CodeAction {
	if diag.Code != "malformed-annotation" {
		return nil
	}
	lines := layout.Lines
	lineIdx := lineIndexContainingOffset(lines, diag.Span.Start)
	if lineIdx < 0 || lineIdx >= len(lines) || !editableCodeLine(layout, lineIdx) {
		return nil
	}
	line := lines[lineIdx]
	content := text[line.Start:line.ContentEnd]
	contentStart := line.Start
	if lineIdx == 0 && len(layout.BOM) > 0 && len(content) >= len(layout.BOM) && string(content[:len(layout.BOM)]) == string(layout.BOM) {
		content = content[len(layout.BOM):]
		contentStart += len(layout.BOM)
	}
	trimmed := strings.TrimSpace(string(content))
	if !isSingleAnnotationLine(trimmed) {
		return nil
	}
	start := contentStart
	end := line.End
	if line.End == line.ContentEnd {
		if lineIdx > 0 && editableCodeLine(layout, lineIdx-1) {
			start = lines[lineIdx-1].ContentEnd
		}
	}
	preferred := false
	return s.makeCodeAction(docURI, "Remove malformed annotation", protoDiag, source.Span{Start: start, End: end}, "", &preferred, codec)
}

func lintQuickFixActionFor(s *Server, snap *workspace.Snapshot, docURI string, text []byte, codec *PositionCodec, diag analysis.Diagnostic, protoDiag protocol.Diagnostic) *protocol.CodeAction {
	if diag.Fix == nil || len(diag.Fix.Edits) == 0 {
		return nil
	}
	changes := map[uri.URI][]protocol.TextEdit{}
	codecs := map[string]*PositionCodec{docURI: codec}
	texts := map[string][]byte{docURI: text}
	for _, ed := range diag.Fix.Edits {
		if ed.URI == "" {
			return nil
		}
		c := codecs[ed.URI]
		if c == nil {
			t, ok := texts[ed.URI]
			if !ok {
				ot, found := snap.OriginText(ed.URI)
				if !found {
					return nil
				}
				t = ot
				texts[ed.URI] = t
			}
			c = NewPositionCodec(t, s.encoding)
			codecs[ed.URI] = c
		}
		changes[uri.URI(ed.URI)] = append(changes[uri.URI(ed.URI)], protocol.TextEdit{
			Range:   c.RangeForSpan(ed.Span.Start, ed.Span.End),
			NewText: ed.NewText,
		})
	}
	if len(changes) == 0 {
		return nil
	}
	kind := protocol.CodeActionKindQuickFix
	var preferred *bool
	if diag.Fix.Preferred {
		p := true
		preferred = &p
	}
	return &protocol.CodeAction{
		Title:       diag.Fix.Title,
		Kind:        &kind,
		Diagnostics: []protocol.Diagnostic{protoDiag},
		IsPreferred: preferred,
		Edit:        &protocol.WorkspaceEdit{Changes: changes},
	}
}

func lintDeltaPhrase(delta int) string {
	switch {
	case delta < 0:
		n := -delta
		if n == 1 {
			return "saves 1 token"
		}
		return "saves " + strconv.Itoa(n) + " tokens"
	case delta > 0:
		if delta == 1 {
			return "adds 1 token"
		}
		return "adds " + strconv.Itoa(delta) + " tokens"
	default:
		return ""
	}
}

func lintFixAllActionFor(s *Server, snap *workspace.Snapshot, units []*analysis.Unit, docURI string, text []byte, codec *PositionCodec) *protocol.CodeAction {
	if len(units) == 0 {
		return nil
	}
	editKey := func(ed lint.Edit) string {
		return ed.URI + "|" + itoaSpan(ed.Span) + "|" + ed.NewText
	}
	var edits []lint.Edit
	var title string
	if len(units) == 1 {
		u := units[0]
		if u == nil || u.LintFixAll == nil {
			return nil
		}
		fix := u.LintFixAll[docURI]
		if fix == nil || len(fix.Edits) == 0 {
			return nil
		}
		title = fix.Title
		seen := map[string]bool{}
		for _, ed := range fix.Edits {
			if ed.URI != docURI {
				continue
			}
			key := editKey(ed)
			if seen[key] {
				continue
			}
			seen[key] = true
			edits = append(edits, ed)
		}
		if len(edits) == 0 {
			return nil
		}
	} else {
		// Shared origins can be linted in several parent contexts. Only
		// offer the intersection of edits that every affected unit verified
		// and accepted; a context-specific or budget-sensitive edit must not
		// leak from one parent cart into another.
		type keyedEdit struct {
			edit  lint.Edit
			delta int
		}
		var common map[string]keyedEdit
		for _, u := range units {
			if u == nil {
				continue
			}
			var fix *lint.Fix
			if u.LintFixAll != nil {
				fix = u.LintFixAll[docURI]
			}
			if fix == nil || len(fix.Edits) == 0 {
				return nil
			}
			current := map[string]keyedEdit{}
			for i, ed := range fix.Edits {
				if ed.URI != docURI {
					continue
				}
				key := editKey(ed)
				if _, dup := current[key]; dup {
					continue
				}
				d := 0
				if i < len(fix.EditDeltas) {
					d = fix.EditDeltas[i]
				}
				current[key] = keyedEdit{edit: ed, delta: d}
			}
			if len(current) == 0 {
				return nil
			}
			if common == nil {
				common = current
				continue
			}
			for key := range common {
				if _, ok := current[key]; !ok {
					delete(common, key)
				}
			}
			if len(common) == 0 {
				return nil
			}
		}
		if len(common) == 0 {
			return nil
		}
		delta := 0
		for _, item := range common {
			edits = append(edits, item.edit)
			delta += item.delta
		}
		title = "Fix all auto-fixable lint issues (" + strconv.Itoa(len(edits)) + " fixes"
		if phrase := lintDeltaPhrase(delta); phrase != "" {
			title += ", " + phrase
		}
		title += ")"
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].Span.Start != edits[j].Span.Start {
			return edits[i].Span.Start < edits[j].Span.Start
		}
		return edits[i].Span.End < edits[j].Span.End
	})
	var protoEdits []protocol.TextEdit
	for _, ed := range edits {
		protoEdits = append(protoEdits, protocol.TextEdit{
			Range:   codec.RangeForSpan(ed.Span.Start, ed.Span.End),
			NewText: ed.NewText,
		})
	}
	kind := protocol.CodeActionKind("source.fixAll.picolsp")
	return &protocol.CodeAction{
		Title: title,
		Kind:  &kind,
		Edit: &protocol.WorkspaceEdit{
			Changes: map[uri.URI][]protocol.TextEdit{uri.URI(docURI): protoEdits},
		},
	}
}

func itoaSpan(sp source.Span) string {
	return strconv.Itoa(sp.Start) + ":" + strconv.Itoa(sp.End)
}

func (s *Server) CodeAction(ctx context.Context, params *protocol.CodeActionParams) ([]protocol.CommandOrCodeAction, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return []protocol.CommandOrCodeAction{}, nil
	}
	quickfixAllowed := len(params.Context.Only) == 0
	sourceFixAllAllowed := false
	for _, k := range params.Context.Only {
		ks := string(k)
		if len(params.Context.Only) == 0 {
			break
		}
		if ks == "" || ks == "quickfix" || strings.HasPrefix("quickfix", ks+".") {
			quickfixAllowed = true
		}
		if ks == "source.fixAll" || ks == "source.fixAll.picolsp" {
			sourceFixAllAllowed = true
		}
	}
	if !quickfixAllowed && !sourceFixAllAllowed {
		return []protocol.CommandOrCodeAction{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	text, ok := snap.OriginText(docURI)
	if !ok {
		return []protocol.CommandOrCodeAction{}, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	layout := format.NewLayout(text, analysis.DocumentIsCart(docURI))
	layout.MarkMultiLineTokenLines()
	allCurrent := currentDiagnosticsFor(snap, docURI)
	units := s.unitsForDocument(snap, docURI)
	var sourceActions []protocol.CommandOrCodeAction
	if sourceFixAllAllowed {
		if action := lintFixAllActionFor(s, snap, units, docURI, text, codec); action != nil {
			sourceActions = append(sourceActions, action)
		}
	}
	if !quickfixAllowed {
		if sourceActions == nil {
			sourceActions = []protocol.CommandOrCodeAction{}
		}
		return sourceActions, nil
	}

	type matchedDiag struct {
		diag  analysis.Diagnostic
		proto protocol.Diagnostic
	}
	var matched []matchedDiag
	seen := map[int]bool{}
	if len(params.Context.Diagnostics) > 0 {
		for _, clientDiag := range params.Context.Diagnostics {
			code := protocolDiagnosticCodeString(clientDiag)
			if code == "" {
				continue
			}
			startOff, ok1 := codec.PositionToOffset(clientDiag.Range.Start)
			endOff, ok2 := codec.PositionToOffset(clientDiag.Range.End)
			if !ok1 || !ok2 {
				continue
			}
			for i, d := range allCurrent {
				if seen[i] || d.Code != code {
					continue
				}
				if d.Span.Start == startOff && d.Span.End == endOff {
					seen[i] = true
					conv := s.convertDiagnostics(snap, []analysis.Diagnostic{d})
					if len(conv) == 0 {
						break
					}
					matched = append(matched, matchedDiag{diag: d, proto: conv[0]})
					break
				}
			}
		}
	} else {
		rangeStart, ok1 := codec.PositionToOffset(params.Range.Start)
		rangeEnd, ok2 := codec.PositionToOffset(params.Range.End)
		if !ok1 || !ok2 {
			return []protocol.CommandOrCodeAction{}, nil
		}
		if rangeEnd < rangeStart {
			rangeStart, rangeEnd = rangeEnd, rangeStart
		}
		for i, d := range allCurrent {
			if seen[i] {
				continue
			}
			if d.Span.Start > rangeEnd || d.Span.End < rangeStart {
				continue
			}
			seen[i] = true
			conv := s.convertDiagnostics(snap, []analysis.Diagnostic{d})
			if len(conv) == 0 {
				continue
			}
			matched = append(matched, matchedDiag{diag: d, proto: conv[0]})
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].diag.Span.Start != matched[j].diag.Span.Start {
			return matched[i].diag.Span.Start < matched[j].diag.Span.Start
		}
		if matched[i].diag.Span.End != matched[j].diag.Span.End {
			return matched[i].diag.Span.End < matched[j].diag.Span.End
		}
		return matched[i].diag.Code < matched[j].diag.Code
	})
	out := append([]protocol.CommandOrCodeAction(nil), sourceActions...)
	for _, m := range matched {
		if action := suppressActionFor(s, snap, docURI, text, layout, codec, m.diag, m.proto, allCurrent); action != nil {
			out = append(out, action)
		}
		if action := typoActionFor(s, snap, docURI, text, layout, codec, units, m.diag, m.proto); action != nil {
			out = append(out, action)
		}
		if action := malformedCleanupActionFor(s, docURI, text, layout, codec, m.diag, m.proto); action != nil {
			out = append(out, action)
		}
		if action := lintQuickFixActionFor(s, snap, docURI, text, codec, m.diag, m.proto); action != nil {
			out = append(out, action)
		}
	}
	if out == nil {
		out = []protocol.CommandOrCodeAction{}
	}
	return out, nil
}
