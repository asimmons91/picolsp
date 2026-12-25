// Package editing computes PICO-8-aware Enter and indentation edit plans.
package editing

import (
	"bytes"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

const (
	// DefaultTabSize is the formatter-compatible default indentation width.
	DefaultTabSize = 2
	// MaxTabSize bounds client-provided indentation widths.
	MaxTabSize = 16
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Options controls indentation for an edit plan.
type Options struct {
	TabSize      int
	InsertSpaces bool
}

func (o Options) normalized() Options {
	if o.TabSize <= 0 {
		o.TabSize = DefaultTabSize
	}
	if o.TabSize > MaxTabSize {
		o.TabSize = MaxTabSize
	}
	return o
}

func (o Options) unit() string {
	if o.InsertSpaces {
		return strings.Repeat(" ", o.TabSize)
	}
	return "\t"
}

// Edit is an origin byte-span replacement in the requested document.
type Edit struct {
	Span    source.Span
	NewText string
}

// Plan is the result of an Enter/indentation decision. When Apply is false,
// the caller should use its normal newline behavior. Cursor is a byte offset
// in the post-edit document text.
type Plan struct {
	Apply  bool
	Edits  []Edit
	Cursor int
}

type actionKind int

const (
	actionPass actionKind = iota
	actionBlock
	actionBody
	actionSame
)

type lineClass struct {
	action     actionKind
	closer     string
	baseIndent string
	bodyIndent string
	ok         bool
}

type funcInfo struct {
	node           *parser.Node
	functionTok    int
	paramsCloseTok int
	endTok         int
}

type treeModel struct {
	tree       *parser.Tree
	starts     map[int]*parser.Node
	branches   map[int]*parser.Node
	funcs      []funcInfo
	lineTokens []int
	lineStart  int
	lineEnd    int
}

func buildTreeModel(layout *format.Layout, originLine int) *treeModel {
	cv := layout.Code
	cl, ok := cv.CodeLineByOrigin(originLine)
	if !ok {
		return nil
	}
	parseText := append([]byte(nil), cv.ParseText...)
	if bytes.HasPrefix(parseText, utf8BOM) {
		for i := 0; i < len(utf8BOM) && i < len(parseText); i++ {
			parseText[i] = ' '
		}
	}
	for _, dl := range cv.Directives {
		start, end := dl.CodeStart, dl.CodeEnd
		if start < 0 || end > len(parseText) || start > end {
			continue
		}
		for i := start; i < end; i++ {
			parseText[i] = ' '
		}
	}
	tree := parser.Parse(parseText)
	model := &treeModel{
		tree:       tree,
		starts:     map[int]*parser.Node{},
		branches:   map[int]*parser.Node{},
		lineStart:  cl.Start,
		lineEnd:    cl.ContentEnd,
		lineTokens: nil,
	}
	for idx, tok := range tree.Tokens {
		if tok.Kind == lexer.TokenEOF || tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.Start >= cl.Start && tok.Span.Start < cl.ContentEnd {
			model.lineTokens = append(model.lineTokens, idx)
		}
	}
	tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		switch n.Kind {
		case parser.NodeIfStmt:
			model.noteStart(n, "if")
			for _, idx := range directTokens(n) {
				text := tree.Token(idx).Text
				if text == "elseif" || text == "else" {
					model.branches[idx] = n
				}
			}
		case parser.NodeShorthandIfStmt:
			model.noteStart(n, "if")
		case parser.NodeWhileStmt:
			model.noteStart(n, "while")
		case parser.NodeShorthandWhileStmt:
			model.noteStart(n, "while")
		case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
			model.noteStart(n, "for")
		case parser.NodeRepeatStmt:
			model.noteStart(n, "repeat")
		case parser.NodeDoStmt:
			model.noteStart(n, "do")
		case parser.NodeFunctionStmt:
			model.noteStart(n, "function")
			model.funcs = append(model.funcs, funcNodeInfo(tree, n))
		case parser.NodeLocalFunctionStmt:
			model.noteStart(n, "local")
			model.funcs = append(model.funcs, funcNodeInfo(tree, n))
		case parser.NodeFunctionExpr:
			model.funcs = append(model.funcs, funcNodeInfo(tree, n))
		}
		return true
	})
	return model
}

func (m *treeModel) noteStart(n *parser.Node, firstText string) {
	for _, idx := range directTokens(n) {
		if m.tree.Token(idx).Text == firstText {
			if _, exists := m.starts[idx]; !exists {
				m.starts[idx] = n
			}
			return
		}
	}
}

func directTokens(n *parser.Node) []int {
	if n == nil {
		return nil
	}
	out := make([]int, 0, len(n.Parts))
	for _, part := range n.Parts {
		if part.Node == nil && part.Token >= 0 {
			out = append(out, part.Token)
		}
	}
	return out
}

func funcNodeInfo(tree *parser.Tree, n *parser.Node) funcInfo {
	info := funcInfo{node: n, functionTok: -1, paramsCloseTok: -1, endTok: -1}
	for _, part := range n.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeFunctionParams {
				for i := len(part.Node.Parts) - 1; i >= 0; i-- {
					p := part.Node.Parts[i]
					if p.Node == nil && p.Token >= 0 && tree.Token(p.Token).Text == ")" {
						info.paramsCloseTok = p.Token
						break
					}
				}
			}
			continue
		}
		if part.Token < 0 {
			continue
		}
		text := tree.Token(part.Token).Text
		switch text {
		case "function":
			if info.functionTok < 0 {
				info.functionTok = part.Token
			}
		case "end":
			info.endTok = part.Token
		}
	}
	return info
}

func (m *treeModel) tokenOnLine(idx int) bool {
	if idx < 0 {
		return false
	}
	tok := m.tree.Token(idx)
	return tok.Span.Start >= m.lineStart && tok.Span.Start < m.lineEnd
}

func (m *treeModel) firstDirectOnLineAfter(n *parser.Node, after int, texts ...string) int {
	want := make(map[string]bool, len(texts))
	for _, t := range texts {
		want[t] = true
	}
	for _, idx := range directTokens(n) {
		if idx <= after {
			continue
		}
		if want[m.tree.Token(idx).Text] && m.tokenOnLine(idx) {
			return idx
		}
	}
	return -1
}

func (m *treeModel) directCloseOnLine(n *parser.Node, closeText string) bool {
	for _, idx := range directTokens(n) {
		if m.tree.Token(idx).Text == closeText && m.tokenOnLine(idx) {
			return true
		}
	}
	return false
}

func (m *treeModel) funcInfoFor(n *parser.Node) (funcInfo, bool) {
	for _, info := range m.funcs {
		if info.node == n {
			return info, true
		}
	}
	return funcInfo{}, false
}

func baseIndentForLine(layout *format.Layout, originLine int) string {
	if layout == nil || originLine < 0 || originLine >= len(layout.Lines) {
		return ""
	}
	ol := layout.Lines[originLine]
	content := layout.Text[ol.Start:ol.ContentEnd]
	baseStart := 0
	start := 0
	if originLine == 0 && len(layout.BOM) > 0 && bytes.HasPrefix(content, layout.BOM) {
		start = len(layout.BOM)
		if start > len(content) {
			start = len(content)
		}
		baseStart = start
	}
	for start < len(content) && (content[start] == ' ' || content[start] == '\t') {
		start++
	}
	return string(content[baseStart:start])
}

func hasCodeTokensAfterSemicolons(tree *parser.Tree, lineTokens []int, afterIdx int) bool {
	for _, idx := range lineTokens {
		if idx <= afterIdx {
			continue
		}
		if tree.Token(idx).Text == ";" {
			continue
		}
		return true
	}
	return false
}

func classifyWithLayout(layout *format.Layout, originLine int, opts Options) lineClass {
	cls := lineClass{action: actionPass}
	if layout == nil || layout.Code == nil || originLine < 0 || originLine >= len(layout.Lines) {
		return cls
	}
	if layout.Code.MarkerLines[originLine] || layout.Code.DirectiveLineSet[originLine] {
		return cls
	}
	if _, ok := layout.Code.CodeLineByOrigin(originLine); !ok {
		return cls
	}
	layout.MarkMultiLineTokenLines()
	if layout.Code.MultiLineTokenLines[originLine] {
		return cls
	}
	base := baseIndentForLine(layout, originLine)
	cls.baseIndent = base
	cls.bodyIndent = base + opts.normalized().unit()
	m := buildTreeModel(layout, originLine)
	if m == nil {
		return cls
	}
	if len(m.lineTokens) == 0 {
		cls.ok = true
		return cls
	}
	first := m.lineTokens[0]
	last := m.lineTokens[len(m.lineTokens)-1]
	tree := m.tree
	tokens := tree.Tokens

	finish := func(action actionKind, closer string) lineClass {
		cls.action = action
		cls.closer = closer
		cls.ok = true
		return cls
	}

	if n, ok := m.starts[first]; ok {
		switch n.Kind {
		case parser.NodeShorthandIfStmt, parser.NodeShorthandWhileStmt:
			return finish(actionSame, "")
		case parser.NodeIfStmt:
			if m.directCloseOnLine(n, "end") {
				return finish(actionPass, "")
			}
			sep := m.firstDirectOnLineAfter(n, first, "then", "do")
			if sep < 0 {
				return finish(actionSame, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, sep) {
				return finish(actionBlock, "end")
			}
			return finish(actionBody, "")
		case parser.NodeWhileStmt:
			if m.directCloseOnLine(n, "end") {
				return finish(actionPass, "")
			}
			sep := m.firstDirectOnLineAfter(n, first, "do")
			if sep < 0 {
				return finish(actionSame, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, sep) {
				return finish(actionBlock, "end")
			}
			return finish(actionBody, "")
		case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
			if m.directCloseOnLine(n, "end") {
				return finish(actionPass, "")
			}
			sep := m.firstDirectOnLineAfter(n, first, "do")
			if sep < 0 {
				return finish(actionSame, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, sep) {
				return finish(actionBlock, "end")
			}
			return finish(actionBody, "")
		case parser.NodeDoStmt:
			if m.directCloseOnLine(n, "end") {
				return finish(actionPass, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, first) {
				return finish(actionBlock, "end")
			}
			return finish(actionBody, "")
		case parser.NodeRepeatStmt:
			if m.directCloseOnLine(n, "until") {
				return finish(actionPass, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, first) {
				return finish(actionBlock, "until")
			}
			return finish(actionBody, "")
		case parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt:
			if m.directCloseOnLine(n, "end") {
				return finish(actionPass, "")
			}
			info, ok := m.funcInfoFor(n)
			if !ok || info.paramsCloseTok < 0 || !m.tokenOnLine(info.paramsCloseTok) {
				return finish(actionPass, "")
			}
			if !hasCodeTokensAfterSemicolons(tree, m.lineTokens, info.paramsCloseTok) {
				return finish(actionBlock, "end")
			}
			return finish(actionBody, "")
		}
	}
	if n, ok := m.branches[first]; ok {
		if m.directCloseOnLine(n, "end") {
			return finish(actionPass, "")
		}
		if tokens[first].Text == "elseif" {
			sep := m.firstDirectOnLineAfter(n, first, "then", "do")
			if sep < 0 {
				return finish(actionSame, "")
			}
		}
		return finish(actionBody, "")
	}
	if tokens[first].Kind == lexer.TokenKeyword && (tokens[first].Text == "if" || tokens[first].Text == "while") {
		return finish(actionSame, "")
	}
	for _, info := range m.funcs {
		if info.node.Kind != parser.NodeFunctionExpr {
			continue
		}
		if info.functionTok < 0 || !m.tokenOnLine(info.functionTok) {
			continue
		}
		if m.directCloseOnLine(info.node, "end") {
			return finish(actionPass, "")
		}
		if info.paramsCloseTok < 0 || !m.tokenOnLine(info.paramsCloseTok) {
			return finish(actionPass, "")
		}
		if last == info.paramsCloseTok {
			return finish(actionBlock, "end")
		}
		if last > info.paramsCloseTok {
			return finish(actionBody, "")
		}
	}
	cls.ok = true
	return cls
}

func lineIndexForOffset(lines []format.Line, offset int) int {
	if len(lines) == 0 {
		return -1
	}
	i := sort.Search(len(lines), func(i int) bool { return lines[i].End > offset })
	if i >= len(lines) {
		i = len(lines) - 1
	}
	if offset >= lines[i].Start && offset <= lines[i].ContentEnd {
		return i
	}
	if i > 0 && offset >= lines[i-1].Start && offset <= lines[i-1].ContentEnd {
		return i - 1
	}
	return -1
}

func lineEndingFor(layout *format.Layout, originLine int) string {
	if layout != nil && originLine >= 0 && originLine < len(layout.Lines) {
		ol := layout.Lines[originLine]
		if e := string(layout.Text[ol.ContentEnd:ol.End]); e != "" {
			return e
		}
	}
	counts := map[string]int{}
	var order []string
	if layout != nil {
		for _, ln := range layout.Lines {
			e := string(layout.Text[ln.ContentEnd:ln.End])
			if e == "" {
				continue
			}
			if counts[e] == 0 {
				order = append(order, e)
			}
			counts[e]++
		}
	}
	best := ""
	for _, e := range order {
		if counts[e] > counts[best] {
			best = e
		}
	}
	if best == "" {
		return "\n"
	}
	return best
}

// PlanEnter computes the smart-Enter decision at cursor byte offset. A false
// Plan.Apply means the caller should perform normal Enter.
func PlanEnter(text []byte, isCart bool, offset int, opts Options) Plan {
	opts = opts.normalized()
	layout := format.NewLayout(text, isCart)
	originLine := lineIndexForOffset(layout.Lines, offset)
	if originLine < 0 || originLine >= len(layout.Lines) {
		return Plan{}
	}
	ol := layout.Lines[originLine]
	if offset < ol.Start || offset > ol.ContentEnd {
		return Plan{}
	}
	for i := offset; i < ol.ContentEnd; i++ {
		if text[i] != ' ' && text[i] != '\t' {
			return Plan{}
		}
	}
	cls := classifyWithLayout(layout, originLine, opts)
	if !cls.ok || cls.action == actionPass {
		return Plan{}
	}
	eol := lineEndingFor(layout, originLine)
	var newText string
	var prefixLen int
	switch cls.action {
	case actionBlock:
		newText = eol + cls.bodyIndent + eol + cls.baseIndent + cls.closer
		prefixLen = len(eol) + len(cls.bodyIndent)
	case actionBody:
		newText = eol + cls.bodyIndent
		prefixLen = len(eol) + len(cls.bodyIndent)
	case actionSame:
		newText = eol + cls.baseIndent
		prefixLen = len(eol) + len(cls.baseIndent)
	default:
		return Plan{}
	}
	return Plan{
		Apply: true,
		Edits: []Edit{{
			Span:    source.Span{Start: offset, End: ol.ContentEnd},
			NewText: newText,
		}},
		Cursor: offset + prefixLen,
	}
}

// IndentAfterLine returns the indentation for the line after originLine, or
// ok=false when the line is ineligible/non-code and the caller should use its
// editor's normal indentation behavior.
func IndentAfterLine(text []byte, isCart bool, originLine int, opts Options) (string, bool) {
	opts = opts.normalized()
	layout := format.NewLayout(text, isCart)
	if originLine < 0 || originLine >= len(layout.Lines) {
		return "", false
	}
	cls := classifyWithLayout(layout, originLine, opts)
	if !cls.ok {
		return "", false
	}
	switch cls.action {
	case actionBlock, actionBody:
		return cls.bodyIndent, true
	case actionSame:
		return cls.baseIndent, true
	default:
		if cls.baseIndent == "" && len(layout.Lines[originLine].Content(layout.Text)) == 0 {
			return "", true
		}
		return cls.baseIndent, true
	}
}
