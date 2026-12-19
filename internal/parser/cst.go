// Package parser implements a lossless, error-tolerant CST parser for the
// PICO-8 0.2.7 Lua dialect. It consumes a flat source buffer and has no
// filesystem, cart, or LSP dependencies.
package parser

import (
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

// NodeKind identifies the syntactic role of a CST node.
type NodeKind int

const (
	NodeChunk NodeKind = iota
	NodeBlock
	NodeError
	NodeMissingToken

	// Statements.
	NodeEmptyStmt
	NodeLocalDeclStmt
	NodeLocalFunctionStmt
	NodeAssignStmt
	NodeCompoundAssignStmt
	NodeCallStmt
	NodeIfStmt
	NodeShorthandIfStmt
	NodeWhileStmt
	NodeShorthandWhileStmt
	NodeNumericForStmt
	NodeGenericForStmt
	NodeRepeatStmt
	NodeDoStmt
	NodeReturnStmt
	NodeBreakStmt
	NodeGotoStmt
	NodeLabelStmt
	NodeFunctionStmt
	NodePrintShorthandStmt

	// Expressions.
	NodeNilExpr
	NodeTrueExpr
	NodeFalseExpr
	NodeNumberExpr
	NodeStringExpr
	NodeLongStringExpr
	NodeVarargExpr
	NodeNameExpr
	NodeParenExpr
	NodeUnaryExpr
	NodeBinaryExpr
	NodeTableExpr
	NodeTableField
	NodeFunctionExpr
	NodeFunctionParams
	NodeParam
	NodeIndexExpr
	NodeFieldExpr
	NodeCallExpr
	NodeMethodCallExpr
	NodePrintShorthandExpr
)

var nodeKindNames = [...]string{
	NodeChunk:              "Chunk",
	NodeBlock:              "Block",
	NodeError:              "Error",
	NodeMissingToken:       "MissingToken",
	NodeEmptyStmt:          "EmptyStmt",
	NodeLocalDeclStmt:      "LocalDeclStmt",
	NodeLocalFunctionStmt:  "LocalFunctionStmt",
	NodeAssignStmt:         "AssignStmt",
	NodeCompoundAssignStmt: "CompoundAssignStmt",
	NodeCallStmt:           "CallStmt",
	NodeIfStmt:             "IfStmt",
	NodeShorthandIfStmt:    "ShorthandIfStmt",
	NodeWhileStmt:          "WhileStmt",
	NodeShorthandWhileStmt: "ShorthandWhileStmt",
	NodeNumericForStmt:     "NumericForStmt",
	NodeGenericForStmt:     "GenericForStmt",
	NodeRepeatStmt:         "RepeatStmt",
	NodeDoStmt:             "DoStmt",
	NodeReturnStmt:         "ReturnStmt",
	NodeBreakStmt:          "BreakStmt",
	NodeGotoStmt:           "GotoStmt",
	NodeLabelStmt:          "LabelStmt",
	NodeFunctionStmt:       "FunctionStmt",
	NodePrintShorthandStmt: "PrintShorthandStmt",
	NodeNilExpr:            "NilExpr",
	NodeTrueExpr:           "TrueExpr",
	NodeFalseExpr:          "FalseExpr",
	NodeNumberExpr:         "NumberExpr",
	NodeStringExpr:         "StringExpr",
	NodeLongStringExpr:     "LongStringExpr",
	NodeVarargExpr:         "VarargExpr",
	NodeNameExpr:           "NameExpr",
	NodeParenExpr:          "ParenExpr",
	NodeUnaryExpr:          "UnaryExpr",
	NodeBinaryExpr:         "BinaryExpr",
	NodeTableExpr:          "TableExpr",
	NodeTableField:         "TableField",
	NodeFunctionExpr:       "FunctionExpr",
	NodeFunctionParams:     "FunctionParams",
	NodeParam:              "Param",
	NodeIndexExpr:          "IndexExpr",
	NodeFieldExpr:          "FieldExpr",
	NodeCallExpr:           "CallExpr",
	NodeMethodCallExpr:     "MethodCallExpr",
	NodePrintShorthandExpr: "PrintShorthandExpr",
}

func (k NodeKind) String() string {
	if int(k) >= 0 && int(k) < len(nodeKindNames) && nodeKindNames[k] != "" {
		return nodeKindNames[k]
	}
	return "Node"
}

// Part is one ordered element of a node: either a token index (Token >= 0) or
// a child node (Node != nil).
type Part struct {
	Token int
	Node  *Node
}

// Node is a concrete syntax tree node with ordered token/child parts.
type Node struct {
	Kind    NodeKind
	Span    source.Span
	Parts   []Part
	Missing bool
}

// Children returns child nodes in source order.
func (n *Node) Children() []*Node {
	if n == nil {
		return nil
	}
	out := make([]*Node, 0, len(n.Parts))
	for _, part := range n.Parts {
		if part.Node != nil {
			out = append(out, part.Node)
		}
	}
	return out
}

// Tokens returns direct token indices in source order.
func (n *Node) Tokens() []int {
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

// Tree is the result of parsing a flat source buffer.
type Tree struct {
	Source      []byte
	Tokens      []lexer.Token
	Root        *Node
	Diagnostics []source.Diagnostic
	Lines       source.LineIndex
}

// Parse lexes and parses src, returning a complete Tree even for malformed or
// incomplete input. It never panics.
func Parse(src []byte) *Tree {
	lexed := lexer.Lex(src)
	p := newParser(src, lexed.Tokens, lexed.Diagnostics)
	root := p.parseChunk()
	return &Tree{
		Source:      src,
		Tokens:      lexed.Tokens,
		Root:        root,
		Diagnostics: p.diagnostics,
		Lines:       p.lines,
	}
}

// Token returns token i, or a zero token if out of range.
func (t *Tree) Token(i int) lexer.Token {
	if t == nil || i < 0 || i >= len(t.Tokens) {
		return lexer.Token{}
	}
	return t.Tokens[i]
}

// NodeText returns the exact source bytes covered by n.
func (t *Tree) NodeText(n *Node) string {
	if t == nil || n == nil {
		return ""
	}
	return string(n.Span.Slice(t.Source))
}

// Walk visits root and descendants in source order until fn returns false.
func (t *Tree) Walk(fn func(*Node) bool) {
	if t == nil || t.Root == nil || fn == nil {
		return
	}
	var walk func(*Node) bool
	walk = func(n *Node) bool {
		if n == nil || !fn(n) {
			return false
		}
		for _, part := range n.Parts {
			if part.Node != nil && !walk(part.Node) {
				return false
			}
		}
		return true
	}
	walk(t.Root)
}

// NarrowestNodeAt returns the deepest CST node covering offset. Ties prefer
// the later/deeper child visited at that offset.
func (t *Tree) NarrowestNodeAt(offset int) *Node {
	if t == nil || t.Root == nil {
		return nil
	}
	var best *Node
	var visit func(*Node)
	visit = func(n *Node) {
		if n == nil {
			return
		}
		contains := n.Span.Contains(offset) ||
			(n.Span.Start == n.Span.End && n.Span.Start == offset)
		if contains {
			best = n
		}
		for _, part := range n.Parts {
			if part.Node != nil {
				visit(part.Node)
			}
		}
	}
	visit(t.Root)
	return best
}

// InErrorRegion reports whether offset lies inside an error node or at a
// zero-width missing-token marker.
func (t *Tree) InErrorRegion(offset int) bool {
	if t == nil || t.Root == nil {
		return false
	}
	for _, tok := range t.Tokens {
		if tok.Invalid && tok.Span.Contains(offset) {
			return true
		}
	}
	found := false
	var visit func(*Node)
	visit = func(n *Node) {
		if n == nil || found {
			return
		}
		switch n.Kind {
		case NodeError, NodeMissingToken:
			if n.Span.Contains(offset) ||
				(n.Span.Start == n.Span.End && n.Span.Start == offset) {
				found = true
				return
			}
		}
		for _, part := range n.Parts {
			if part.Node != nil {
				visit(part.Node)
			}
		}
	}
	visit(t.Root)
	return found
}
