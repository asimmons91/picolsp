package parser

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

type gotoLabelSite struct {
	name  string
	order int
	pos   int
	atEnd bool
}

type gotoJumpSite struct {
	name  string
	order int
	pos   int
	span  source.Span
}

type localDeclSite struct {
	name  string
	order int
	pos   int
}

type gotoScope struct {
	parent  *gotoScope
	isChunk bool
	labels  map[string]gotoLabelSite
	gotos   []gotoJumpSite
	locals  []localDeclSite
}

func (p *parser) newGotoScope(parent *gotoScope) *gotoScope {
	scope := &gotoScope{
		parent: parent,
		labels: make(map[string]gotoLabelSite),
	}
	p.gotoScopes = append(p.gotoScopes, scope)
	return scope
}

func (p *parser) validateGotos(root *Node) {
	if root == nil {
		return
	}
	p.gotoScopes = nil
	p.scanGotoBlock(root, nil, true)
	for _, scope := range p.gotoScopes {
		p.finishGotoScope(scope)
	}
}

func (p *parser) firstIdentifierToken(n *Node) (string, bool) {
	if n == nil || n.Kind == NodeError {
		return "", false
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if part.Node.Kind == NodeNameExpr {
				for _, np := range part.Node.Parts {
					if np.Token >= 0 && np.Token < len(p.tokens) && p.tokens[np.Token].Kind == lexer.TokenIdentifier {
						return p.tokens[np.Token].Text, true
					}
				}
			}
			continue
		}
		if part.Token >= 0 && part.Token < len(p.tokens) && p.tokens[part.Token].Kind == lexer.TokenIdentifier {
			return p.tokens[part.Token].Text, true
		}
	}
	return "", false
}

func (p *parser) completeLabelStmt(n *Node) bool {
	if n == nil || n.Kind != NodeLabelStmt {
		return false
	}
	colons, identifiers := 0, 0
	for _, part := range n.Parts {
		if part.Node != nil {
			if part.Node.Kind == NodeError || part.Node.Missing || part.Node.Kind == NodeMissingToken {
				return false
			}
			continue
		}
		if part.Token < 0 || part.Token >= len(p.tokens) {
			continue
		}
		tok := &p.tokens[part.Token]
		if tok.Kind == lexer.TokenOperator && tok.Text == "::" {
			colons++
		}
		if tok.Kind == lexer.TokenIdentifier {
			identifiers++
		}
	}
	return colons >= 2 && identifiers >= 1
}

func (p *parser) scanGotoBlock(n *Node, parent *gotoScope, top bool) {
	if n == nil {
		return
	}
	scope := p.newGotoScope(parent)
	if top && n.Kind == NodeChunk {
		scope.isChunk = true
		// Chunk has a single Block child that shares the root scope.
		for _, part := range n.Parts {
			if part.Node != nil {
				p.scanGotoInBlock(part.Node, scope, true)
			}
		}
		return
	}
	p.scanGotoInBlock(n, scope, true)
}

func (p *parser) scanGotoInBlock(block *Node, scope *gotoScope, allowAtEnd bool) {
	if block == nil || block.Kind != NodeBlock {
		return
	}
	var stmts []*Node
	for _, part := range block.Parts {
		if part.Node != nil {
			stmts = append(stmts, part.Node)
		}
	}
	for i, stmt := range stmts {
		atEnd := allowAtEnd
		if atEnd {
			for _, later := range stmts[i+1:] {
				if later.Kind != NodeEmptyStmt && later.Kind != NodeLabelStmt {
					atEnd = false
					break
				}
			}
		}
		p.scanGotoStmt(stmt, scope, i+1, atEnd)
	}
}

func (p *parser) scanGotoStmt(stmt *Node, scope *gotoScope, order int, atEnd bool) {
	if stmt == nil {
		return
	}
	switch stmt.Kind {
	case NodeLabelStmt:
		if !p.completeLabelStmt(stmt) {
			return
		}
		if name, ok := p.firstIdentifierToken(stmt); ok {
			pos := stmt.Span.Start
			if _, tokPos := p.labelNameSpan(stmt); tokPos >= 0 {
				pos = tokPos
			}
			if _, exists := scope.labels[name]; exists {
				p.addGotoDiagnostic(stmt.Span, fmt.Sprintf("label '%s' already defined", name))
			} else {
				scope.labels[name] = gotoLabelSite{name: name, order: order, pos: pos, atEnd: atEnd}
			}
		}
		return
	case NodeGotoStmt:
		if name, ok := p.firstIdentifierToken(stmt); ok {
			scope.gotos = append(scope.gotos, gotoJumpSite{
				name: name, order: order, pos: stmt.Span.Start, span: stmt.Span,
			})
		}
		return
	case NodeLocalDeclStmt:
		p.recordLocalsInNode(stmt, scope, order)
	case NodeLocalFunctionStmt:
		if name, ok := p.firstIdentifierToken(stmt); ok {
			scope.locals = append(scope.locals, localDeclSite{name: name, order: order, pos: stmt.Span.Start})
		}
		p.scanGotoFunctionBody(stmt)
		return
	case NodeFunctionStmt:
		p.scanGotoFunctionBody(stmt)
		return
	}
	// Scan nested blocks and expressions (including function expressions).
	for _, part := range stmt.Parts {
		child := part.Node
		if child == nil {
			continue
		}
		switch child.Kind {
		case NodeBlock:
			childScope := p.newGotoScope(scope)
			allowAtEnd := stmt.Kind != NodeRepeatStmt
			if allowAtEnd && (stmt.Kind == NodeShorthandIfStmt || stmt.Kind == NodeShorthandWhileStmt) &&
				p.blockFollowedBySameLineUntil(child) {
				allowAtEnd = false
			}
			p.scanGotoInBlock(child, childScope, allowAtEnd)
		case NodeFunctionExpr, NodeFunctionParams:
			if child.Kind == NodeFunctionExpr {
				p.scanGotoFunctionBody(child)
			}
		default:
			p.scanGotoNested(child, scope, order)
		}
	}
}

func (p *parser) scanGotoNested(n *Node, scope *gotoScope, order int) {
	if n == nil {
		return
	}
	for _, part := range n.Parts {
		child := part.Node
		if child == nil {
			continue
		}
		if child.Kind == NodeFunctionExpr {
			p.scanGotoFunctionBody(child)
			continue
		}
		if child.Kind == NodeBlock {
			childScope := p.newGotoScope(scope)
			p.scanGotoInBlock(child, childScope, true)
			continue
		}
		p.scanGotoNested(child, scope, order)
	}
}

func (p *parser) blockFollowedBySameLineUntil(block *Node) bool {
	if block == nil {
		return false
	}
	idx := sort.Search(len(p.tokens), func(i int) bool {
		return p.tokens[i].Span.Start >= block.Span.End
	})
	for idx < len(p.tokens) && p.tokens[idx].Kind.IsTrivia() {
		idx++
	}
	if idx >= len(p.tokens) {
		return false
	}
	tok := p.tokens[idx]
	if tok.Kind != lexer.TokenKeyword || tok.Text != "until" {
		return false
	}
	if block.Span.End <= block.Span.Start {
		return false
	}
	return p.tokenLine(idx) == p.lineAtOffset(block.Span.End-1)
}

func (p *parser) scanGotoFunctionBody(fn *Node) {
	if fn == nil {
		return
	}
	scope := p.newGotoScope(nil)
	for _, part := range fn.Parts {
		child := part.Node
		if child == nil {
			continue
		}
		switch child.Kind {
		case NodeBlock:
			p.scanGotoInBlock(child, scope, true)
		case NodeFunctionParams:
			// Parameter names are locals in the function scope.
		default:
			if child.Kind == NodeFunctionExpr {
				p.scanGotoFunctionBody(child)
			} else {
				p.scanGotoNested(child, scope, 0)
			}
		}
	}
}

func (p *parser) recordLocalsInNode(n *Node, scope *gotoScope, order int) {
	if n == nil {
		return
	}
	for _, part := range n.Parts {
		if part.Node == nil && part.Token >= 0 && part.Token < len(p.tokens) {
			if p.tokens[part.Token].Kind == lexer.TokenOperator && p.tokens[part.Token].Text == "=" {
				return
			}
			continue
		}
		if part.Node != nil && part.Node.Kind == NodeNameExpr {
			if name, ok := p.firstIdentifierToken(part.Node); ok {
				scope.locals = append(scope.locals, localDeclSite{name: name, order: order, pos: part.Node.Span.Start})
			}
		}
	}
}

func (p *parser) labelNameSpan(n *Node) (string, int) {
	if n == nil {
		return "", -1
	}
	for _, part := range n.Parts {
		if part.Token >= 0 && part.Token < len(p.tokens) && p.tokens[part.Token].Kind == lexer.TokenIdentifier {
			return p.tokens[part.Token].Text, p.tokens[part.Token].Span.Start
		}
	}
	return "", -1
}

func (p *parser) finishGotoScope(scope *gotoScope) {
	if scope == nil {
		return
	}
	for _, g := range scope.gotos {
		labelScope, label, ok := findVisibleLabel(scope, g.name)
		if !ok {
			p.addGotoDiagnostic(g.span, fmt.Sprintf("no visible label '%s' for <goto>", g.name))
			continue
		}
		if !labelScope.isChunk && label.atEnd {
			continue
		}
		for _, loc := range labelScope.locals {
			if loc.pos > g.pos && loc.pos < label.pos {
				p.addGotoDiagnostic(g.span, fmt.Sprintf("<goto %s> jumps into the scope of local '%s'", g.name, loc.name))
				break
			}
		}
	}
}

func findVisibleLabel(scope *gotoScope, name string) (*gotoScope, gotoLabelSite, bool) {
	for s := scope; s != nil; s = s.parent {
		if label, ok := s.labels[name]; ok {
			return s, label, true
		}
	}
	return nil, gotoLabelSite{}, false
}

func (p *parser) addGotoDiagnostic(span source.Span, msg string) {
	// Avoid duplicating an identical diagnostic at the same span.
	for _, d := range p.diagnostics {
		if d.Span == span && d.Message == msg {
			return
		}
	}
	p.diagnostics = append(p.diagnostics, source.Diagnostic{
		Code:     "syntax-error",
		Severity: source.SeverityError,
		Message:  strings.ToValidUTF8(msg, "\uFFFD"),
		Span:     span,
	})
}
