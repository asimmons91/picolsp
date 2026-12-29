package lsp

import (
	"context"
	"sort"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func (s *Server) unitsForDocument(snap *workspace.Snapshot, docURI string) []*analysis.Unit {
	if snap == nil {
		return nil
	}
	root, parents := snap.UnitsForDocument(docURI)
	var out []*analysis.Unit
	seen := map[*analysis.Unit]bool{}
	add := func(u *analysis.Unit) {
		if u == nil || u.Kind == analysis.UnitUnsupported || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	add(root)
	sortedParents := append([]*analysis.Unit(nil), parents...)
	sort.SliceStable(sortedParents, func(i, j int) bool { return sortedParents[i].RootURI < sortedParents[j].RootURI })
	for _, p := range sortedParents {
		add(p)
	}
	return out
}

func (s *Server) codecForURI(snap *workspace.Snapshot, docURI string, units []*analysis.Unit) *PositionCodec {
	if text, ok := snap.OriginText(docURI); ok {
		return NewPositionCodec(text, s.encoding)
	}
	for _, u := range units {
		if u != nil {
			if data, ok := u.OriginSources[docURI]; ok {
				return NewPositionCodec(data, s.encoding)
			}
		}
	}
	return NewPositionCodec(nil, s.encoding)
}

func (s *Server) Completion(ctx context.Context, params *protocol.CompletionParams) (protocol.CompletionResult, error) {
	empty := &protocol.CompletionList{IsIncomplete: false, Items: []protocol.CompletionItem{}}
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return empty, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	text, ok := snap.OriginText(docURI)
	if !ok {
		return empty, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	offset, ok := codec.PositionToOffset(params.Position)
	if !ok {
		return empty, nil
	}
	triggeredByAt := params.Context.TriggerKind == protocol.CompletionTriggerKindTriggerCharacter &&
		params.Context.TriggerCharacter != nil && *params.Context.TriggerCharacter == "@"
	units := s.unitsForDocument(snap, docURI)
	var merged []analysis.CompletionItem
	seen := map[string]bool{}
	isIncomplete := false
	for _, u := range units {
		res := u.CompleteAt(docURI, offset)
		if res == nil {
			continue
		}
		if triggeredByAt && !res.Annotation {
			continue
		}
		if res.IsIncomplete {
			isIncomplete = true
		}
		for _, item := range res.Items {
			key := item.Label + "\x00" + item.Kind + "\x00" + item.SortText + "\x00" + item.Detail
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if a.SortText != b.SortText {
			return a.SortText < b.SortText
		}
		if a.Label != b.Label {
			return a.Label < b.Label
		}
		return a.Kind < b.Kind
	})
	codecs := map[string]*PositionCodec{docURI: codec}
	getCodec := func(uriStr string) *PositionCodec {
		if c, ok := codecs[uriStr]; ok {
			return c
		}
		c := s.codecForURI(snap, uriStr, units)
		codecs[uriStr] = c
		return c
	}
	items := make([]protocol.CompletionItem, 0, len(merged))
	for _, item := range merged {
		uriStr := item.ReplaceURI
		if uriStr == "" {
			uriStr = docURI
		}
		itemCodec := getCodec(uriStr)
		rng := itemCodec.RangeForSpan(item.ReplaceSpan.Start, item.ReplaceSpan.End)
		items = append(items, protocolCompletionItem(item, rng))
	}
	return &protocol.CompletionList{IsIncomplete: isIncomplete, Items: items}, nil
}

func protocolCompletionItem(item analysis.CompletionItem, rng protocol.Range) protocol.CompletionItem {
	pi := protocol.CompletionItem{
		Label: item.Label,
		Kind:  completionItemKind(item.Kind),
		TextEdit: &protocol.TextEdit{
			Range: rng, NewText: item.InsertText,
		},
		InsertTextFormat: protocol.InsertTextFormatPlainText,
	}
	if item.InsertTextFormat == "snippet" {
		pi.InsertTextFormat = protocol.InsertTextFormatSnippet
	}
	if item.Detail != "" {
		pi.Detail = protocol.NewOptional(item.Detail)
	}
	if item.Documentation != "" {
		pi.Documentation = &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: item.Documentation}
	}
	if item.SortText != "" {
		pi.SortText = protocol.NewOptional(item.SortText)
	}
	if item.FilterText != "" {
		pi.FilterText = protocol.NewOptional(item.FilterText)
	}
	if item.InsertText != "" {
		pi.InsertText = protocol.NewOptional(item.InsertText)
	}
	if item.Deprecated {
		pi.Deprecated = protocol.NewOptional(true)
		pi.Tags = []protocol.CompletionItemTag{protocol.CompletionItemTagDeprecated}
	}
	return pi
}

func completionItemKind(kind string) protocol.CompletionItemKind {
	switch kind {
	case "function":
		return protocol.CompletionItemKindFunction
	case "method":
		return protocol.CompletionItemKindMethod
	case "variable":
		return protocol.CompletionItemKindVariable
	case "field":
		return protocol.CompletionItemKindField
	case "keyword":
		return protocol.CompletionItemKindKeyword
	case "snippet":
		return protocol.CompletionItemKindSnippet
	case "class":
		return protocol.CompletionItemKindClass
	case "enum":
		return protocol.CompletionItemKindEnum
	case "type-parameter":
		return protocol.CompletionItemKindTypeParameter
	case "constant":
		return protocol.CompletionItemKindConstant
	default:
		return protocol.CompletionItemKindText
	}
}

func (s *Server) SignatureHelp(ctx context.Context, params *protocol.SignatureHelpParams) (*protocol.SignatureHelp, error) {
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	text, ok := snap.OriginText(docURI)
	if !ok {
		return nil, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	offset, ok := codec.PositionToOffset(params.Position)
	if !ok {
		return nil, nil
	}
	for _, u := range s.unitsForDocument(snap, docURI) {
		res := u.SignatureHelpAt(docURI, offset)
		if res == nil || len(res.Signatures) == 0 {
			continue
		}
		out := &protocol.SignatureHelp{
			ActiveSignature: new(uint32),
			ActiveParameter: protocol.NewNullable(uint32(res.ActiveParameter)),
		}
		*out.ActiveSignature = uint32(res.ActiveSignature)
		for i, sig := range res.Signatures {
			si := protocol.SignatureInformation{Label: sig.Label}
			if sig.Documentation != "" {
				si.Documentation = &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: sig.Documentation}
			}
			for _, p := range sig.Parameters {
				pi := protocol.ParameterInformation{Label: protocol.String(p.Label)}
				if p.Documentation != "" {
					pi.Documentation = &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: p.Documentation}
				}
				si.Parameters = append(si.Parameters, pi)
			}
			if i == res.ActiveSignature {
				si.ActiveParameter = protocol.NewNullable(uint32(res.ActiveParameter))
			}
			out.Signatures = append(out.Signatures, si)
		}
		return out, nil
	}
	return nil, nil
}

func (s *Server) Definition(ctx context.Context, params *protocol.DefinitionParams) (protocol.DefinitionResult, error) {
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	text, ok := snap.OriginText(docURI)
	if !ok {
		return nil, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	offset, ok := codec.PositionToOffset(params.Position)
	if !ok {
		return nil, nil
	}
	units := s.unitsForDocument(snap, docURI)
	var all []analysis.SourceLocation
	for _, u := range units {
		all = append(all, u.DefinitionsAt(docURI, offset)...)
	}
	// Deduplicate and sort deterministically.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].URI != all[j].URI {
			return all[i].URI < all[j].URI
		}
		if all[i].Span.Start != all[j].Span.Start {
			return all[i].Span.Start < all[j].Span.Start
		}
		return all[i].Span.End < all[j].Span.End
	})
	var dedup []analysis.SourceLocation
	for _, loc := range all {
		if len(dedup) > 0 && dedup[len(dedup)-1] == loc {
			continue
		}
		dedup = append(dedup, loc)
	}
	if len(dedup) == 0 {
		return nil, nil
	}
	codecs := map[string]*PositionCodec{docURI: codec}
	getCodec := func(uriStr string) *PositionCodec {
		if c, ok := codecs[uriStr]; ok {
			return c
		}
		c := s.codecForURI(snap, uriStr, units)
		codecs[uriStr] = c
		return c
	}
	out := make(protocol.LocationSlice, 0, len(dedup))
	for _, loc := range dedup {
		c := getCodec(loc.URI)
		out = append(out, protocol.Location{
			URI:   uri.URI(loc.URI),
			Range: c.RangeForSpan(loc.Span.Start, loc.Span.End),
		})
	}
	return out, nil
}

func (s *Server) DocumentSymbol(ctx context.Context, params *protocol.DocumentSymbolParams) (protocol.DocumentSymbolResult, error) {
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	units := s.unitsForDocument(snap, docURI)
	var syms []analysis.DocumentSymbol
	for _, u := range units {
		if res := u.DocumentSymbolsFor(docURI); len(res) > 0 {
			syms = res
			break
		}
	}
	if len(syms) == 0 {
		return nil, nil
	}
	codecs := map[string]*PositionCodec{}
	getCodec := func(uriStr string) *PositionCodec {
		if c, ok := codecs[uriStr]; ok {
			return c
		}
		c := s.codecForURI(snap, uriStr, units)
		codecs[uriStr] = c
		return c
	}
	var convert func([]analysis.DocumentSymbol) protocol.DocumentSymbolSlice
	convert = func(in []analysis.DocumentSymbol) protocol.DocumentSymbolSlice {
		out := make(protocol.DocumentSymbolSlice, 0, len(in))
		for _, ds := range in {
			c := getCodec(ds.URI)
			ps := protocol.DocumentSymbol{
				Name:           ds.Name,
				Kind:           symbolKind(ds.Kind),
				Range:          c.RangeForSpan(ds.Range.Start, ds.Range.End),
				SelectionRange: c.RangeForSpan(ds.SelectionRange.Start, ds.SelectionRange.End),
			}
			if ds.Detail != "" {
				detail := ds.Detail
				ps.Detail = &detail
			}
			if len(ds.Children) > 0 {
				ps.Children = convert(ds.Children)
			}
			out = append(out, ps)
		}
		return out
	}
	return convert(syms), nil
}

func symbolKind(kind string) protocol.SymbolKind {
	switch kind {
	case "function":
		return protocol.SymbolKindFunction
	case "method":
		return protocol.SymbolKindMethod
	case "variable":
		return protocol.SymbolKindVariable
	case "field":
		return protocol.SymbolKindField
	case "class":
		return protocol.SymbolKindClass
	case "type":
		return protocol.SymbolKindTypeParameter
	case "enum":
		return protocol.SymbolKindEnum
	case "enum-member":
		return protocol.SymbolKindEnumMember
	case "namespace":
		return protocol.SymbolKindNamespace
	default:
		return protocol.SymbolKindVariable
	}
}

func (s *Server) symbolHover(snap *workspace.Snapshot, docURI string, offset int, units []*analysis.Unit) *analysis.HoverResult {
	for _, u := range units {
		if h := u.HoverAt(docURI, offset); h != nil && h.Markdown != "" {
			return h
		}
	}
	return nil
}

func (s *Server) hoverResultFor(snap *workspace.Snapshot, docURI string, codec *PositionCodec, h *analysis.HoverResult, units []*analysis.Unit) *protocol.Hover {
	out := &protocol.Hover{
		Contents: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: h.Markdown},
	}
	if h.HasRange && (h.URI == "" || h.URI == docURI) && h.Span.Start >= 0 && h.Span.End <= len(codec.text) {
		rng := codec.RangeForSpan(h.Span.Start, h.Span.End)
		out.Range = &rng
	}
	return out
}
