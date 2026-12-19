// Package lexer implements the PICO-8 0.2.7 lexical grammar as a lossless
// token stream. Every byte of the input belongs to exactly one token.
package lexer

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/source"
)

// TokenKind classifies a lossless token.
type TokenKind int

const (
	TokenEOF TokenKind = iota
	TokenWhitespace
	TokenNewline
	TokenLineComment
	TokenLongComment
	TokenIdentifier
	TokenKeyword
	TokenNumber
	TokenString
	TokenLongString
	TokenOperator
	TokenQuestion
	TokenError
)

// String returns a stable lowercase kind name.
func (k TokenKind) String() string {
	switch k {
	case TokenEOF:
		return "eof"
	case TokenWhitespace:
		return "whitespace"
	case TokenNewline:
		return "newline"
	case TokenLineComment:
		return "line_comment"
	case TokenLongComment:
		return "long_comment"
	case TokenIdentifier:
		return "identifier"
	case TokenKeyword:
		return "keyword"
	case TokenNumber:
		return "number"
	case TokenString:
		return "string"
	case TokenLongString:
		return "long_string"
	case TokenOperator:
		return "operator"
	case TokenQuestion:
		return "question"
	case TokenError:
		return "error"
	default:
		return "unknown"
	}
}

// IsTrivia reports whether the kind is non-significant trivia.
func (k TokenKind) IsTrivia() bool {
	switch k {
	case TokenWhitespace, TokenNewline, TokenLineComment, TokenLongComment:
		return true
	default:
		return false
	}
}

// Token is one lexical token. Span is its exact raw source range; Text is the
// raw substring (byte-faithful, never case-folded or normalized).
type Token struct {
	Kind    TokenKind
	Span    source.Span
	Text    string
	Doc     bool
	Invalid bool
}

// IsTrivia reports whether t is trivia.
func (t Token) IsTrivia() bool { return t.Kind.IsTrivia() }

// Result is the result of lexing a source buffer.
type Result struct {
	Tokens      []Token
	Diagnostics []source.Diagnostic
}

var keywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true,
	"end": true, "false": true, "for": true, "function": true, "goto": true,
	"if": true, "in": true, "local": true, "nil": true, "not": true,
	"or": true, "repeat": true, "return": true, "then": true, "true": true,
	"until": true, "while": true,
}

// IsKeyword reports whether s is a lowercase PICO-8 keyword.
func IsKeyword(s string) bool { return keywords[s] }

// Keywords returns the fixed list of recognized lowercase keywords.
func Keywords() []string {
	return []string{
		"and", "break", "do", "else", "elseif", "end", "false", "for",
		"function", "goto", "if", "in", "local", "nil", "not", "or",
		"repeat", "return", "then", "true", "until", "while",
	}
}

// operators are matched longest-first by the lexer.
var operators = []string{
	">>>=", "<<>=", ">><=",
	"...", "..=", ">>>", "<<>", ">><", "<<=", ">>=", "^^=",
	"+=", "-=", "*=", "/=", "%=", "\\=", "^=", "&=", "|=",
	"==", "~=", "!=", "..", "::", "<=", ">=", "<<", ">>", "^^",
	"+", "-", "*", "/", "%", "\\", "^", "#", "&", "|", "~", "@", "$",
	"=", "<", ">", "(", ")", "[", "]", "{", "}", ",", ";", ":", ".",
}

// Lex tokenizes src. The result is independent of package state and safe for
// concurrent use.
func Lex(src []byte) Result {
	l := lexer{src: src}
	l.run()
	return Result{Tokens: l.tokens, Diagnostics: l.diags}
}

type lexer struct {
	src    []byte
	i      int
	tokens []Token
	diags  []source.Diagnostic
}

func (l *lexer) run() {
	for l.i < len(l.src) {
		c := l.src[l.i]
		switch {
		case c == '\n' || c == '\r':
			l.scanNewline()
		case c == ' ' || c == '\t' || c == '\v' || c == '\f':
			l.scanWhitespace()
		case c == '-' && l.peek(1) == '-':
			l.scanDashComment()
		case c == '/' && l.peek(1) == '/':
			l.scanLineComment(false)
		case c == '"' || c == '\'':
			l.scanShortString(c)
		case c == '[':
			if level, openEnd, ok := longBracketOpen(l.src, l.i); ok {
				l.scanLongString(level, openEnd)
			} else if l.peek(1) == '=' {
				l.scanInvalidLongBracket()
			} else {
				l.scanOperator()
			}
		case isDigit(c), c == '.' && isDigit(l.peek(1)):
			l.scanNumber()
		case isIdentStart(c):
			l.scanIdentifier()
		case c == '?':
			l.emit(TokenQuestion, l.i, l.i+1, false)
			l.i++
		default:
			l.scanOperator()
		}
	}
}

func (l *lexer) peek(offset int) byte {
	if l.i+offset >= len(l.src) {
		return 0
	}
	return l.src[l.i+offset]
}

func (l *lexer) emit(kind TokenKind, start, end int, invalid bool) Token {
	t := Token{
		Kind:    kind,
		Span:    source.Span{Start: start, End: end},
		Text:    string(l.src[start:end]),
		Invalid: invalid,
	}
	l.tokens = append(l.tokens, t)
	return t
}

func (l *lexer) diag(start, end int, message string) {
	l.diags = append(l.diags, source.Diagnostic{
		Code:     "syntax-error",
		Severity: source.SeverityError,
		Message:  message,
		Span:     source.Span{Start: start, End: end},
	})
}

func (l *lexer) scanNewline() {
	start := l.i
	if l.src[l.i] == '\r' && l.i+1 < len(l.src) && l.src[l.i+1] == '\n' {
		l.i += 2
	} else {
		l.i++
	}
	l.emit(TokenNewline, start, l.i, false)
}

func (l *lexer) scanWhitespace() {
	start := l.i
	for l.i < len(l.src) {
		switch l.src[l.i] {
		case ' ', '\t', '\v', '\f':
			l.i++
		default:
			l.emit(TokenWhitespace, start, l.i, false)
			return
		}
	}
	l.emit(TokenWhitespace, start, l.i, false)
}

func (l *lexer) scanLineComment(doc bool) {
	start := l.i
	for l.i < len(l.src) && l.src[l.i] != '\n' && l.src[l.i] != '\r' {
		l.i++
	}
	l.emit(TokenLineComment, start, l.i, false)
	if doc {
		l.tokens[len(l.tokens)-1].Doc = true
	}
}

func (l *lexer) scanDashComment() {
	start := l.i
	// Long comment: --[=*[ ... ]=*]
	if level, openEnd, ok := longBracketOpen(l.src, l.i+2); ok {
		l.i = openEnd
		if closeStart, ok := findLongClose(l.src, l.i, level); ok {
			l.i = closeStart
			l.emit(TokenLongComment, start, l.i, false)
			return
		}
		// PICO-8 reporting still rejects the opener as unfinished, but INFO
		// token counting treats the unmatched opener as a line comment and
		// lexes following lines normally.
		l.i = openEnd
		for l.i < len(l.src) && l.src[l.i] != '\n' && l.src[l.i] != '\r' {
			l.i++
		}
		l.emit(TokenLongComment, start, l.i, true)
		l.diag(start, len(l.src), "unfinished long comment")
		return
	}
	l.i += 2
	for l.i < len(l.src) && l.src[l.i] != '\n' && l.src[l.i] != '\r' {
		l.i++
	}
	text := string(l.src[start:l.i])
	doc := strings.HasPrefix(text, "---") && !strings.HasPrefix(text, "----")
	l.emit(TokenLineComment, start, l.i, false)
	if doc {
		l.tokens[len(l.tokens)-1].Doc = true
	}
}

func (l *lexer) scanInvalidLongBracket() {
	start := l.i
	l.i++
	for l.i < len(l.src) && l.src[l.i] == '=' {
		l.i++
	}
	text := string(l.src[start:l.i])
	l.emit(TokenError, start, l.i, true)
	l.diag(start, l.i, fmt.Sprintf("invalid long string delimiter near '%s'", text))
}

func (l *lexer) scanShortString(quote byte) {
	start := l.i
	invalid := false
	l.i++
	for l.i < len(l.src) {
		c := l.src[l.i]
		if c == quote {
			l.i++
			l.emit(TokenString, start, l.i, invalid)
			return
		}
		if c == '\n' || c == '\r' {
			l.emit(TokenString, start, l.i, true)
			l.diag(start, l.i, "unfinished string")
			return
		}
		if c == '\\' {
			escStart := l.i
			l.i++
			if l.i >= len(l.src) {
				l.emit(TokenString, start, l.i, true)
				l.diag(start, l.i, "unfinished string")
				return
			}
			e := l.src[l.i]
			if e == '\n' || e == '\r' {
				if e == '\r' && l.i+1 < len(l.src) && l.src[l.i+1] == '\n' {
					l.i += 2
				} else {
					l.i++
				}
				continue
			}
			if e == 'z' {
				l.i++
				for l.i < len(l.src) {
					switch l.src[l.i] {
					case ' ', '\t', '\v', '\f', '\n':
						l.i++
					case '\r':
						if l.i+1 < len(l.src) && l.src[l.i+1] == '\n' {
							l.i += 2
						} else {
							l.i++
						}
					default:
						goto doneZ
					}
				}
			doneZ:
				continue
			}
			if e == 'x' {
				if l.i+2 < len(l.src) && isHex(l.src[l.i+1]) && isHex(l.src[l.i+2]) {
					l.i += 3
					continue
				}
				invalid = true
				l.diag(escStart, escStart+2, fmt.Sprintf("invalid escape sequence near '\\%c'", e))
				l.i++
				continue
			}
			if isDigit(e) {
				value := int(e - '0')
				l.i++
				for n := 1; n < 3 && l.i < len(l.src) && isDigit(l.src[l.i]); n++ {
					value = value*10 + int(l.src[l.i]-'0')
					l.i++
				}
				if value > 255 {
					invalid = true
					l.diag(escStart, l.i, fmt.Sprintf("decimal escape too large near '%s'", l.src[escStart:l.i]))
				}
				continue
			}
			if strings.ContainsRune("abfnrtv\\\"'*+-|#^", rune(e)) {
				l.i++
				continue
			}
			invalid = true
			l.diag(escStart, l.i+1, fmt.Sprintf("invalid escape sequence near '\\%c'", e))
			l.i++
			continue
		}
		l.i++
	}
	l.emit(TokenString, start, l.i, true)
	l.diag(start, l.i, "unfinished string")
}

func (l *lexer) scanLongString(level, openEnd int) {
	start := l.i
	l.i = openEnd
	if closeStart, ok := findLongClose(l.src, l.i, level); ok {
		l.i = closeStart
		l.emit(TokenLongString, start, l.i, false)
		return
	}
	l.i = len(l.src)
	l.emit(TokenLongString, start, l.i, true)
	l.diag(start, l.i, "unfinished long string")
}

func (l *lexer) scanIdentifier() {
	start := l.i
	for l.i < len(l.src) && isIdentContinue(l.src[l.i]) {
		l.i++
	}
	text := string(l.src[start:l.i])
	kind := TokenIdentifier
	if keywords[text] {
		kind = TokenKeyword
	}
	l.emit(kind, start, l.i, false)
}

func (l *lexer) scanNumber() {
	start := l.i
	if l.src[l.i] == '0' && l.i+1 < len(l.src) {
		switch l.src[l.i+1] {
		case 'x', 'X':
			l.scanBasedNumber(start, 16)
			return
		case 'b', 'B':
			l.scanBasedNumber(start, 2)
			return
		}
	}
	j := l.i
	digits := 0
	dots := 0
	for j < len(l.src) && (isDigit(l.src[j]) || l.src[j] == '.') {
		if l.src[j] == '.' {
			dots++
		} else {
			digits++
		}
		j++
	}
	// A single trailing dot is valid, but multiple dots form a malformed number
	// run (e.g. 1..2) that is consumed as one invalid token.
	text := string(l.src[start:j])
	invalid := dots > 1 || digits == 0
	// A bare dot is punctuation, not a number; callers only enter for digit or
	// '.' followed by a digit, so digits==0 can only happen for malformed runs.
	l.i = j
	l.emit(TokenNumber, start, l.i, invalid)
	if invalid {
		l.diag(start, l.i, fmt.Sprintf("malformed number near '%s'", text))
	}
}

func (l *lexer) scanBasedNumber(start, base int) {
	i := start + 2
	digits := 0
	dots := 0
	for i < len(l.src) {
		c := l.src[i]
		if c == '.' {
			dots++
			i++
			continue
		}
		if isBaseDigit(c, base) {
			digits++
			i++
			continue
		}
		break
	}
	text := string(l.src[start:i])
	if digits == 0 {
		// Consume only the prefix (and dot if present); a trailing invalid digit
		// such as the 2 in 0b2 starts a separate token.
		if dots > 0 {
			l.i = i
		} else {
			l.i = start + 2
		}
		l.emit(TokenNumber, start, l.i, true)
		l.diag(start, l.i, fmt.Sprintf("malformed number near '%s'", text))
		return
	}
	invalid := dots > 1
	l.i = i
	l.emit(TokenNumber, start, l.i, invalid)
	if invalid {
		l.diag(start, l.i, fmt.Sprintf("malformed number near '%s'", text))
	}
}

func (l *lexer) scanOperator() {
	rest := l.src[l.i:]
	for _, op := range operators {
		if len(rest) >= len(op) && string(rest[:len(op)]) == op {
			start := l.i
			l.i += len(op)
			l.emit(TokenOperator, start, l.i, false)
			return
		}
	}
	start := l.i
	l.i++
	l.emit(TokenError, start, l.i, true)
	l.diag(start, l.i, fmt.Sprintf("unexpected character %q", l.src[start]))
}

func longBracketOpen(src []byte, start int) (level int, openEnd int, ok bool) {
	if start >= len(src) || src[start] != '[' {
		return 0, 0, false
	}
	i := start + 1
	for i < len(src) && src[i] == '=' {
		level++
		i++
	}
	if i < len(src) && src[i] == '[' {
		return level, i + 1, true
	}
	return 0, 0, false
}

func findLongClose(src []byte, start, level int) (closeEnd int, ok bool) {
	for i := start; i < len(src); i++ {
		if src[i] != ']' {
			continue
		}
		j := i + 1
		seen := 0
		for j < len(src) && src[j] == '=' && seen < level {
			seen++
			j++
		}
		if seen == level && j < len(src) && src[j] == ']' {
			return j + 1, true
		}
	}
	return 0, false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isBaseDigit(c byte, base int) bool {
	if base == 16 {
		return isHex(c)
	}
	return c == '0' || c == '1'
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentContinue(c byte) bool {
	return isIdentStart(c) || isDigit(c)
}
