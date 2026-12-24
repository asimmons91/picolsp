package format

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
)

func canonicalStringToken(raw string) string {
	if len(raw) < 2 {
		return raw
	}
	q := raw[0]
	if (q != '"' && q != '\'') || raw[len(raw)-1] != q {
		return raw
	}
	inner := raw[1 : len(raw)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c == '\\' && i+1 < len(inner) {
			n := inner[i+1]
			if n == '"' || n == '\'' {
				b.WriteByte(n)
				i++
				continue
			}
			b.WriteByte('\\')
			b.WriteByte(n)
			i++
			continue
		}
		b.WriteByte(c)
	}
	return "str:" + b.String()
}

func canonicalTokenText(tokens []lexer.Token, idx int) string {
	if idx < 0 || idx >= len(tokens) {
		return ""
	}
	tok := tokens[idx]
	if tok.Kind == lexer.TokenString {
		return canonicalStringToken(tok.Text)
	}
	return fmt.Sprintf("%d:%s", tok.Kind, tok.Text)
}

func canonicalNodeSig(n *parser.Node, tokens []lexer.Token) string {
	if n == nil {
		return "<nil>"
	}
	if n.Kind == parser.NodeParenExpr {
		children := n.Children()
		if len(children) == 1 && children[0].Kind == parser.NodeParenExpr {
			return canonicalNodeSig(children[0], tokens)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d(", n.Kind)
	if n.Kind == parser.NodeBlock {
		for _, part := range n.Parts {
			if part.Node != nil {
				if part.Node.Kind == parser.NodeEmptyStmt {
					continue
				}
				b.WriteString(canonicalNodeSig(part.Node, tokens))
				b.WriteByte(',')
			}
		}
		b.WriteByte(')')
		return b.String()
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			b.WriteString(canonicalNodeSig(part.Node, tokens))
			b.WriteByte(',')
			continue
		}
		if part.Token < 0 || part.Token >= len(tokens) {
			continue
		}
		tok := tokens[part.Token]
		switch n.Kind {
		case parser.NodeCallExpr, parser.NodeMethodCallExpr:
			if tok.Text == "(" || tok.Text == ")" {
				continue
			}
		case parser.NodeTableExpr:
			if tok.Text == "," || tok.Text == ";" {
				continue
			}
		}
		if tok.Text == ";" && tok.Kind == lexer.TokenOperator {
			continue
		}
		b.WriteString(canonicalTokenText(tokens, part.Token))
		b.WriteByte(',')
	}
	b.WriteByte(')')
	return b.String()
}

func canonicalTreeSig(tree *parser.Tree) string {
	if tree == nil || tree.Root == nil {
		return ""
	}
	return canonicalNodeSig(tree.Root, tree.Tokens)
}

func tokenTextsByKind(tokens []lexer.Token, kind lexer.TokenKind) []string {
	var out []string
	for _, tok := range tokens {
		if tok.Kind == kind {
			out = append(out, tok.Text)
		}
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func diagnosticKeys(tree *parser.Tree) []string {
	var out []string
	for _, d := range tree.Diagnostics {
		out = append(out, fmt.Sprintf("%s|%s|%s", d.Code, d.Severity, d.Message))
	}
	sort.Strings(out)
	return out
}

func directiveSiteCounts(data []byte) map[string]int {
	norm, _ := assembly.NormalizeRootCode(data)
	out := map[string]int{}
	for _, site := range assembly.NestedDirectiveSites(norm) {
		out[site.Filename]++
	}
	return out
}

func verifyNoNewStructure(original, formatted []byte) error {
	origDirs := directiveSiteCounts(original)
	newDirs := directiveSiteCounts(formatted)
	for name, count := range newDirs {
		if count > origDirs[name] {
			return &FormatError{Message: "formatting verification failed: output created a #include directive"}
		}
	}
	inspect := func(data []byte) (map[string]int, int) {
		counts := map[string]int{}
		markers := 0
		parts := splitLineParts(data)
		for _, line := range parts.lines {
			content := strings.TrimSuffix(line, "\r")
			if strings.HasPrefix(content, string(utf8BOM)) {
				content = strings.TrimPrefix(content, string(utf8BOM))
			}
			if cart.IsSectionDelimiter([]byte(content)) {
				counts[content]++
			}
			if content == "-->8" {
				markers++
			}
		}
		return counts, markers
	}
	origDelims, origMarkers := inspect(original)
	newDelims, newMarkers := inspect(formatted)
	for line, count := range newDelims {
		if count > origDelims[line] {
			return &FormatError{Message: "formatting verification failed: output created a cart section delimiter"}
		}
	}
	if newMarkers > origMarkers {
		return &FormatError{Message: "formatting verification failed: output created a -->8 marker"}
	}
	return nil
}

func verifyFormattedOutput(original, formatted []byte, opts Options) error {
	origTree := parser.Parse(original)
	newTree := parser.Parse(formatted)
	if len(origTree.Diagnostics) == 0 {
		if len(newTree.Diagnostics) > 0 {
			return &FormatError{Message: fmt.Sprintf("formatting verification failed: output has syntax errors: %s", newTree.Diagnostics[0].Message)}
		}
	} else if !equalStrings(diagnosticKeys(origTree), diagnosticKeys(newTree)) {
		return &FormatError{Message: "formatting verification failed: syntax errors changed"}
	}

	// Long string and numeric literal spelling is byte-exact.
	if !equalStrings(tokenTextsByKind(origTree.Tokens, lexer.TokenNumber), tokenTextsByKind(newTree.Tokens, lexer.TokenNumber)) {
		return &FormatError{Message: "formatting verification failed: numeric literal text changed"}
	}
	if !equalStrings(tokenTextsByKind(origTree.Tokens, lexer.TokenLongString), tokenTextsByKind(newTree.Tokens, lexer.TokenLongString)) {
		return &FormatError{Message: "formatting verification failed: long string text changed"}
	}
	if len(newTree.Diagnostics) == 0 && len(origTree.Diagnostics) == 0 {
		if canonicalTreeSig(origTree) != canonicalTreeSig(newTree) {
			return &FormatError{Message: "formatting verification failed: canonical AST changed"}
		}
	}

	// Comment text preservation (including long comments).
	origComments := commentTexts(origTree.Tokens)
	newComments := commentTexts(newTree.Tokens)
	if len(origComments) != len(newComments) {
		return &FormatError{Message: "formatting verification failed: comment count changed"}
	}
	for i := range origComments {
		if origComments[i] != newComments[i] {
			return &FormatError{Message: "formatting verification failed: comment text changed"}
		}
	}

	origParts := splitLineParts(original)
	newParts := splitLineParts(formatted)
	if origParts.finalNL != newParts.finalNL {
		return &FormatError{Message: "formatting verification failed: final newline changed"}
	}
	if err := verifyNoNewStructure(original, formatted); err != nil {
		return err
	}

	// Idempotence.
	rendered2, err := formatCodeRawNoVerify(formatted, opts)
	if err != nil {
		return err
	}
	if string(rendered2) != string(formatted) {
		return &FormatError{Message: "formatting verification failed: output is not idempotent"}
	}
	return nil
}
