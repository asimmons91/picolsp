package analysis

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/p8scii"
	"github.com/asimmons91/picolsp/internal/source"
)

type glyphTriggerMatch struct {
	prefix string
	start  int
}

func isGlyphTriggerByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-'
}

func isTabMarkerLine(origin []byte, offset int) bool {
	if offset < 0 || offset > len(origin) {
		return false
	}
	lineStart := offset
	for lineStart > 0 && origin[lineStart-1] != '\n' && origin[lineStart-1] != '\r' {
		lineStart--
	}
	lineEnd := offset
	for lineEnd < len(origin) && origin[lineEnd] != '\n' && origin[lineEnd] != '\r' {
		lineEnd++
	}
	return bytes.HasPrefix(origin[lineStart:lineEnd], []byte("-->8"))
}

func isGlyphAliasProperPrefix(prefix string) bool {
	return len(prefix) > 0 && len(prefix) < len("p8-") && strings.HasPrefix("p8-", prefix)
}

func findGlyphTrigger(origin []byte, offset int) (glyphTriggerMatch, bool) {
	if offset <= 0 || offset > len(origin) {
		return glyphTriggerMatch{}, false
	}
	if offset < len(origin) && isGlyphTriggerByte(origin[offset]) {
		return glyphTriggerMatch{}, false
	}
	start := offset
	for start > 0 && isGlyphTriggerByte(origin[start-1]) {
		start--
	}
	if start == offset {
		return glyphTriggerMatch{}, false
	}
	token := string(origin[start:offset])
	if !strings.HasPrefix(token, "p8-") {
		return glyphTriggerMatch{}, false
	}
	if start > 0 {
		prev := origin[start-1]
		if isIdentifierByte(prev) || prev == '-' || prev == '.' || prev == ':' {
			return glyphTriggerMatch{}, false
		}
	}
	if isTabMarkerLine(origin, start) {
		return glyphTriggerMatch{}, false
	}
	return glyphTriggerMatch{prefix: token, start: start}, true
}

func glyphSnippetContextAllowed(u *Unit, flatOffset int, afterFinalNewline bool) bool {
	if u == nil || u.Assembled == nil || u.Tree == nil {
		return false
	}
	flat := u.Assembled.Text
	if flatOffset < 0 || flatOffset > len(flat) {
		return false
	}
	if u.isFlatSuppressed(flatOffset) {
		return false
	}
	tokens := u.Tree.Tokens
	if tok := tokenContaining(tokens, flatOffset); tok != nil && tok.Kind == lexer.TokenNumber {
		return false
	}
	if flatOffset > 0 {
		if prev := tokenContaining(tokens, flatOffset-1); prev != nil && prev.Span.End == flatOffset {
			if prev.Kind == lexer.TokenNumber && strings.HasSuffix(prev.Text, ".") && !afterFinalNewline {
				return false
			}
		}
	}
	return true
}

func glyphCompletionItem(g p8scii.Glyph, replaceURI string, replaceSpan source.Span) CompletionItem {
	detail := fmt.Sprintf("P8SCII %d", g.Code)
	if g.Button != p8scii.NoButton {
		detail += fmt.Sprintf(" · button %d", g.Button)
	}
	doc := fmt.Sprintf("P8SCII glyph `%s` (%s), alias `%s`, code `chr(%d)`.",
		g.Text, g.Name, g.Alias, g.Code)
	if g.Button != p8scii.NoButton {
		doc += fmt.Sprintf(" Button %d — see [PICO-8 manual](%s).", g.Button, p8scii.ButtonManualURL)
	}
	return CompletionItem{
		Label:            g.Text + " " + g.Name,
		Kind:             "snippet",
		Detail:           detail,
		Documentation:    doc,
		SortText:         "6:" + g.Alias,
		FilterText:       g.Alias,
		InsertText:       g.Text,
		InsertTextFormat: "plaintext",
		ReplaceURI:       replaceURI,
		ReplaceSpan:      replaceSpan,
	}
}

func (u *Unit) completeGlyphAlias(uri string, trigger glyphTriggerMatch, flatOffsets []int, afterFinalNewline bool) *CompletionResult {
	empty := &CompletionResult{IsIncomplete: false, Items: []CompletionItem{}}
	allowed := false
	for _, flatOff := range flatOffsets {
		if glyphSnippetContextAllowed(u, flatOff, afterFinalNewline) {
			allowed = true
			break
		}
	}
	if !allowed {
		return empty
	}
	matches := p8scii.MatchAliasPrefix(trigger.prefix)
	if len(matches) == 0 {
		return empty
	}
	replaceSpan := source.Span{Start: trigger.start, End: trigger.start + len(trigger.prefix)}
	items := make([]CompletionItem, 0, len(matches))
	for _, g := range matches {
		items = append(items, glyphCompletionItem(g, uri, replaceSpan))
	}
	return &CompletionResult{IsIncomplete: false, Items: items}
}
