// Package luacats implements the shared LuaCATS annotation and type-expression
// subset used by the Phase 3 API catalog and doc-comment scanner. Phase 4
// expands this into the full annotation/type system; the parser here is
// deliberately self-contained and has no LSP dependencies.
package luacats

import (
	"errors"
	"fmt"
	"strings"
)

// TypeKind identifies a parsed type expression.
type TypeKind int

const (
	TypeInvalid TypeKind = iota
	TypeNamed
	TypeLiteral
	TypeUnion
	TypeOptional
	TypeArray
	TypeTable
	TypeFunction
)

// String returns a stable lowercase kind name.
func (k TypeKind) String() string {
	switch k {
	case TypeNamed:
		return "named"
	case TypeLiteral:
		return "literal"
	case TypeUnion:
		return "union"
	case TypeOptional:
		return "optional"
	case TypeArray:
		return "array"
	case TypeTable:
		return "table"
	case TypeFunction:
		return "function"
	default:
		return "invalid"
	}
}

// TypeExpr is a parsed LuaCATS type expression.
type TypeExpr struct {
	Kind        TypeKind
	Name        string // TypeNamed name (can include dots, e.g. pico8.color)
	Literal     string // TypeLiteral raw spelling (number/string/boolean)
	Elem        *TypeExpr
	Members     []*TypeExpr // TypeUnion
	GenericArgs []*TypeExpr // TypeNamed generic arguments
	Fields      []TypeField // TypeTable
	Params      []TypeParam // TypeFunction
	Returns     []*TypeExpr // TypeFunction
	Raw         string
	Start       int
	End         int
	NameStart   int // TypeNamed identifier span (excluding generic arguments)
	NameEnd     int
}

// TypeField is one field/indexer in a table/record type.
type TypeField struct {
	Name     string
	Optional bool
	Indexer  bool
	Key      *TypeExpr
	Value    *TypeExpr
}

// TypeParam is one parameter in a function type.
type TypeParam struct {
	Name     string
	Type     *TypeExpr
	Optional bool
	Vararg   bool
}

// ParseType parses a complete LuaCATS type expression.
func ParseType(src string) (*TypeExpr, error) {
	p, err := newTypeParser(src)
	if err != nil {
		return nil, err
	}
	expr, err := p.parseUnion()
	if err != nil {
		return nil, err
	}
	if p.cur().kind != tokEOF {
		return nil, fmt.Errorf("unexpected token %q in type %q", p.cur().text, src)
	}
	return expr, nil
}

// ParseTypePrefix parses the leading type expression in src and returns the
// unconsumed remainder (typically a description). Type expressions may contain
// spaces inside table shapes or function types.
func ParseTypePrefix(src string) (*TypeExpr, string, error) {
	p, err := newTypeParser(src)
	if err != nil {
		return nil, "", err
	}
	if p.cur().kind == tokEOF {
		return nil, src, errors.New("empty type expression")
	}
	expr, err := p.parseUnion()
	if err != nil {
		return nil, "", err
	}
	end := expr.End
	if end > len(src) {
		end = len(src)
	}
	return expr, strings.TrimSpace(src[end:]), nil
}

// IsPrimitiveType reports whether name is one of the PICO-8 primitive type
// names from the pinned LuaCATS subset.
func IsPrimitiveType(name string) bool {
	switch name {
	case "nil", "boolean", "number", "string", "table", "function", "thread", "any", "unknown":
		return true
	default:
		return false
	}
}

// NamedTypes returns all TypeNamed names referenced by expr in source order.
func (e *TypeExpr) NamedTypes() []string {
	var out []string
	var walk func(*TypeExpr)
	walk = func(t *TypeExpr) {
		if t == nil {
			return
		}
		switch t.Kind {
		case TypeNamed:
			out = append(out, t.Name)
			for _, a := range t.GenericArgs {
				walk(a)
			}
		case TypeUnion:
			for _, m := range t.Members {
				walk(m)
			}
		case TypeOptional, TypeArray:
			walk(t.Elem)
		case TypeTable:
			for _, f := range t.Fields {
				walk(f.Key)
				walk(f.Value)
			}
		case TypeFunction:
			for _, p := range t.Params {
				walk(p.Type)
			}
			for _, r := range t.Returns {
				walk(r)
			}
		}
	}
	walk(e)
	return out
}

// --- tokenizer / parser ---

type typeTokKind int

const (
	tokEOF typeTokKind = iota
	tokIdent
	tokNumber
	tokString
	tokPunct
	tokEllipsis
)

type typeTok struct {
	kind       typeTokKind
	text       string
	start, end int
}

type typeParser struct {
	src   string
	toks  []typeTok
	pos   int
	depth int
}

const maxTypeNesting = 256

func newTypeParser(src string) (*typeParser, error) {
	toks, err := lexType(src)
	if err != nil {
		return nil, err
	}
	return &typeParser{src: src, toks: toks}, nil
}

func (p *typeParser) cur() typeTok {
	if p.pos < 0 || p.pos >= len(p.toks) {
		return typeTok{kind: tokEOF, start: len(p.src), end: len(p.src)}
	}
	return p.toks[p.pos]
}

func (p *typeParser) next() typeTok {
	t := p.cur()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *typeParser) prevEnd() int {
	if p.pos == 0 {
		return 0
	}
	i := p.pos - 1
	if i >= len(p.toks) {
		i = len(p.toks) - 1
	}
	if i < 0 {
		return 0
	}
	return p.toks[i].end
}

func (p *typeParser) expectPunct(text string) error {
	t := p.cur()
	if t.kind != tokPunct || t.text != text {
		return fmt.Errorf("expected %q in type %q near %q", text, p.src, t.text)
	}
	p.pos++
	return nil
}

func lexType(src string) ([]typeTok, error) {
	var toks []typeTok
	for i := 0; i < len(src); {
		c := src[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		start := i
		if c == '.' && i+2 < len(src) && src[i:i+3] == "..." {
			toks = append(toks, typeTok{kind: tokEllipsis, text: "...", start: start, end: start + 3})
			i += 3
			continue
		}
		if c == '"' || c == '\'' {
			quote := c
			i++
			closed := false
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				toks = append(toks, typeTok{kind: tokEOF, text: src[start:], start: start, end: len(src)})
				i = len(src)
				continue
			}
			toks = append(toks, typeTok{kind: tokString, text: src[start:i], start: start, end: i})
			continue
		}
		if c == '[' {
			// Long-bracket string literal: [[...]], [=[...]=], etc.
			j := i + 1
			for j < len(src) && src[j] == '=' {
				j++
			}
			if j < len(src) && src[j] == '[' {
				close := "]" + strings.Repeat("=", j-(i+1)) + "]"
				contentStart := j + 1
				if rel := strings.Index(src[contentStart:], close); rel >= 0 {
					end := contentStart + rel + len(close)
					toks = append(toks, typeTok{kind: tokString, text: src[start:end], start: start, end: end})
					i = end
					continue
				}
			}
		}
		if c == '-' && i+1 < len(src) &&
			(isTypeDigit(src[i+1]) || (src[i+1] == '.' && i+2 < len(src) && isTypeDigit(src[i+2]))) {
			i++
			for i < len(src) && (isTypeAlnum(src[i]) || src[i] == '.') {
				i++
			}
			toks = append(toks, typeTok{kind: tokNumber, text: src[start:i], start: start, end: i})
			continue
		}
		if isTypeDigit(c) || (c == '.' && i+1 < len(src) && isTypeDigit(src[i+1])) {
			i++
			for i < len(src) && (isTypeAlnum(src[i]) || src[i] == '.') {
				i++
			}
			toks = append(toks, typeTok{kind: tokNumber, text: src[start:i], start: start, end: i})
			continue
		}
		if isTypeIdentStart(c) {
			i++
			for i < len(src) {
				if isTypeIdentContinue(src[i]) {
					i++
					continue
				}
				// Allow dotted names (pico8.stat) but not trailing dots.
				if src[i] == '.' && i+1 < len(src) && isTypeIdentStart(src[i+1]) {
					i++
					continue
				}
				break
			}
			toks = append(toks, typeTok{kind: tokIdent, text: src[start:i], start: start, end: i})
			continue
		}
		switch c {
		case '?', '|', ',', ':', ';', '(', ')', '{', '}', '[', ']', '<', '>':
			toks = append(toks, typeTok{kind: tokPunct, text: string(c), start: start, end: start + 1})
			i++
		default:
			// Leave stray characters as a single invalid token so type-prefix
			// parsing can stop at free-form descriptions (which may contain
			// punctuation such as "/", "'", or "(").
			toks = append(toks, typeTok{kind: tokPunct, text: string(c), start: start, end: start + 1})
			i++
		}
	}
	toks = append(toks, typeTok{kind: tokEOF, start: len(src), end: len(src)})
	return toks, nil
}

func isTypeDigit(c byte) bool { return c >= '0' && c <= '9' }
func isTypeAlnum(c byte) bool {
	return isTypeDigit(c) ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}
func isTypeIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c >= 0x80
}
func isTypeIdentContinue(c byte) bool { return isTypeAlnum(c) || c >= 0x80 }

func (p *typeParser) makeExpr(kind TypeKind, start int, child *TypeExpr, extra ...func(*TypeExpr)) *TypeExpr {
	e := &TypeExpr{Kind: kind, Start: start, End: p.prevEnd()}
	if e.End < e.Start {
		e.End = e.Start
	}
	if e.End > len(p.src) {
		e.End = len(p.src)
	}
	e.Raw = strings.TrimSpace(p.src[e.Start:e.End])
	if child != nil {
		e.Elem = child
	}
	for _, fn := range extra {
		fn(e)
	}
	return e
}

func (p *typeParser) parseUnion() (*TypeExpr, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxTypeNesting {
		return nil, fmt.Errorf("type expression nesting too deep")
	}
	start := p.cur().start
	first, err := p.parsePostfix()
	if err != nil {
		return nil, err
	}
	members := []*TypeExpr{first}
	for p.cur().kind == tokPunct && p.cur().text == "|" {
		p.next()
		m, err := p.parsePostfix()
		if err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	if len(members) == 1 {
		return first, nil
	}
	e := p.makeExpr(TypeUnion, start, nil)
	e.Members = members
	return e, nil
}

func (p *typeParser) parsePostfix() (*TypeExpr, error) {
	start := p.cur().start
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		if p.cur().kind == tokPunct && p.cur().text == "?" {
			p.next()
			expr = p.makeExpr(TypeOptional, start, expr)
			continue
		}
		if p.cur().kind == tokPunct && p.cur().text == "[" {
			if p.pos+1 < len(p.toks) && p.toks[p.pos+1].kind == tokPunct && p.toks[p.pos+1].text == "]" {
				p.next()
				p.next()
				expr = p.makeExpr(TypeArray, start, expr)
				continue
			}
		}
		break
	}
	return expr, nil
}

func (p *typeParser) parsePrimary() (*TypeExpr, error) {
	t := p.cur()
	if t.kind == tokEOF {
		return nil, fmt.Errorf("unexpected end of type %q", p.src)
	}
	if t.kind == tokNumber || t.kind == tokString {
		p.next()
		if t.kind == tokNumber {
			if err := validateNumberLiteral(t.text); err != nil {
				return nil, fmt.Errorf("invalid numeric literal type %q: %w", t.text, err)
			}
		}
		e := p.makeExpr(TypeLiteral, t.start, nil)
		e.Literal = t.text
		return e, nil
	}
	if t.kind == tokIdent {
		if (t.text == "fun" || t.text == "function") && p.pos+1 < len(p.toks) &&
			p.toks[p.pos+1].kind == tokPunct && p.toks[p.pos+1].text == "(" {
			return p.parseFunctionType()
		}
		p.next()
		if t.text == "true" || t.text == "false" {
			e := p.makeExpr(TypeLiteral, t.start, nil)
			e.Literal = t.text
			return e, nil
		}
		e := p.makeExpr(TypeNamed, t.start, nil)
		e.Name = t.text
		e.NameStart = t.start
		e.NameEnd = t.end
		if p.cur().kind == tokPunct && p.cur().text == "<" {
			p.next()
			for {
				arg, err := p.parseUnion()
				if err != nil {
					return nil, err
				}
				e.GenericArgs = append(e.GenericArgs, arg)
				if p.cur().kind == tokPunct && p.cur().text == "," {
					p.next()
					continue
				}
				break
			}
			if err := p.expectPunct(">"); err != nil {
				return nil, err
			}
			e.End = p.prevEnd()
			e.Raw = strings.TrimSpace(p.src[e.Start:e.End])
		}
		return e, nil
	}
	if t.kind == tokPunct && t.text == "(" {
		start := t.start
		p.next()
		inner, err := p.parseUnion()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct(")"); err != nil {
			return nil, err
		}
		inner.Start = start
		inner.End = p.prevEnd()
		inner.Raw = strings.TrimSpace(p.src[inner.Start:inner.End])
		return inner, nil
	}
	if t.kind == tokPunct && t.text == "{" {
		return p.parseTableType()
	}
	return nil, fmt.Errorf("unexpected token %q in type %q", t.text, p.src)
}

func (p *typeParser) parseTableType() (*TypeExpr, error) {
	start := p.cur().start
	p.next() // {
	e := p.makeExpr(TypeTable, start, nil)
	firstField := true
	for p.cur().kind != tokEOF && !(p.cur().kind == tokPunct && p.cur().text == "}") {
		if !firstField {
			if p.cur().kind == tokPunct && (p.cur().text == "," || p.cur().text == ";") {
				p.next()
				if p.cur().kind == tokPunct && p.cur().text == "}" {
					break
				}
			} else {
				return nil, fmt.Errorf("expected ',' or ';' between table type fields near %q", p.cur().text)
			}
		} else if p.cur().kind == tokPunct && (p.cur().text == "," || p.cur().text == ";") {
			return nil, fmt.Errorf("unexpected token %q in table type %q", p.cur().text, p.src)
		}
		var field TypeField
		if p.cur().kind == tokPunct && p.cur().text == "[" {
			p.next()
			key, err := p.parseUnion()
			if err != nil {
				return nil, err
			}
			if err := p.expectPunct("]"); err != nil {
				return nil, err
			}
			if err := p.expectPunct(":"); err != nil {
				return nil, err
			}
			val, err := p.parseUnion()
			if err != nil {
				return nil, err
			}
			field = TypeField{Indexer: true, Key: key, Value: val}
		} else if p.cur().kind == tokIdent {
			name := p.cur().text
			p.next()
			optional := false
			if p.cur().kind == tokPunct && p.cur().text == "?" {
				optional = true
				p.next()
			}
			if err := p.expectPunct(":"); err != nil {
				return nil, err
			}
			val, err := p.parseUnion()
			if err != nil {
				return nil, err
			}
			field = TypeField{Name: name, Optional: optional, Value: val}
		} else {
			return nil, fmt.Errorf("unexpected token %q in table type %q", p.cur().text, p.src)
		}
		e.Fields = append(e.Fields, field)
		firstField = false
	}
	if err := p.expectPunct("}"); err != nil {
		return nil, err
	}
	e.End = p.prevEnd()
	e.Raw = strings.TrimSpace(p.src[e.Start:e.End])
	return e, nil
}

func (p *typeParser) parseFunctionType() (*TypeExpr, error) {
	start := p.cur().start
	p.next() // fun/function
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	e := p.makeExpr(TypeFunction, start, nil)
	for p.cur().kind != tokEOF && !(p.cur().kind == tokPunct && p.cur().text == ")") {
		var param TypeParam
		if p.cur().kind == tokEllipsis {
			p.next()
			param.Name = "..."
			param.Vararg = true
			if p.cur().kind == tokPunct && p.cur().text == ":" {
				p.next()
				typ, err := p.parseUnion()
				if err != nil {
					return nil, err
				}
				param.Type = typ
			}
		} else if p.cur().kind == tokIdent {
			param.Name = p.cur().text
			p.next()
			if p.cur().kind == tokPunct && p.cur().text == "?" {
				param.Optional = true
				p.next()
			}
			if p.cur().kind == tokPunct && p.cur().text == ":" {
				p.next()
				typ, err := p.parseUnion()
				if err != nil {
					return nil, err
				}
				param.Type = typ
			}
		} else {
			return nil, fmt.Errorf("unexpected token %q in function type %q", p.cur().text, p.src)
		}
		e.Params = append(e.Params, param)
		if p.cur().kind == tokPunct && p.cur().text == "," {
			p.next()
			if p.cur().kind == tokPunct && p.cur().text == ")" {
				break // tolerate a trailing comma
			}
			continue
		}
		break
	}
	if err := p.expectPunct(")"); err != nil {
		return nil, err
	}
	if p.cur().kind == tokPunct && p.cur().text == ":" {
		p.next()
		for {
			ret, err := p.parseUnion()
			if err != nil {
				return nil, err
			}
			e.Returns = append(e.Returns, ret)
			if p.cur().kind == tokPunct && p.cur().text == "," {
				p.next()
				continue
			}
			break
		}
	}
	e.End = p.prevEnd()
	e.Raw = strings.TrimSpace(p.src[e.Start:e.End])
	return e, nil
}

func validateNumberLiteral(s string) error {
	t := s
	if strings.HasPrefix(t, "-") {
		t = t[1:]
	}
	if t == "" {
		return errors.New("empty literal")
	}
	base := 10
	if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
		base = 16
		t = t[2:]
	} else if strings.HasPrefix(t, "0b") || strings.HasPrefix(t, "0B") {
		base = 2
		t = t[2:]
	}
	digits := 0
	dots := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c == '.' {
			dots++
			continue
		}
		switch base {
		case 16:
			if isHexDigit(c) {
				digits++
				continue
			}
		case 2:
			if c == '0' || c == '1' {
				digits++
				continue
			}
		default:
			if c >= '0' && c <= '9' {
				digits++
				continue
			}
		}
		return fmt.Errorf("invalid digit %q", c)
	}
	if digits == 0 {
		return errors.New("no digits")
	}
	if dots > 1 {
		return errors.New("multiple decimal points")
	}
	return nil
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// TypeRef is one named-type occurrence inside a parsed type expression. Start
// and End are byte offsets into the string passed to the parser (relative to
// the root expression's source).
type TypeRef struct {
	Name  string
	Start int
	End   int
}

// NamedTypeRefs returns all named-type occurrences with spans in source order.
func NamedTypeRefs(expr *TypeExpr) []TypeRef {
	var out []TypeRef
	var walk func(*TypeExpr)
	walk = func(t *TypeExpr) {
		if t == nil {
			return
		}
		switch t.Kind {
		case TypeNamed:
			start, end := t.NameStart, t.NameEnd
			if end <= start {
				start, end = t.Start, t.End
			}
			out = append(out, TypeRef{Name: t.Name, Start: start, End: end})
			for _, a := range t.GenericArgs {
				walk(a)
			}
		case TypeUnion:
			for _, m := range t.Members {
				walk(m)
			}
		case TypeOptional, TypeArray:
			walk(t.Elem)
		case TypeTable:
			for _, f := range t.Fields {
				walk(f.Key)
				walk(f.Value)
			}
		case TypeFunction:
			for _, p := range t.Params {
				walk(p.Type)
			}
			for _, r := range t.Returns {
				walk(r)
			}
		}
	}
	walk(expr)
	return out
}
