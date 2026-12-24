package format

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

type requireChunk struct {
	start int
	end   int
	name  string
	src   []byte
}

func requireNameFromNode(n *parser.Node, tokens []lexer.Token) (string, bool) {
	if n == nil || n.Kind != parser.NodeLocalDeclStmt || len(n.Parts) != 4 {
		return "", false
	}
	if n.Parts[0].Token < 0 || n.Parts[0].Token >= len(tokens) || tokens[n.Parts[0].Token].Text != "local" {
		return "", false
	}
	if n.Parts[1].Node == nil || n.Parts[1].Node.Kind != parser.NodeNameExpr {
		return "", false
	}
	nameToks := n.Parts[1].Node.Tokens()
	if len(nameToks) != 1 || nameToks[0] < 0 || nameToks[0] >= len(tokens) || tokens[nameToks[0]].Kind != lexer.TokenIdentifier {
		return "", false
	}
	if n.Parts[2].Token < 0 || n.Parts[2].Token >= len(tokens) || tokens[n.Parts[2].Token].Text != "=" {
		return "", false
	}
	call := n.Parts[3].Node
	if call == nil || call.Kind != parser.NodeCallExpr || len(call.Parts) == 0 || call.Parts[0].Node == nil {
		return "", false
	}
	base := call.Parts[0].Node
	if base.Kind != parser.NodeNameExpr {
		return "", false
	}
	baseToks := base.Tokens()
	if len(baseToks) != 1 || baseToks[0] < 0 || baseToks[0] >= len(tokens) || tokens[baseToks[0]].Text != "require" {
		return "", false
	}
	hasParens := false
	args := 0
	sugar := 0
	seenOpen := false
	for _, part := range call.Parts[1:] {
		if part.Node != nil {
			if seenOpen {
				args++
			} else {
				sugar++
			}
			continue
		}
		if part.Token >= 0 && part.Token < len(tokens) {
			switch tokens[part.Token].Text {
			case "(":
				hasParens = true
				seenOpen = true
			case ")":
				seenOpen = false
			case ":":
				return "", false
			}
		}
	}
	if hasParens {
		if args != 1 {
			return "", false
		}
	} else if sugar != 1 {
		return "", false
	}
	name := tokens[nameToks[0]].Text
	if name == "require" {
		return "", false
	}
	return name, true
}

func nodeDeclaresRequire(n *parser.Node, tokens []lexer.Token) bool {
	if n == nil {
		return false
	}
	nameIsRequire := func(node *parser.Node) bool {
		if node == nil || node.Kind != parser.NodeNameExpr {
			return false
		}
		toks := node.Tokens()
		return len(toks) == 1 && toks[0] >= 0 && toks[0] < len(tokens) && tokens[toks[0]].Text == "require"
	}
	switch n.Kind {
	case parser.NodeLocalDeclStmt:
		for _, part := range n.Parts {
			if part.Token >= 0 && part.Token < len(tokens) && tokens[part.Token].Text == "=" {
				break
			}
			if part.Node != nil && nameIsRequire(part.Node) {
				return true
			}
		}
	case parser.NodeLocalFunctionStmt:
		for _, part := range n.Parts {
			if part.Node != nil && part.Node.Kind == parser.NodeFunctionParams {
				break
			}
			if part.Node != nil && nameIsRequire(part.Node) {
				return true
			}
		}
	case parser.NodeFunctionStmt:
		var names []string
		seenDotOrColon := false
		for _, part := range n.Parts {
			if part.Node != nil && part.Node.Kind == parser.NodeFunctionParams {
				break
			}
			if part.Token >= 0 && part.Token < len(tokens) {
				txt := tokens[part.Token].Text
				if txt == "." || txt == ":" {
					seenDotOrColon = true
				}
				continue
			}
			if part.Node != nil && part.Node.Kind == parser.NodeNameExpr {
				toks := part.Node.Tokens()
				if len(toks) == 1 && toks[0] >= 0 && toks[0] < len(tokens) {
					names = append(names, tokens[toks[0]].Text)
				}
			}
		}
		return !seenDotOrColon && len(names) == 1 && names[0] == "require"
	case parser.NodeAssignStmt, parser.NodeCompoundAssignStmt:
		for _, part := range n.Parts {
			if part.Token >= 0 && part.Token < len(tokens) && tokens[part.Token].Text == "=" {
				break
			}
			if part.Node != nil && nameIsRequire(part.Node) {
				return true
			}
		}
	}
	return false
}

func topLevelRequireChunks(src []byte, tree *parser.Tree) []requireChunk {
	if tree == nil || tree.Root == nil {
		return nil
	}
	rootChildren := tree.Root.Children()
	if len(rootChildren) == 0 {
		return nil
	}
	block := rootChildren[0]
	children := block.Children()
	if len(children) == 0 {
		return nil
	}
	tokens := tree.Tokens
	lines := SplitLines(src)
	lineIdx := source.NewLineIndex(src)
	lineOwners := make(map[int]int)
	childLines := make([][2]int, len(children))
	for i, ch := range children {
		if ch == nil || ch.Span.End <= ch.Span.Start {
			childLines[i] = [2]int{-1, -1}
			continue
		}
		sl := lineIdx.Line(ch.Span.Start)
		el := lineIdx.Line(ch.Span.End - 1)
		childLines[i] = [2]int{sl, el}
		for ln := sl; ln <= el; ln++ {
			lineOwners[ln]++
		}
	}
	// Collect top-level ignore directives and ignore-start/end ranges so the
	// source sorting pre-pass never moves or reformats protected statements.
	var topComments []lexer.Token
	for _, tok := range tokens {
		if tok.Kind != lexer.TokenLineComment && tok.Kind != lexer.TokenLongComment {
			continue
		}
		insideChild := false
		for _, ch := range children {
			if ch != nil && tok.Span.Start >= ch.Span.Start && tok.Span.Start < ch.Span.End {
				insideChild = true
				break
			}
		}
		if !insideChild {
			topComments = append(topComments, tok)
		}
	}
	var ignoreRanges []source.Span
	activeIgnoreStart := -1
	for _, tok := range topComments {
		switch directiveKind(tok.Text) {
		case "start":
			if activeIgnoreStart < 0 {
				activeIgnoreStart = tok.Span.Start
			}
		case "end":
			if activeIgnoreStart >= 0 {
				ignoreRanges = append(ignoreRanges, source.Span{Start: activeIgnoreStart, End: tok.Span.End})
				activeIgnoreStart = -1
			}
		}
	}
	if activeIgnoreStart >= 0 {
		ignoreRanges = append(ignoreRanges, source.Span{Start: activeIgnoreStart, End: len(src)})
	}
	prevChildEnd := 0
	var chunks []requireChunk
	shadowed := false
	for i, ch := range children {
		if ch == nil {
			continue
		}
		leadingIgnore := false
		for _, tok := range topComments {
			if directiveKind(tok.Text) != "ignore" {
				continue
			}
			if tok.Span.Start < prevChildEnd || tok.Span.Start >= ch.Span.Start {
				continue
			}
			lineStart := lines[lineIdx.Line(tok.Span.Start)].Start
			standalone := true
			for _, b := range src[lineStart:tok.Span.Start] {
				if b != ' ' && b != '\t' {
					standalone = false
					break
				}
			}
			if standalone {
				leadingIgnore = true
				break
			}
		}
		prevChildEnd = ch.Span.End
		protected := leadingIgnore
		if !protected {
			for _, r := range ignoreRanges {
				if spansOverlap(ch.Span, r) {
					protected = true
					break
				}
			}
		}
		if nodeDeclaresRequire(ch, tokens) {
			shadowed = true
		}
		if shadowed || protected {
			continue
		}
		name, ok := requireNameFromNode(ch, tokens)
		if !ok || nodeHasError(tree, ch) {
			continue
		}
		sl, el := childLines[i][0], childLines[i][1]
		if sl < 0 || el < sl || sl >= len(lines) || el >= len(lines) {
			continue
		}
		unique := true
		for ln := sl; ln <= el; ln++ {
			if lineOwners[ln] != 1 {
				unique = false
				break
			}
		}
		if !unique {
			continue
		}
		chunkStart, chunkEnd := lines[sl].Start, lines[el].End
		if chunkEnd <= chunkStart || chunkEnd > len(src) {
			continue
		}
		// A require chunk may carry trailing same-line comments, but comments
		// inside the statement body split/block sorting.
		valid := true
		lastLineEnd := lines[el].ContentEnd
		for _, tok := range tokens {
			if tok.Kind != lexer.TokenLineComment && tok.Kind != lexer.TokenLongComment {
				continue
			}
			if tok.Span.Start < chunkStart || tok.Span.Start >= chunkEnd {
				continue
			}
			if tok.Span.Start < ch.Span.End {
				valid = false
				break
			}
			if tok.Span.End > lastLineEnd {
				valid = false
				break
			}
			between := src[ch.Span.End:tok.Span.Start]
			for _, b := range between {
				if b != ' ' && b != '\t' && b != ';' {
					valid = false
					break
				}
			}
			if !valid {
				break
			}
			after := src[tok.Span.End:lastLineEnd]
			for _, b := range after {
				if b != ' ' && b != '\t' && b != ';' {
					valid = false
					break
				}
			}
			if !valid {
				break
			}
		}
		if !valid {
			continue
		}
		chunks = append(chunks, requireChunk{
			start: chunkStart, end: chunkEnd, name: name,
			src: append([]byte(nil), src[chunkStart:chunkEnd]...),
		})
	}
	sort.SliceStable(chunks, func(i, j int) bool { return chunks[i].start < chunks[j].start })
	return chunks
}

func sortRequiresSource(src []byte) []byte {
	tree := parser.Parse(src)
	chunks := topLevelRequireChunks(src, tree)
	if len(chunks) < 2 {
		return src
	}
	var out []byte
	pos := 0
	for i := 0; i < len(chunks); {
		j := i + 1
		for j < len(chunks) && chunks[j-1].end == chunks[j].start {
			j++
		}
		group := append([]requireChunk(nil), chunks[i:j]...)
		sort.SliceStable(group, func(a, b int) bool { return group[a].name < group[b].name })
		changed := false
		for k := range group {
			if group[k].start != chunks[i+k].start {
				changed = true
				break
			}
		}
		if !changed {
			i = j
			continue
		}
		out = append(out, src[pos:chunks[i].start]...)
		for _, c := range group {
			out = append(out, c.src...)
		}
		pos = chunks[j-1].end
		i = j
	}
	if len(out) == 0 {
		return src
	}
	out = append(out, src[pos:]...)
	return out
}

func verifyRequireSort(original, sorted []byte) error {
	origTree := parser.Parse(original)
	sortedTree := parser.Parse(sorted)
	if len(origTree.Diagnostics) != len(sortedTree.Diagnostics) {
		return &FormatError{Message: "formatting verification failed: require sorting changed syntax diagnostics"}
	}
	countTokens := func(tree *parser.Tree) map[string]int {
		counts := make(map[string]int)
		for _, tok := range tree.Tokens {
			if tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline || tok.Kind == lexer.TokenEOF {
				continue
			}
			key := fmt.Sprintf("%d:%s", tok.Kind, tok.Text)
			counts[key]++
		}
		return counts
	}
	a := countTokens(origTree)
	b := countTokens(sortedTree)
	if len(a) != len(b) {
		return &FormatError{Message: "formatting verification failed: require sorting changed tokens"}
	}
	for k, v := range a {
		if b[k] != v {
			return &FormatError{Message: "formatting verification failed: require sorting changed tokens"}
		}
	}
	if !bytes.Equal(original, sorted) {
		origLines := splitLineParts(original)
		sortedLines := splitLineParts(sorted)
		if len(origLines.lines) != len(sortedLines.lines) || origLines.finalNL != sortedLines.finalNL {
			return &FormatError{Message: "formatting verification failed: require sorting changed line structure"}
		}
	}
	return nil
}
