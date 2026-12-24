package format

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

// Edit is one origin byte-span replacement (line content only; line endings
// are never included).
type Edit struct {
	Span    source.Span
	NewText string
}

// Result is a formatted document plan.
type Result struct {
	Edits   []Edit
	NewText []byte
}

// FormatError indicates a formatter refusal (token safety or invalid input).
type FormatError struct {
	Message string
}

func (e *FormatError) Error() string { return e.Message }

// BudgetError returns the fixed characters-limit refusal error.
func BudgetError(newUsed, limit int) error {
	return &FormatError{Message: fmt.Sprintf("formatting would exceed PICO-8 character limit: %d / %d", newUsed, limit)}
}

// TokenBudgetError returns the fixed token-limit refusal error.
func TokenBudgetError(newUsed, limit int) error {
	return &FormatError{Message: fmt.Sprintf("formatting would exceed PICO-8 token limit: %d / %d", newUsed, limit)}
}

// BudgetLimitsError returns the combined token+character refusal error.
func BudgetLimitsError(newTokens, tokenLimit, newChars, charLimit int) error {
	return &FormatError{Message: fmt.Sprintf("formatting would exceed PICO-8 limits: tokens %d / %d, characters %d / %d", newTokens, tokenLimit, newChars, charLimit)}
}

type treeInfo struct {
	unary  map[int]bool
	binary map[int]bool
	open   map[int]bool
	close  map[int]bool
	branch map[int]bool
}

func analyzeTree(tree *parser.Tree) *treeInfo {
	ti := &treeInfo{
		unary: map[int]bool{}, binary: map[int]bool{},
		open: map[int]bool{}, close: map[int]bool{}, branch: map[int]bool{},
	}
	if tree == nil || tree.Root == nil {
		return ti
	}
	tokens := tree.Tokens
	direct := func(n *parser.Node) []int {
		if n == nil {
			return nil
		}
		var out []int
		for _, part := range n.Parts {
			if part.Node == nil && part.Token >= 0 {
				out = append(out, part.Token)
			}
		}
		return out
	}
	tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		switch n.Kind {
		case parser.NodeUnaryExpr:
			for _, idx := range direct(n) {
				tok := tokens[idx]
				if tok.Kind == lexer.TokenOperator || (tok.Kind == lexer.TokenKeyword && tok.Text == "not") {
					if tok.Text != "not" {
						ti.unary[idx] = true
					}
					break
				}
			}
		case parser.NodeBinaryExpr:
			for _, idx := range direct(n) {
				tok := tokens[idx]
				if tok.Kind == lexer.TokenOperator || (tok.Kind == lexer.TokenKeyword && (tok.Text == "and" || tok.Text == "or" || tok.Text == "in")) {
					ti.binary[idx] = true
				}
			}
		case parser.NodeCompoundAssignStmt:
			for _, idx := range direct(n) {
				tok := tokens[idx]
				if tok.Kind == lexer.TokenOperator && tok.Text != "(" && tok.Text != ")" && tok.Text != "," && tok.Text != ";" {
					if strings.HasSuffix(tok.Text, "=") {
						ti.binary[idx] = true
					}
				}
			}
		case parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt, parser.NodeFunctionExpr:
			dt := direct(n)
			if len(dt) > 0 {
				for _, idx := range dt {
					if tokens[idx].Text == "function" {
						ti.open[idx] = true
						break
					}
				}
				for i := len(dt) - 1; i >= 0; i-- {
					if tokens[dt[i]].Text == "end" {
						ti.close[dt[i]] = true
						break
					}
				}
			}
		case parser.NodeIfStmt:
			dt := direct(n)
			if len(dt) > 0 {
				for _, idx := range dt {
					switch tokens[idx].Text {
					case "if":
						ti.open[idx] = true
					case "elseif", "else":
						ti.branch[idx] = true
					case "end":
						ti.close[idx] = true
					}
				}
			}
		case parser.NodeWhileStmt:
			dt := direct(n)
			for _, idx := range dt {
				switch tokens[idx].Text {
				case "while":
					ti.open[idx] = true
				case "end":
					ti.close[idx] = true
				}
			}
		case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
			dt := direct(n)
			for _, idx := range dt {
				switch tokens[idx].Text {
				case "for":
					ti.open[idx] = true
				case "end":
					ti.close[idx] = true
				}
			}
		case parser.NodeDoStmt:
			dt := direct(n)
			for _, idx := range dt {
				switch tokens[idx].Text {
				case "do":
					ti.open[idx] = true
				case "end":
					ti.close[idx] = true
				}
			}
		case parser.NodeRepeatStmt:
			dt := direct(n)
			for _, idx := range dt {
				switch tokens[idx].Text {
				case "repeat":
					ti.open[idx] = true
				case "until":
					ti.close[idx] = true
				}
			}
		}
		return true
	})
	return ti
}

func isCommentKind(k lexer.TokenKind) bool {
	return k == lexer.TokenLineComment || k == lexer.TokenLongComment
}

func isWordLike(k lexer.TokenKind) bool {
	return k == lexer.TokenIdentifier || k == lexer.TokenKeyword || k == lexer.TokenNumber ||
		k == lexer.TokenString || k == lexer.TokenLongString
}

func isExprEnd(tok lexer.Token) bool {
	switch tok.Kind {
	case lexer.TokenIdentifier, lexer.TokenNumber, lexer.TokenString, lexer.TokenLongString:
		return true
	case lexer.TokenKeyword:
		return tok.Text == "nil" || tok.Text == "true" || tok.Text == "false"
	case lexer.TokenOperator:
		return tok.Text == ")" || tok.Text == "]" || tok.Text == "}" || tok.Text == "..."
	case lexer.TokenQuestion:
		return true
	}
	return false
}

func isUnarySymbol(tok lexer.Token, idx int, ti *treeInfo) bool {
	if tok.Kind != lexer.TokenOperator {
		return false
	}
	switch tok.Text {
	case "#", "@", "$":
		return true
	case "-", "~", "%":
		if ti != nil && ti.binary[idx] {
			return false
		}
		return true
	}
	return ti != nil && ti.unary[idx]
}

func isBinaryOp(tok lexer.Token, idx int, ti *treeInfo) bool {
	if tok.Kind == lexer.TokenKeyword {
		return tok.Text == "and" || tok.Text == "or" || tok.Text == "in"
	}
	if tok.Kind != lexer.TokenOperator {
		return false
	}
	switch tok.Text {
	case "(", ")", "[", "]", "{", "}", ",", ";", ".", ":", "::", "...":
		return false
	}
	if ti != nil && ti.binary[idx] {
		return true
	}
	if ti != nil && ti.unary[idx] {
		return false
	}
	if tok.Text == "-" || tok.Text == "~" || tok.Text == "%" {
		return false
	}
	return true
}

func lineGap(prev, next lexer.Token, prevIdx, nextIdx int, ti *treeInfo) bool {
	if isCommentKind(next.Kind) {
		return true
	}
	p, n := prev.Text, next.Text
	if n == "," || n == ";" || n == ")" || n == "]" || n == "}" {
		return false
	}
	if p == "(" || p == "[" || p == "{" {
		return false
	}
	if p == "." || p == ":" || p == "::" || n == "." || n == ":" || n == "::" {
		if (p == "." && strings.HasPrefix(n, ".")) || (p == ":" && strings.HasPrefix(n, ":")) {
			return true
		}
		return false
	}
	if p == "?" {
		return false
	}
	if isUnarySymbol(prev, prevIdx, ti) {
		if (p == "-" && strings.HasPrefix(n, "-")) || (p == "~" && (strings.HasPrefix(n, "~") || strings.HasPrefix(n, "="))) ||
			(p == "/" && strings.HasPrefix(n, "/")) {
			return true
		}
		return false
	}
	if isBinaryOp(prev, prevIdx, ti) || isBinaryOp(next, nextIdx, ti) {
		return true
	}
	if p == "," || p == ";" {
		return true
	}
	if n == "(" || n == "[" || n == "{" {
		if prev.Kind == lexer.TokenKeyword {
			return p != "function"
		}
		if isExprEnd(prev) || prev.Kind == lexer.TokenIdentifier {
			return false
		}
		if isCommentKind(prev.Kind) {
			return true
		}
		return false
	}
	if (next.Kind == lexer.TokenString || next.Kind == lexer.TokenLongString) && isExprEnd(prev) && prev.Kind != lexer.TokenKeyword {
		return false
	}
	if prev.Kind == lexer.TokenKeyword {
		return true
	}
	if next.Kind == lexer.TokenKeyword {
		return true
	}
	if isExprEnd(prev) && isExprEnd(next) {
		return true
	}
	return true
}

func wouldBeDirectiveText(check string) bool {
	if idx := strings.IndexByte(check, 0); idx >= 0 {
		check = check[:idx]
	}
	if !strings.Contains(check, "#include") {
		return false
	}
	return len(assembly.NestedDirectiveSites(append([]byte(check), '\n'))) > 0
}

// avoidDirectiveCreation keeps code that formats to a #include-shaped line out
// of directive recognition by separating the unary '#' from the identifier.
// The token stream is unchanged; only a whitespace byte is inserted. The
// loader-normalized line content may start at startRel within content because
// a preceding bare CR can consume a byte.
func avoidDirectiveCreation(content, loaderContent string, startRel int) string {
	check := loaderContent
	if strings.HasPrefix(check, "\xEF\xBB\xBF") {
		check = "   " + check[3:]
	}
	if !wouldBeDirectiveText(check) {
		return content
	}
	i := 0
	for i < len(check) && (check[i] == ' ' || check[i] == '\t') {
		i++
	}
	if i < len(check) && check[i] == '#' && strings.HasPrefix(check[i:], "#include") {
		at := startRel + i
		if at >= 0 && at < len(content) && content[at] == '#' {
			return content[:at+1] + " " + content[at+1:]
		}
	}
	return content
}

type loaderLineRef struct {
	ci       int // index into CodeView.Lines, or -1
	startRel int // start offset within the raw code line content
	trimLast bool
}

func (r loaderLineRef) contentFor(content string) string {
	start := r.startRel
	if start < 0 {
		start = 0
	}
	if start > len(content) {
		start = len(content)
	}
	end := len(content)
	if r.trimLast && end > 0 {
		end--
	}
	if end < start {
		end = start
	}
	part := content[start:end]
	if idx := strings.IndexByte(part, 0); idx >= 0 {
		part = part[:idx]
	}
	return part
}

type loaderLineView struct {
	refs        []loaderLineRef
	byLine      map[int]int
	origMarkers []bool
}

// buildLoaderLineView models cart loader/assembly line scanning over the raw
// root code: CRLF and LF are line endings, a bare CR consumes the following
// byte, trailing bare CR at EOF drops the preceding byte, and NUL truncates
// line content.
func buildLoaderLineView(cv *CodeView) *loaderLineView {
	view := &loaderLineView{byLine: map[int]int{}}
	if cv == nil {
		return view
	}
	text := cv.Text
	limit := len(text)
	if limit > 0 && text[limit-1] == '\r' {
		limit--
		if limit > 0 {
			limit--
		}
	}
	lineIndexFor := func(off int) int {
		if len(cv.Lines) == 0 {
			return -1
		}
		i := sort.Search(len(cv.Lines), func(i int) bool { return cv.Lines[i].End > off })
		if i >= len(cv.Lines) {
			i = len(cv.Lines) - 1
		}
		if i >= 0 && off >= cv.Lines[i].Start && off <= cv.Lines[i].ContentEnd {
			return i
		}
		if i > 0 && off >= cv.Lines[i-1].Start && off <= cv.Lines[i-1].ContentEnd {
			return i - 1
		}
		return -1
	}
	endsWithCR := len(text) > 0 && text[len(text)-1] == '\r'
	for i := 0; i < limit; {
		start := i
		for i < limit && text[i] != '\n' && text[i] != '\r' {
			i++
		}
		ci := lineIndexFor(start)
		ref := loaderLineRef{ci: ci, startRel: -1}
		if ci >= 0 {
			ref.startRel = start - cv.Lines[ci].Start
			if ref.startRel < 0 {
				ref.startRel = 0
			}
			ref.trimLast = endsWithCR && i == limit && i < cv.Lines[ci].ContentEnd
			if _, exists := view.byLine[ci]; !exists {
				view.byLine[ci] = len(view.refs)
			}
		}
		view.refs = append(view.refs, ref)
		if i < limit {
			if text[i] == '\r' {
				i += 2
			} else {
				i++
			}
		}
	}
	view.origMarkers = make([]bool, len(view.refs))
	contentLines := 0
	for k, ref := range view.refs {
		content := ""
		if ref.ci >= 0 {
			cl := cv.Lines[ref.ci]
			content = ref.contentFor(string(cv.Text[cl.Start:cl.ContentEnd]))
		}
		if k > 0 && k < len(view.refs)-1 && contentLines > 0 && content == "-->8" {
			view.origMarkers[k] = true
			contentLines = 0
			continue
		}
		contentLines++
	}
	return view
}

func candidateCodeView(cv *CodeView, outputs map[int]string) *CodeView {
	if cv == nil {
		return &CodeView{Text: []byte{}}
	}
	raw := make([]byte, 0, len(cv.Text))
	lines := make([]CodeLine, 0, len(cv.Lines))
	pos := 0
	for _, cl := range cv.Lines {
		if cl.Start > pos {
			raw = append(raw, cv.Text[pos:cl.Start]...)
		}
		start := len(raw)
		if out, ok := outputs[cl.OriginLine]; ok {
			raw = append(raw, out...)
		} else {
			raw = append(raw, cv.Text[cl.Start:cl.ContentEnd]...)
		}
		contentEnd := len(raw)
		if cl.End > cl.ContentEnd {
			raw = append(raw, cv.Text[cl.ContentEnd:cl.End]...)
		}
		lines = append(lines, CodeLine{
			Index: cl.Index, OriginLine: cl.OriginLine,
			Start: start, ContentEnd: contentEnd, End: len(raw),
		})
		pos = cl.End
	}
	if pos < len(cv.Text) {
		raw = append(raw, cv.Text[pos:]...)
	}
	c := &CodeView{Text: raw, Lines: lines, LineByOrigin: map[int]int{}}
	for i, ln := range lines {
		c.LineByOrigin[ln.OriginLine] = i
	}
	return c
}

func candidateDirectiveData(cand *CodeView) (map[int]bool, map[int]int) {
	dirs := map[int]bool{}
	kwRel := map[int]int{}
	if cand == nil || len(cand.Lines) == 0 {
		return dirs, kwRel
	}
	normData, origins := assembly.NormalizeRootCode(cand.Text)
	if bytes.HasPrefix(normData, []byte{0xEF, 0xBB, 0xBF}) {
		normData[0], normData[1], normData[2] = ' ', ' ', ' '
	}
	findLine := func(rawOff int) int {
		i := sort.Search(len(cand.Lines), func(i int) bool { return cand.Lines[i].End > rawOff })
		if i >= len(cand.Lines) {
			i = len(cand.Lines) - 1
		}
		if i >= 0 && rawOff >= cand.Lines[i].Start && rawOff <= cand.Lines[i].ContentEnd {
			return i
		}
		if i > 0 && rawOff >= cand.Lines[i-1].Start && rawOff <= cand.Lines[i-1].ContentEnd {
			return i - 1
		}
		return -1
	}
	for _, site := range assembly.NestedDirectiveSites(normData) {
		lead := 0
		for site.LineStart+lead < site.ContentEnd &&
			(normData[site.LineStart+lead] == ' ' || normData[site.LineStart+lead] == '\t') {
			lead++
		}
		kwNorm := site.LineStart + lead
		if kwNorm < 0 || kwNorm >= len(origins) || origins[kwNorm] < 0 {
			continue
		}
		rawKw := origins[kwNorm]
		ci := findLine(rawKw)
		if ci < 0 {
			continue
		}
		originLine := cand.Lines[ci].OriginLine
		dirs[originLine] = true
		if _, exists := kwRel[originLine]; !exists {
			kwRel[originLine] = rawKw - cand.Lines[ci].Start
		}
	}
	return dirs, kwRel
}

func sameIntSet(a, b map[int]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func pickRevertOutput(outputs map[int]string, current, original map[int]bool) int {
	best := -1
	for line := range current {
		if !original[line] {
			if _, ok := outputs[line]; ok && line > best {
				best = line
			}
		}
	}
	if best >= 0 {
		return best
	}
	var diff []int
	for line := range current {
		if !original[line] {
			diff = append(diff, line)
		}
	}
	for line := range original {
		if !current[line] {
			diff = append(diff, line)
		}
	}
	sort.Ints(diff)
	for _, line := range diff {
		best = -1
		for outLine := range outputs {
			if outLine <= line && outLine > best {
				best = outLine
			}
		}
		if best >= 0 {
			return best
		}
	}
	best = -1
	for outLine := range outputs {
		if outLine > best {
			best = outLine
		}
	}
	return best
}

// stabilizeFormatOutputs re-evaluates loader-normalized directives and cart
// markers after all line edits, adjusting spacing or dropping an edit when an
// earlier whitespace-only line edit changed bare-CR byte consumption.
func stabilizeFormatOutputs(layout *Layout, cv *CodeView, origView *loaderLineView, outputs map[int]string) {
	if layout == nil || cv == nil || len(outputs) == 0 {
		return
	}
	origMarkers := map[int]bool{}
	if origView != nil {
		for k, ref := range origView.refs {
			if origView.origMarkers[k] && ref.ci >= 0 && ref.ci < len(cv.Lines) {
				origMarkers[cv.Lines[ref.ci].OriginLine] = true
			}
		}
	}
	origDirs := map[int]bool{}
	for line := range cv.DirectiveLineSet {
		origDirs[line] = true
	}
	for _, dl := range cv.Directives {
		origDirs[dl.LineIndex] = true
	}
	maxIter := len(outputs)*2 + 8
	for iter := 0; iter < maxIter && len(outputs) > 0; iter++ {
		cand := candidateCodeView(cv, outputs)
		changed := false
		if layout.IsCart {
			candView := buildLoaderLineView(cand)
			candMarkers := map[int]bool{}
			for k, ref := range candView.refs {
				if candView.origMarkers[k] && ref.ci >= 0 && ref.ci < len(cand.Lines) {
					candMarkers[cand.Lines[ref.ci].OriginLine] = true
				}
			}
			if !sameIntSet(candMarkers, origMarkers) {
				if revert := pickRevertOutput(outputs, candMarkers, origMarkers); revert >= 0 {
					delete(outputs, revert)
					changed = true
				}
			}
		}
		if changed {
			continue
		}
		candDirs, kwRel := candidateDirectiveData(cand)
		if !sameIntSet(candDirs, origDirs) {
			var diff []int
			for line := range candDirs {
				if !origDirs[line] {
					diff = append(diff, line)
				}
			}
			for line := range origDirs {
				if !candDirs[line] {
					diff = append(diff, line)
				}
			}
			sort.Ints(diff)
			for _, line := range diff {
				if !candDirs[line] || origDirs[line] {
					continue
				}
				out, ok := outputs[line]
				if !ok {
					continue
				}
				rel, ok := kwRel[line]
				if !ok || rel < 0 || rel >= len(out) || out[rel] != '#' ||
					!strings.HasPrefix(out[rel:], "#include") {
					continue
				}
				outputs[line] = out[:rel+1] + " " + out[rel+1:]
				changed = true
				break
			}
			if !changed {
				if revert := pickRevertOutput(outputs, candDirs, origDirs); revert >= 0 {
					delete(outputs, revert)
					changed = true
				}
			}
		}
		if !changed {
			return
		}
	}
}

func whitespaceLineOutputs(layout *Layout, opts Options) (map[int]string, error) {
	cv := layout.Code
	if cv == nil || len(cv.Lines) == 0 {
		return map[int]string{}, nil
	}
	norm := opts.normalized()
	tabSize, insertSpaces := norm.TabSize, norm.InsertSpaces
	// Blank directive lines in ParseText for parser state/roles.
	sanitized := append([]byte(nil), cv.ParseText...)
	for _, dl := range cv.Directives {
		start, end := dl.CodeStart, dl.CodeEnd
		if start < 0 || end > len(sanitized) || start > end {
			continue
		}
		for i := start; i < end; i++ {
			sanitized[i] = ' '
		}
	}
	tree := parser.Parse(sanitized)
	ti := analyzeTree(tree)
	tokens := tree.Tokens
	lineTokens := make([][]int, len(cv.Lines))
	// Assign each token to its starting code line.
	li := 0
	for idx, tok := range tokens {
		if tok.Kind == lexer.TokenEOF || tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline {
			continue
		}
		off := tok.Span.Start
		for li < len(cv.Lines) && off >= cv.Lines[li].ContentEnd && off >= cv.Lines[li].End {
			li++
		}
		if li >= len(cv.Lines) {
			// token at EOF
			continue
		}
		// If token starts on a line ending boundary treat as previous line.
		if off < cv.Lines[li].Start {
			continue
		}
		lineTokens[li] = append(lineTokens[li], idx)
	}
	// Identify multi-line tokens and mark covered origin lines untouched.
	originLines := layout.Lines
	layout.markMultiLineTokens(tokens, cv.ParseText)
	outputs := map[int]string{}
	loaderView := buildLoaderLineView(cv)
	depth := 0
	groupDepth := 0
	indentStr := func(level int) string {
		if level < 0 {
			level = 0
		}
		if insertSpaces {
			return strings.Repeat(" ", level*tabSize)
		}
		return strings.Repeat("\t", level)
	}
	for ci, cl := range cv.Lines {
		originLine := cl.OriginLine
		if originLine < 0 || originLine >= len(originLines) {
			continue
		}
		ol := originLines[originLine]
		originalContent := layout.Text[ol.Start:ol.ContentEnd]
		// Tab marker resets context and is never edited.
		if cv.MarkerLines[originLine] {
			depth = 0
			groupDepth = 0
			continue
		}
		if cv.DirectiveLineSet[originLine] {
			continue
		}
		_ = originalContent
		idxs := lineTokens[ci]
		var codeIdxs, commentIdxs []int
		for _, tiIdx := range idxs {
			tok := tokens[tiIdx]
			if isCommentKind(tok.Kind) {
				commentIdxs = append(commentIdxs, tiIdx)
			} else {
				codeIdxs = append(codeIdxs, tiIdx)
			}
		}
		// Find first code token for indentation dedent/closing-delimiter checks.
		firstCode := -1
		if len(codeIdxs) > 0 {
			firstCode = codeIdxs[0]
		}
		groupBefore := groupDepth
		indentLevel := depth
		if firstCode >= 0 && (ti.close[firstCode] || ti.branch[firstCode]) {
			indentLevel = depth - 1
		}
		if groupBefore > 0 {
			closingDelim := false
			if firstCode >= 0 {
				tok := tokens[firstCode]
				closingDelim = tok.Kind == lexer.TokenOperator &&
					(tok.Text == ")" || tok.Text == "]" || tok.Text == "}")
			}
			if !closingDelim {
				indentLevel++
			}
		}
		indent := indentStr(indentLevel)
		bomPrefix := ""
		if originLine == 0 && len(layout.BOM) > 0 && len(originalContent) >= len(layout.BOM) && bytes.Equal(originalContent[:len(layout.BOM)], layout.BOM) {
			bomPrefix = string(layout.BOM)
		}
		untouched := cv.MultiLineTokenLines[originLine]
		if !untouched {
			var newContent string
			if len(codeIdxs) == 0 && len(commentIdxs) == 0 {
				newContent = bomPrefix
			} else if len(codeIdxs) == 0 {
				var cb strings.Builder
				for _, ciIdx := range commentIdxs {
					cb.WriteString(tokens[ciIdx].Text)
				}
				newContent = indent + cb.String()
				if bomPrefix != "" {
					newContent = bomPrefix + newContent
				}
			} else {
				var sb strings.Builder
				sb.WriteString(bomPrefix)
				sb.WriteString(indent)
				var prevTok lexer.Token
				prevIdx := -1
				havePrev := false
				for _, tiIdx := range idxs {
					tok := tokens[tiIdx]
					if tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline {
						continue
					}
					if havePrev {
						if lineGap(prevTok, tok, prevIdx, tiIdx, ti) {
							sb.WriteByte(' ')
						}
					}
					sb.WriteString(tok.Text)
					prevTok, prevIdx, havePrev = tok, tiIdx, true
					if isCommentKind(tok.Kind) && tok.Kind == lexer.TokenLineComment {
						break
					}
				}
				newContent = sb.String()
			}
			loaderHas := false
			loaderIdx := -1
			loaderContent := ""
			if k, ok := loaderView.byLine[ci]; ok {
				loaderHas = true
				loaderIdx = k
				ref := loaderView.refs[k]
				loaderContent = ref.contentFor(newContent)
				newContent = avoidDirectiveCreation(newContent, loaderContent, ref.startRel)
				loaderContent = ref.contentFor(newContent)
			}
			current := string(originalContent)
			if newContent != current {
				skip := false
				if layout.IsCart {
					if cart.IsSectionDelimiter([]byte(newContent)) {
						skip = true
					}
					if !skip && loaderHas {
						if loaderView.origMarkers[loaderIdx] {
							skip = true
						} else if loaderContent == "-->8" &&
							loaderIdx > 0 && loaderIdx < len(loaderView.refs)-1 &&
							!loaderView.origMarkers[loaderIdx-1] {
							skip = true
						}
					}
				}
				if !skip {
					outputs[originLine] = newContent
				}
			}
		}
		// Update block/group state from tokens on this line regardless of edits.
		for _, tiIdx := range codeIdxs {
			tok := tokens[tiIdx]
			if ti.open[tiIdx] {
				depth++
			}
			if ti.close[tiIdx] {
				if depth > 0 {
					depth--
				}
			}
			switch tok.Text {
			case "(", "[", "{":
				groupDepth++
			case ")", "]", "}":
				if groupDepth > 0 {
					groupDepth--
				}
			}
		}
	}
	return outputs, nil
}

func applyWhitespaceLineEdits(layout *Layout, outputs map[int]string, startLine, endLine int) ([]Edit, []byte, error) {
	var edits []Edit
	for originLine, newContent := range outputs {
		if startLine >= 0 && (originLine < startLine || originLine > endLine) {
			continue
		}
		if originLine < 0 || originLine >= len(layout.Lines) {
			continue
		}
		ol := layout.Lines[originLine]
		if ol.ContentEnd < ol.Start {
			continue
		}
		orig := layout.Text[ol.Start:ol.ContentEnd]
		if string(orig) == newContent {
			continue
		}
		edits = append(edits, Edit{
			Span:    source.Span{Start: ol.Start, End: ol.ContentEnd},
			NewText: newContent,
		})
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].Span.Start != edits[j].Span.Start {
			return edits[i].Span.Start < edits[j].Span.Start
		}
		return edits[i].Span.End < edits[j].Span.End
	})
	newSize := len(layout.Text)
	pos := 0
	for _, e := range edits {
		if e.Span.Start < pos || e.Span.Start > e.Span.End || e.Span.End > len(layout.Text) {
			return nil, nil, &FormatError{Message: "internal formatter edit out of range"}
		}
		newSize += len(e.NewText) - e.Span.Len()
		pos = e.Span.End
	}
	newText := make([]byte, 0, newSize)
	pos = 0
	for _, e := range edits {
		newText = append(newText, layout.Text[pos:e.Span.Start]...)
		newText = append(newText, e.NewText...)
		pos = e.Span.End
	}
	newText = append(newText, layout.Text[pos:]...)
	// Verify token stream invariance on code text.
	if err := verifyTokenInvariant(layout.Text, newText, layout.IsCart); err != nil {
		return nil, nil, err
	}
	return edits, newText, nil
}

func codeTextForDocument(text []byte, isCart bool, keepDirectives bool) []byte {
	if isCart {
		c := cart.Parse(text)
		if c == nil {
			return nil
		}
		code := c.RootCode()
		if keepDirectives {
			return code
		}
		return code
	}
	return text
}

func tokenSignature(src []byte) [][2]string {
	// Replace BOM bytes with spaces to align with parse text behavior.
	parse := append([]byte(nil), src...)
	if len(parse) >= 3 && bytes.Equal(parse[:3], []byte{0xEF, 0xBB, 0xBF}) {
		for i := 0; i < 3; i++ {
			parse[i] = ' '
		}
	}
	res := lexer.Lex(parse)
	out := make([][2]string, 0, len(res.Tokens))
	for _, tok := range res.Tokens {
		if tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline || tok.Kind == lexer.TokenEOF {
			continue
		}
		out = append(out, [2]string{tok.Kind.String(), tok.Text})
	}
	return out
}

func verifyTokenInvariant(original, formatted []byte, isCart bool) error {
	origCode := codeTextForDocument(original, isCart, true)
	newCode := codeTextForDocument(formatted, isCart, true)
	a := tokenSignature(origCode)
	b := tokenSignature(newCode)
	if len(a) != len(b) {
		return &FormatError{Message: fmt.Sprintf("formatted token stream differs from input (%d tokens vs %d)", len(b), len(a))}
	}
	for i := range a {
		if a[i] != b[i] {
			return &FormatError{Message: "formatted token stream differs from input at token " + fmt.Sprint(i)}
		}
	}
	return nil
}

func FormatWhitespaceDocument(text []byte, isCart bool, opts Options) (*Result, error) {
	layout := NewLayout(text, isCart)
	outputs, err := whitespaceLineOutputs(layout, opts)
	if err != nil {
		return nil, err
	}
	stabilizeFormatOutputs(layout, layout.Code, buildLoaderLineView(layout.Code), outputs)
	edits, newText, err := applyWhitespaceLineEdits(layout, outputs, -1, -1)
	if err != nil {
		return nil, err
	}
	return &Result{Edits: edits, NewText: newText}, nil
}

func FormatWhitespaceRange(text []byte, isCart bool, opts Options, startLine, endLine int) (*Result, error) {
	layout := NewLayout(text, isCart)
	if startLine > endLine {
		startLine, endLine = endLine, startLine
	}
	if startLine < 0 {
		startLine = 0
	}
	if endLine >= len(layout.Lines) {
		endLine = len(layout.Lines) - 1
	}
	outputs, err := whitespaceLineOutputs(layout, opts)
	if err != nil {
		return nil, err
	}
	filtered := make(map[int]string, len(outputs))
	for line, content := range outputs {
		if line >= startLine && line <= endLine {
			filtered[line] = content
		}
	}
	stabilizeFormatOutputs(layout, layout.Code, buildLoaderLineView(layout.Code), filtered)
	edits, newText, err := applyWhitespaceLineEdits(layout, filtered, startLine, endLine)
	if err != nil {
		return nil, err
	}
	return &Result{Edits: edits, NewText: newText}, nil
}
