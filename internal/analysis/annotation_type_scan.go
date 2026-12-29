package analysis

import "strings"

// typePrefixScan is the result of scanning an incomplete type expression up to
// the cursor for a completable type position.
type typePrefixScan struct {
	slot       bool
	tokenStart int // byte offset within the scanned string
}

type typePrefixTokenKind byte

const (
	typePrefixIdent typePrefixTokenKind = iota
	typePrefixNumber
	typePrefixString
	typePrefixPunct
	typePrefixEllipsis
)

type typePrefixToken struct {
	kind       typePrefixTokenKind
	text       string
	start      int
	end        int
	incomplete bool
}

type typeScanStatus int

const (
	typeScanOK typeScanStatus = iota
	typeScanSlot
	typeScanStop
)

type typePrefixParser struct {
	s      string
	toks   []typePrefixToken
	pos    int
	cursor int
	result typePrefixScan
}

// scanTypePrefix scans s (the type-expression text up to the cursor) and
// reports whether the cursor is in a completable type position. Only grammar
// relevant to completion is validated; malformed input simply stops
// completion rather than producing diagnostics.
func scanTypePrefix(s string) (typePrefixScan, bool) {
	p := &typePrefixParser{s: s, toks: lexTypePrefix(s), cursor: len(s)}
	st := p.parseUnion()
	if st == typeScanSlot && p.result.slot {
		return p.result, true
	}
	return typePrefixScan{}, false
}

func lexTypePrefix(s string) []typePrefixToken {
	var toks []typePrefixToken
	for i := 0; i < len(s); {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		start := i
		if c == '.' && i+2 < len(s) && s[i:i+3] == "..." {
			toks = append(toks, typePrefixToken{kind: typePrefixEllipsis, text: "...", start: start, end: i + 3})
			i += 3
			continue
		}
		if c == '"' || c == '\'' {
			quote := c
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\\' {
					if i+1 < len(s) {
						i += 2
					} else {
						i++
					}
					continue
				}
				if s[i] == quote {
					i++
					closed = true
					break
				}
				i++
			}
			toks = append(toks, typePrefixToken{
				kind: typePrefixString, text: s[start:i], start: start, end: i, incomplete: !closed,
			})
			continue
		}
		if c == '[' {
			j := i + 1
			for j < len(s) && s[j] == '=' {
				j++
			}
			if j < len(s) && s[j] == '[' {
				close := "]" + strings.Repeat("=", j-(i+1)) + "]"
				if rel := strings.Index(s[j+1:], close); rel >= 0 {
					end := j + 1 + rel + len(close)
					toks = append(toks, typePrefixToken{
						kind: typePrefixString, text: s[start:end], start: start, end: end,
					})
					i = end
					continue
				}
				toks = append(toks, typePrefixToken{
					kind: typePrefixString, text: s[start:], start: start, end: len(s), incomplete: true,
				})
				i = len(s)
				continue
			}
		}
		negNumber := c == '-' && i+1 < len(s) &&
			(isTypeScanDigit(s[i+1]) || (s[i+1] == '.' && i+2 < len(s) && isTypeScanDigit(s[i+2])))
		if negNumber || isTypeScanDigit(c) || (c == '.' && i+1 < len(s) && isTypeScanDigit(s[i+1])) {
			i++
			for i < len(s) && (isTypeScanAlnum(s[i]) || s[i] == '.') {
				i++
			}
			toks = append(toks, typePrefixToken{
				kind: typePrefixNumber, text: s[start:i], start: start, end: i,
			})
			continue
		}
		if isTypeScanIdentStart(c) {
			i++
			for i < len(s) {
				if isTypeScanIdentContinue(s[i]) {
					i++
					continue
				}
				if s[i] == '.' && i+1 < len(s) && isTypeScanIdentStart(s[i+1]) {
					i++
					continue
				}
				break
			}
			toks = append(toks, typePrefixToken{
				kind: typePrefixIdent, text: s[start:i], start: start, end: i,
			})
			continue
		}
		switch c {
		case '?', '|', ',', ':', ';', '(', ')', '{', '}', '[', ']', '<', '>', '.':
			toks = append(toks, typePrefixToken{
				kind: typePrefixPunct, text: string(c), start: start, end: start + 1,
			})
		default:
			toks = append(toks, typePrefixToken{
				kind: typePrefixPunct, text: string(c), start: start, end: start + 1,
			})
		}
		i++
	}
	return toks
}

func isTypeScanDigit(c byte) bool { return c >= '0' && c <= '9' }

func isTypeScanAlnum(c byte) bool {
	return isTypeScanDigit(c) ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isTypeScanIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c >= 0x80
}

func isTypeScanIdentContinue(c byte) bool { return isTypeScanAlnum(c) || c >= 0x80 }

func (p *typePrefixParser) peek() (typePrefixToken, bool) {
	if p.pos < 0 || p.pos >= len(p.toks) {
		return typePrefixToken{}, false
	}
	return p.toks[p.pos], true
}

func (p *typePrefixParser) advance() typePrefixToken {
	t := p.toks[p.pos]
	p.pos++
	return t
}

func (p *typePrefixParser) slotAt(start int) typeScanStatus {
	p.result = typePrefixScan{slot: true, tokenStart: start}
	return typeScanSlot
}

func (p *typePrefixParser) emptySlot() typeScanStatus {
	return p.slotAt(p.cursor)
}

func (p *typePrefixParser) parseUnion() typeScanStatus {
	st := p.parsePostfix()
	if st != typeScanOK {
		return st
	}
	for {
		tok, ok := p.peek()
		if !ok || tok.kind != typePrefixPunct || tok.text != "|" {
			break
		}
		p.advance()
		st = p.parsePostfix()
		if st != typeScanOK {
			return st
		}
	}
	return typeScanOK
}

func (p *typePrefixParser) parsePostfix() typeScanStatus {
	st := p.parsePrimary()
	if st != typeScanOK {
		return st
	}
	for {
		tok, ok := p.peek()
		if !ok {
			break
		}
		if tok.kind == typePrefixPunct && tok.text == "?" {
			p.advance()
			continue
		}
		if tok.kind == typePrefixPunct && tok.text == "[" {
			if p.pos+1 < len(p.toks) && p.toks[p.pos+1].kind == typePrefixPunct && p.toks[p.pos+1].text == "]" {
				p.advance()
				p.advance()
				continue
			}
			return typeScanStop
		}
		break
	}
	return typeScanOK
}

func (p *typePrefixParser) parsePrimary() typeScanStatus {
	tok, ok := p.peek()
	if !ok {
		return p.emptySlot()
	}
	switch tok.kind {
	case typePrefixNumber, typePrefixString:
		if tok.incomplete {
			return typeScanStop
		}
		p.advance()
		return typeScanOK
	case typePrefixEllipsis:
		return typeScanStop
	case typePrefixIdent:
		if (tok.text == "fun" || tok.text == "function") && p.pos+1 < len(p.toks) &&
			p.toks[p.pos+1].kind == typePrefixPunct && p.toks[p.pos+1].text == "(" {
			return p.parseFunctionType()
		}
		if p.pos == len(p.toks)-1 && tok.end == p.cursor {
			return p.slotAt(tok.start)
		}
		p.advance()
		if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == "." &&
			p.pos == len(p.toks)-1 && nxt.end == p.cursor {
			return p.slotAt(tok.start)
		}
		if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == "<" {
			p.advance()
			for {
				st := p.parseUnion()
				if st != typeScanOK {
					return st
				}
				nxt, ok = p.peek()
				if !ok {
					return typeScanStop
				}
				if nxt.kind == typePrefixPunct && nxt.text == "," {
					p.advance()
					continue
				}
				if nxt.kind == typePrefixPunct && nxt.text == ">" {
					p.advance()
					break
				}
				return typeScanStop
			}
		}
		return typeScanOK
	case typePrefixPunct:
		switch tok.text {
		case "(":
			p.advance()
			st := p.parseUnion()
			if st != typeScanOK {
				return st
			}
			nxt, ok := p.peek()
			if !ok || nxt.kind != typePrefixPunct || nxt.text != ")" {
				return typeScanStop
			}
			p.advance()
			return typeScanOK
		case "{":
			return p.parseTableType()
		default:
			return typeScanStop
		}
	default:
		return typeScanStop
	}
}

func (p *typePrefixParser) parseTableType() typeScanStatus {
	p.advance() // {
	expectField := true
	for {
		tok, ok := p.peek()
		if !ok {
			// Field name (free-form), '[', or '}' is expected. Field names are
			// not completed and a bare '{' offers no type slot.
			return typeScanStop
		}
		if tok.kind == typePrefixPunct && tok.text == "}" {
			p.advance()
			return typeScanOK
		}
		if !expectField {
			if tok.kind == typePrefixPunct && (tok.text == "," || tok.text == ";") {
				p.advance()
				expectField = true
				continue
			}
			return typeScanStop
		}
		if tok.kind == typePrefixPunct && tok.text == "[" {
			p.advance()
			st := p.parseUnion()
			if st != typeScanOK {
				return st
			}
			nxt, ok := p.peek()
			if !ok || nxt.kind != typePrefixPunct || nxt.text != "]" {
				return typeScanStop
			}
			p.advance()
			nxt, ok = p.peek()
			if !ok || nxt.kind != typePrefixPunct || nxt.text != ":" {
				return typeScanStop
			}
			p.advance()
			st = p.parseUnion()
			if st != typeScanOK {
				return st
			}
		} else if tok.kind == typePrefixIdent {
			p.advance()
			if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == "?" {
				p.advance()
			}
			nxt, ok := p.peek()
			if !ok || nxt.kind != typePrefixPunct || nxt.text != ":" {
				return typeScanStop
			}
			p.advance()
			st := p.parseUnion()
			if st != typeScanOK {
				return st
			}
		} else {
			return typeScanStop
		}
		expectField = false
	}
}

func (p *typePrefixParser) parseFunctionType() typeScanStatus {
	p.advance() // fun/function
	p.advance() // (
	expectParam := true
	for {
		tok, ok := p.peek()
		if !ok {
			// Parameter name or '...' is expected (free-form), or ')'.
			return typeScanStop
		}
		if tok.kind == typePrefixPunct && tok.text == ")" {
			p.advance()
			break
		}
		if !expectParam {
			if tok.kind == typePrefixPunct && tok.text == "," {
				p.advance()
				expectParam = true
				continue
			}
			return typeScanStop
		}
		switch {
		case tok.kind == typePrefixEllipsis:
			p.advance()
			if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == ":" {
				p.advance()
				st := p.parseUnion()
				if st != typeScanOK {
					return st
				}
			}
		case tok.kind == typePrefixIdent:
			p.advance()
			if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == "?" {
				p.advance()
			}
			if nxt, ok := p.peek(); ok && nxt.kind == typePrefixPunct && nxt.text == ":" {
				p.advance()
				st := p.parseUnion()
				if st != typeScanOK {
					return st
				}
			}
		default:
			return typeScanStop
		}
		expectParam = false
	}
	if tok, ok := p.peek(); ok && tok.kind == typePrefixPunct && tok.text == ":" {
		p.advance()
		for {
			st := p.parseUnion()
			if st != typeScanOK {
				return st
			}
			nxt, ok := p.peek()
			if !ok {
				break
			}
			if nxt.kind == typePrefixPunct && nxt.text == "," {
				p.advance()
				continue
			}
			break
		}
	}
	return typeScanOK
}
