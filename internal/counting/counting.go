// Package counting implements PICO-8 0.2.7 token and character counting for a
// flat source buffer. It is independent of parsing and never panics on
// incomplete or malformed input.
package counting

import (
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

const (
	// TokenLimit is the PICO-8 0.2.7 token limit.
	TokenLimit = 8192
	// CharLimit is the PICO-8 0.2.7 character limit (CHAR-001, verified).
	CharLimit = 65535
)

// TokenContribution is one significant token's contribution to the total.
type TokenContribution struct {
	Span       source.Span
	TokenIndex int
	Count      int
}

// TokenCount is the result of counting tokens over a lexer token stream.
type TokenCount struct {
	Total         int
	Contributions []TokenContribution
}

// CountTokens counts PICO-8 tokens over tokens (which may include trivia).
// Trivia contributes zero and is omitted from Contributions. The rule table is
// fixture-backed (counting.md / quirks.md TOK-* rows): identifiers, literals,
// keywords except local/end, operators except free punctuation, and opening
// brackets count 1; local, end, commas, semicolons, periods, colons, closers,
// trivia, and adjacent folded unary +/-~ signs cost 0. PICO-8 also counts
// local/end as 1 immediately after '.'/':', adds an extra token for a directly
// adjacent two-character compound/comparison operator after '<<'/'>>', and
// stops counting after an invalid long-bracket delimiter error token.
func CountTokens(tokens []lexer.Token) TokenCount {
	res := TokenCount{Contributions: make([]TokenContribution, 0, len(tokens))}
	prevSig := -1
	disabled := false
	for i := range tokens {
		tok := &tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		count := tokenWeight(tok)
		if !disabled && tok.Kind == lexer.TokenKeyword && (tok.Text == "local" || tok.Text == "end") &&
			prevSig >= 0 && tokens[prevSig].Kind == lexer.TokenOperator &&
			(tokens[prevSig].Text == "." || tokens[prevSig].Text == ":") {
			count = 1
		}
		if !disabled && prevSig >= 0 && tok.Kind == lexer.TokenOperator &&
			tokens[prevSig].Kind == lexer.TokenOperator &&
			(tokens[prevSig].Text == "<<" || tokens[prevSig].Text == ">>") &&
			tokens[prevSig].Span.End == tok.Span.Start && splitsAfterShift(tok.Text) {
			count++
		}
		if (tok.Kind == lexer.TokenOperator && (tok.Text == "-" || tok.Text == "~")) &&
			isUnaryContext(tokens, prevSig) {
			next := nextSignificant(tokens, i+1)
			if next >= 0 && tokens[next].Kind == lexer.TokenNumber &&
				tok.Span.End == tokens[next].Span.Start {
				count = 0
			}
		}
		if disabled {
			count = 0
		}
		res.Contributions = append(res.Contributions, TokenContribution{
			Span:       tok.Span,
			TokenIndex: i,
			Count:      count,
		})
		res.Total += count
		prevSig = i
		if isInvalidLongBracketToken(tok) {
			disabled = true
		}
	}
	return res
}

func isInvalidLongBracketToken(tok *lexer.Token) bool {
	return tok.Kind == lexer.TokenError && len(tok.Text) >= 2 && tok.Text[0] == '['
}

func splitsAfterShift(op string) bool {
	if len(op) != 2 || op[1] != '=' {
		return false
	}
	switch op[0] {
	case '-', '+', '*', '/', '%', '\\', '^', '&', '|', '~', '!':
		return true
	}
	return false
}

func tokenWeight(tok *lexer.Token) int {
	switch tok.Kind {
	case lexer.TokenWhitespace, lexer.TokenNewline, lexer.TokenLineComment, lexer.TokenLongComment:
		return 0
	case lexer.TokenIdentifier, lexer.TokenNumber, lexer.TokenString,
		lexer.TokenLongString, lexer.TokenQuestion, lexer.TokenError:
		return 1
	case lexer.TokenKeyword:
		if tok.Text == "local" || tok.Text == "end" {
			return 0
		}
		return 1
	case lexer.TokenOperator:
		switch tok.Text {
		case ",", ";", ".", ":", "::", ")", "]", "}":
			return 0
		default:
			return 1
		}
	default:
		return 0
	}
}

func nextSignificant(tokens []lexer.Token, from int) int {
	for i := from; i < len(tokens); i++ {
		if !tokens[i].Kind.IsTrivia() {
			return i
		}
	}
	return -1
}

func isUnaryContext(tokens []lexer.Token, prevSig int) bool {
	if prevSig < 0 {
		return false
	}
	prev := &tokens[prevSig]
	if endsExpression(prev) {
		return false
	}
	if prev.Kind == lexer.TokenKeyword && prev.Text == "in" {
		return false
	}
	if prev.Kind == lexer.TokenOperator {
		switch prev.Text {
		case "#", "@", "$", "..":
			return false
		}
	}
	return true
}

func endsExpression(tok *lexer.Token) bool {
	switch tok.Kind {
	case lexer.TokenIdentifier, lexer.TokenNumber, lexer.TokenString,
		lexer.TokenLongString:
		return true
	case lexer.TokenKeyword:
		return tok.Text == "true" || tok.Text == "false" || tok.Text == "nil" || tok.Text == "end"
	case lexer.TokenOperator:
		switch tok.Text {
		case ")", "]", "}", "...":
			return true
		}
	}
	return false
}

// CountChars returns the PICO-8 INFO character count for the exact flat bytes
// in src. Each recognized P8SCII glyph UTF-8 sequence counts as one character;
// every other byte (including CR, LF, NUL, and other invalid bytes) counts as
// one character. No normalization or truncation is applied by the counter.
func CountChars(src []byte) int {
	total := 0
	WalkChars(src, func(_, _ int) { total++ })
	return total
}

// WalkChars visits each counted character unit with its start byte and byte
// length. P8SCII multibyte glyph sequences are single units; every other byte
// (including truncated glyph bytes and invalid bytes) is one unit.
func WalkChars(src []byte, yield func(start, size int)) {
	for i := 0; i < len(src); {
		if src[i] >= 0x80 {
			matched := false
			for _, seq := range glyphByLead[src[i]] {
				if len(src)-i >= len(seq) && string(src[i:i+len(seq)]) == seq {
					yield(i, len(seq))
					i += len(seq)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		yield(i, 1)
		i++
	}
}

// CountCharsRange counts characters in span (clamped to src bounds).
func CountCharsRange(src []byte, span source.Span) int {
	return CountChars(span.Slice(src))
}
