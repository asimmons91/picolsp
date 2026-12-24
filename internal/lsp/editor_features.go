package lsp

import (
	"bytes"
	"context"
	"strings"

	"go.lsp.dev/protocol"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

const maxFormatterTabSize = 16

func formatterTabSize(tabSize uint32) int {
	if tabSize == 0 {
		return format.DefaultOptions().TabSize
	}
	if tabSize > maxFormatterTabSize {
		return maxFormatterTabSize
	}
	return int(tabSize)
}

func formatterOptionsFor(cfg config.Config, tabSize uint32, insertSpaces bool) format.Options {
	fc := cfg.Formatter
	colWidth := fc.ColumnWidth
	if colWidth == 0 {
		colWidth = -1 // normalized to no width wrapping
	}
	return format.Options{
		TabSize:                 formatterTabSize(tabSize),
		InsertSpaces:            insertSpaces,
		ColumnWidth:             colWidth,
		LineEndings:             format.LineEndings(fc.LineEndings),
		QuoteStyle:              format.QuoteStyle(fc.QuoteStyle),
		CallParentheses:         format.CallParentheses(fc.CallParentheses),
		SpaceAfterFunctionNames: format.SpaceAfterFunctionNames(fc.SpaceAfterFunctionNames),
		BlockNewlineGaps:        format.BlockNewlineGaps(fc.BlockNewlineGaps),
		CollapseSimpleStatement: format.CollapseSimpleStatement(fc.CollapseSimpleStatement),
		SortRequires:            fc.SortRequires,
	}
}

func (s *Server) analysisUnitForDocument(snap *workspace.Snapshot, docURI string) *analysis.Unit {
	if snap == nil {
		return nil
	}
	for _, u := range s.unitsForDocument(snap, docURI) {
		if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
			continue
		}
		if _, ok := u.OriginSources[docURI]; !ok {
			continue
		}
		if len(u.Assembled.Map.SegmentsForOrigin(docURI)) > 0 || u.RootURI == docURI {
			return u
		}
	}
	return nil
}

func formattingEligibleDocument(snap *workspace.Snapshot, docURI string) bool {
	if snap == nil {
		return false
	}
	if snap.MetaFiles[docURI] {
		return true
	}
	if u := snap.RootUnits[docURI]; u != nil && u.Kind != analysis.UnitUnsupported {
		return true
	}
	return len(snap.IncludedParents[docURI]) > 0
}

func unsupportedEditorDocument(snap *workspace.Snapshot, docURI string) bool {
	lower := strings.ToLower(docURI)
	if strings.HasSuffix(lower, ".p8.png") || strings.HasSuffix(lower, ".p8.rom") {
		return true
	}
	if snap != nil {
		if u := snap.RootUnits[docURI]; u != nil && u.Kind == analysis.UnitUnsupported {
			return true
		}
	}
	return false
}

func (s *Server) formatEdits(snap *workspace.Snapshot, docURI string, text []byte, res *format.Result) ([]protocol.TextEdit, error) {
	if res == nil || len(res.Edits) == 0 {
		return []protocol.TextEdit{}, nil
	}
	// Hypothetical budget check across every unit contributing docURI.
	for _, proj := range snap.HypotheticalCharCounts(docURI, res.NewText) {
		tokenExceeded := proj.BeforeTokens <= proj.TokenLimit && proj.AfterTokens > proj.TokenLimit
		charExceeded := proj.BeforeChars <= proj.Limit && proj.AfterChars > proj.Limit
		switch {
		case tokenExceeded && charExceeded:
			return nil, requestFailed(format.BudgetLimitsError(proj.AfterTokens, proj.TokenLimit, proj.AfterChars, proj.Limit))
		case tokenExceeded:
			return nil, requestFailed(format.TokenBudgetError(proj.AfterTokens, proj.TokenLimit))
		case charExceeded:
			return nil, requestFailed(format.BudgetError(proj.AfterChars, proj.Limit))
		}
	}
	codec := NewPositionCodec(text, s.encoding)
	out := make([]protocol.TextEdit, 0, len(res.Edits))
	for _, e := range res.Edits {
		out = append(out, protocol.TextEdit{
			Range:   codec.RangeForSpan(e.Span.Start, e.Span.End),
			NewText: e.NewText,
		})
	}
	return out, nil
}

func (s *Server) Formatting(ctx context.Context, params *protocol.DocumentFormattingParams) ([]protocol.TextEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return []protocol.TextEdit{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	if unsupportedEditorDocument(snap, docURI) || !formattingEligibleDocument(snap, docURI) {
		return []protocol.TextEdit{}, nil
	}
	text, ok := snap.OriginText(docURI)
	if !ok {
		return []protocol.TextEdit{}, nil
	}
	isCart := analysis.DocumentIsCart(docURI)
	cfg := snap.ConfigForURI(docURI)
	opts := formatterOptionsFor(cfg, params.Options.TabSize, params.Options.InsertSpaces)
	res, err := format.FormatDocument(text, isCart, opts)
	if err != nil {
		s.logError("formatting failed for %s: %v", docURI, err)
		return nil, requestFailed(err)
	}
	return s.formatEdits(snap, docURI, text, res)
}

func rangeStartOffset(codec *PositionCodec, pos protocol.Position) (int, bool) {
	line := int(pos.Line)
	if codec == nil || line < 0 || line >= codec.LineCount() {
		return 0, false
	}
	if off, ok := codec.PositionToOffset(pos); ok {
		return off, true
	}
	return codec.lines[line].contentEnd, true
}

func rangeEndOffset(codec *PositionCodec, pos protocol.Position) (int, bool) {
	if codec == nil {
		return 0, false
	}
	line := int(pos.Line)
	if line < 0 || line >= codec.LineCount() {
		return len(codec.text), true
	}
	if off, ok := codec.PositionToOffset(pos); ok {
		return off, true
	}
	return codec.lines[line].contentEnd, true
}

func formatEditNodeStart(text []byte, edit format.Edit) int {
	i := edit.Span.Start
	if i < 0 {
		i = 0
	}
	for i < edit.Span.End && i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return i
}

func splitLeadingFormatIndent(newText string) (string, string) {
	i := 0
	for i < len(newText) && (newText[i] == ' ' || newText[i] == '\t') {
		i++
	}
	return newText[:i], newText[i:]
}

func selectByteRangeFormatEdits(text []byte, startOff, endOff int, edits []format.Edit) ([]format.Edit, bool) {
	var out []format.Edit
	changed := false
	for _, e := range edits {
		if e.Span.Start < 0 || e.Span.End > len(text) || e.Span.End < e.Span.Start {
			continue
		}
		nodeStart := formatEditNodeStart(text, e)
		if nodeStart < startOff || e.Span.End > endOff {
			continue
		}
		if e.Span.Start < startOff {
			// The statement itself begins inside the selection; only its leading
			// whitespace on the line starts before the range. Preserve the bytes
			// outside the requested range and clip the edit start.
			prefix := string(text[e.Span.Start:startOff])
			indent, rest := splitLeadingFormatIndent(e.NewText)
			newText := rest
			if strings.HasPrefix(indent, prefix) {
				newText = indent[len(prefix):] + rest
			}
			if newText == string(text[startOff:e.Span.End]) {
				continue
			}
			out = append(out, format.Edit{
				Span:    source.Span{Start: startOff, End: e.Span.End},
				NewText: newText,
			})
			changed = true
			continue
		}
		if e.NewText == string(text[e.Span.Start:e.Span.End]) {
			continue
		}
		out = append(out, e)
	}
	if len(out) != len(edits) {
		changed = true
	}
	return out, changed
}

func applyFormatEdits(text []byte, edits []format.Edit) []byte {
	var buf bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.Span.Start < pos || e.Span.Start > e.Span.End || e.Span.End > len(text) {
			continue
		}
		buf.Write(text[pos:e.Span.Start])
		buf.WriteString(e.NewText)
		pos = e.Span.End
	}
	buf.Write(text[pos:])
	return buf.Bytes()
}

func (s *Server) RangeFormatting(ctx context.Context, params *protocol.DocumentRangeFormattingParams) ([]protocol.TextEdit, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return []protocol.TextEdit{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	if unsupportedEditorDocument(snap, docURI) || !formattingEligibleDocument(snap, docURI) {
		return []protocol.TextEdit{}, nil
	}
	text, ok := snap.OriginText(docURI)
	if !ok {
		return []protocol.TextEdit{}, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	startOff, ok := rangeStartOffset(codec, params.Range.Start)
	if !ok {
		return []protocol.TextEdit{}, nil
	}
	endOff, ok := rangeEndOffset(codec, params.Range.End)
	if !ok {
		return []protocol.TextEdit{}, nil
	}
	if endOff < startOff {
		startOff, endOff = endOff, startOff
	}
	if startOff == endOff || len(bytes.TrimSpace(text[startOff:endOff])) == 0 {
		return []protocol.TextEdit{}, nil
	}
	isCart := analysis.DocumentIsCart(docURI)
	cfg := snap.ConfigForURI(docURI)
	opts := formatterOptionsFor(cfg, params.Options.TabSize, params.Options.InsertSpaces)
	res, err := format.FormatRange(text, isCart, opts, startOff, endOff)
	if err != nil {
		s.logError("range formatting failed for %s: %v", docURI, err)
		return nil, requestFailed(err)
	}
	selected, changed := selectByteRangeFormatEdits(text, startOff, endOff, res.Edits)
	if len(selected) == 0 {
		return []protocol.TextEdit{}, nil
	}
	if changed {
		res = &format.Result{Edits: selected, NewText: applyFormatEdits(text, selected)}
	}
	return s.formatEdits(snap, docURI, text, res)
}

func semanticTokenTypeIndex(typ string) (uint32, bool) {
	for i, name := range analysis.SemanticTokenTypes {
		if name == typ {
			return uint32(i), true
		}
	}
	return 0, false
}

func semanticModifierMask(mods []string) uint32 {
	var mask uint32
	for _, m := range mods {
		for i, name := range analysis.SemanticTokenModifiers {
			if name == m {
				mask |= 1 << i
				break
			}
		}
	}
	return mask
}

func encodeSemanticTokens(tokens []analysis.SemanticToken, codec *PositionCodec) []uint32 {
	data := make([]uint32, 0, len(tokens)*5)
	var prevLine, prevChar uint32
	for _, tok := range tokens {
		typeIdx, ok := semanticTokenTypeIndex(tok.Type)
		if !ok {
			continue
		}
		start := codec.OffsetToPosition(tok.Span.Start)
		end := codec.OffsetToPosition(tok.Span.End)
		if end.Line != start.Line || end.Character <= start.Character {
			continue
		}
		length := end.Character - start.Character
		deltaLine := start.Line - prevLine
		var deltaStart uint32
		if deltaLine == 0 {
			if start.Character < prevChar {
				continue
			}
			deltaStart = start.Character - prevChar
		} else {
			deltaStart = start.Character
		}
		data = append(data, deltaLine, deltaStart, length, typeIdx, semanticModifierMask(tok.Modifiers))
		prevLine = start.Line
		prevChar = start.Character
	}
	return data
}

func positionLess(a, b protocol.Position) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Character < b.Character
}

func (s *Server) SemanticTokensFull(ctx context.Context, params *protocol.SemanticTokensParams) (*protocol.SemanticTokens, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return &protocol.SemanticTokens{Data: []uint32{}}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	u := s.analysisUnitForDocument(snap, docURI)
	if u == nil {
		return &protocol.SemanticTokens{Data: []uint32{}}, nil
	}
	text, _ := snap.OriginText(docURI)
	codec := NewPositionCodec(text, s.encoding)
	toks := u.SemanticTokensFor(docURI)
	return &protocol.SemanticTokens{Data: encodeSemanticTokens(toks, codec)}, nil
}

func (s *Server) SemanticTokensRange(ctx context.Context, params *protocol.SemanticTokensRangeParams) (*protocol.SemanticTokens, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return &protocol.SemanticTokens{Data: []uint32{}}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	u := s.analysisUnitForDocument(snap, docURI)
	if u == nil {
		return &protocol.SemanticTokens{Data: []uint32{}}, nil
	}
	text, _ := snap.OriginText(docURI)
	codec := NewPositionCodec(text, s.encoding)
	toks := u.SemanticTokensFor(docURI)
	filtered := make([]analysis.SemanticToken, 0, len(toks))
	for _, tok := range toks {
		start := codec.OffsetToPosition(tok.Span.Start)
		end := codec.OffsetToPosition(tok.Span.End)
		if positionLess(start, params.Range.Start) || positionLess(params.Range.End, end) {
			continue
		}
		filtered = append(filtered, tok)
	}
	return &protocol.SemanticTokens{Data: encodeSemanticTokens(filtered, codec)}, nil
}

func (s *Server) InlayHint(ctx context.Context, params *protocol.InlayHintParams) ([]protocol.InlayHint, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return []protocol.InlayHint{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	u := s.analysisUnitForDocument(snap, docURI)
	if u == nil {
		return []protocol.InlayHint{}, nil
	}
	text, ok := snap.OriginText(docURI)
	if !ok {
		return []protocol.InlayHint{}, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	cfg := snap.ConfigForURI(docURI).InlayHints
	hints := u.InlayHintsFor(docURI, cfg)
	out := make([]protocol.InlayHint, 0, len(hints))
	for _, h := range hints {
		pos := codec.OffsetToPosition(h.Offset)
		if positionLess(pos, params.Range.Start) || positionLess(params.Range.End, pos) {
			continue
		}
		ph := protocol.InlayHint{
			Position: pos,
			Label:    protocol.String(h.Label),
		}
		if h.Kind == "parameter" {
			ph.Kind = protocol.InlayHintKindParameter
		} else {
			ph.Kind = protocol.InlayHintKindType
		}
		left := h.PaddingLeft
		ph.PaddingLeft = &left
		if h.Kind == "parameter" {
			right := h.PaddingRight
			ph.PaddingRight = &right
		}
		out = append(out, ph)
	}
	return out, nil
}

func (s *Server) FoldingRanges(ctx context.Context, params *protocol.FoldingRangeParams) ([]protocol.FoldingRange, error) {
	if err := ctx.Err(); err != nil {
		return nil, requestCancelled()
	}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return []protocol.FoldingRange{}, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	u := s.analysisUnitForDocument(snap, docURI)
	if u == nil {
		return []protocol.FoldingRange{}, nil
	}
	ranges := u.FoldingRangesFor(docURI)
	out := make([]protocol.FoldingRange, 0, len(ranges))
	for _, r := range ranges {
		if r.EndLine <= r.StartLine || r.StartLine < 0 {
			continue
		}
		out = append(out, protocol.FoldingRange{
			StartLine: uint32(r.StartLine),
			EndLine:   uint32(r.EndLine),
			Kind:      protocol.FoldingRangeKind(r.Kind),
		})
	}
	return out, nil
}
