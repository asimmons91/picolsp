package analysis

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/p8scii"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func (u *Unit) typeInfoAtFlat(flatOff int) *types.TokenInfo {
	if u == nil || u.TypeInfo == nil || u.Tree == nil {
		return nil
	}
	if info := u.TypeInfo.TypeAt(flatOff); info != nil {
		return info
	}
	if tok := tokenContaining(u.Tree.Tokens, flatOff); tok != nil {
		if info := u.TypeInfo.TypeAt(tok.Span.Start); info != nil {
			return info
		}
	}
	return nil
}

func (u *Unit) flatTokenSpanAt(flatOff int) (source.Span, bool) {
	if u == nil || u.Tree == nil {
		return source.Span{}, false
	}
	if tok := tokenContaining(u.Tree.Tokens, flatOff); tok != nil {
		return tok.Span, true
	}
	return source.Span{}, false
}

func (u *Unit) originLabel(uri string, span source.Span, flat bool) string {
	if u == nil {
		return ""
	}
	if span.Start == 0 && span.End == 0 {
		return ""
	}
	if flat || uri == "" {
		if u.Assembled == nil || u.Assembled.Map == nil {
			return ""
		}
		mURI, mSpan, ok := u.Assembled.Map.MapSpan(span)
		if !ok || mURI == "" {
			return ""
		}
		uri, span = mURI, mSpan
	}
	raw := u.OriginSources[uri]
	if raw == nil && u.TypeEnv != nil {
		raw = u.TypeEnv.MetaSources[uri]
	}
	path := uri
	if p, ok := source.URIToPath(uri); ok && p != "" {
		path = filepath.ToSlash(p)
	}
	if raw != nil {
		line := source.NewLineIndex(raw).Line(span.Start) + 1
		return fmt.Sprintf("%s:%d", path, line)
	}
	return path
}

func kindLabel(kind string) string {
	switch kind {
	case "local":
		return "Local variable"
	case "parameter":
		return "Parameter"
	case "loop-variable":
		return "Loop variable"
	case "global":
		return "Global variable"
	case "function":
		return "Function"
	case "method":
		return "Method"
	case "field":
		return "Table field"
	case "callback":
		return "Callback"
	case "builtin":
		return "Built-in function"
	case "class":
		return "Class"
	case "alias":
		return "Type alias"
	case "enum":
		return "Enum"
	case "type-parameter":
		return "Type parameter"
	case "constant":
		return "Built-in constant"
	}
	return kind
}

// typedSignatureLabel formats a types.Signature with parameter and return
// types. Implicit self may be hidden for colon method signature help.
func typedSignatureLabel(name string, sig *types.Signature, hideImplicitSelf bool) string {
	if sig == nil {
		return name + "()"
	}
	var parts []string
	for i, p := range sig.Params {
		if p.ImplicitSelf && p.Name == "self" {
			if hideImplicitSelf {
				continue
			}
		}
		if hideImplicitSelf && i == 0 && p.Name == "self" && !p.ImplicitSelf {
			continue
		}
		if p.Vararg {
			if p.Type != nil && !p.Type.IsAnyLike() {
				parts = append(parts, "...: "+p.Type.String())
			} else {
				parts = append(parts, "...")
			}
			continue
		}
		label := p.Name
		if p.Optional {
			label += "?"
		}
		if p.Type != nil {
			if p.Type.IsAnyLike() && p.Type.Kind == types.KindUnknown {
				label += ": unknown"
			} else {
				label += ": " + p.Type.String()
			}
		}
		parts = append(parts, label)
	}
	out := name + "(" + strings.Join(parts, ", ") + ")"
	if len(sig.Returns) > 0 {
		var rets []string
		for _, r := range sig.Returns {
			rets = append(rets, r.String())
		}
		out += " → " + strings.Join(rets, ", ")
	}
	return out
}

func signatureListForInfo(info *types.TokenInfo) []*types.Signature {
	if info == nil {
		return nil
	}
	if len(info.Signatures) > 0 {
		return info.Signatures
	}
	if info.Signature != nil {
		return append([]*types.Signature{info.Signature}, info.Signature.Overloads...)
	}
	if info.Type != nil && info.Type.Kind == types.KindFunction && info.Type.Func != nil {
		return info.Type.Func.Sigs
	}
	return nil
}

func typedFunctionSnippets(info *types.TokenInfo) []string {
	sigs := signatureListForInfo(info)
	if len(sigs) == 0 {
		return nil
	}
	name := info.Name
	if name == "" {
		name = "function"
	}
	var out []string
	for _, sig := range sigs {
		out = append(out, "function "+typedSignatureLabel(name, sig, false))
	}
	return out
}

func (u *Unit) typeInfoHoverMarkdown(info *types.TokenInfo, docRenderer func(*luacats.DocBlock) string) string {
	if info == nil {
		return ""
	}
	if info.Kind == "constant" && info.GlobalDef != nil && info.GlobalDef.Layer == types.LayerCatalog {
		if g, ok := p8scii.LookupText(info.Name); ok {
			typ := info.Type
			if typ == nil {
				typ = types.Any()
			}
			var b strings.Builder
			b.WriteString("```lua\n")
			b.WriteString(fmt.Sprintf("(constant) %s: %s", info.Name, typ.String()))
			b.WriteString("\n```\n\n**" + kindLabel(info.Kind) + "**\n\n")
			b.WriteString(fmt.Sprintf("P8SCII glyph `%s` (%s), code `chr(%d)`.", g.Text, g.Name, g.Code))
			if g.Button != p8scii.NoButton {
				b.WriteString(fmt.Sprintf(" Button %d — see [PICO-8 manual](%s).", g.Button, p8scii.ButtonManualURL))
			} else if g.Constant != "" {
				b.WriteString(fmt.Sprintf(" Constant value `%s`.", g.Constant))
			}
			return strings.TrimSpace(b.String())
		}
	}
	if info.Builtin && info.CatalogEntry != "" {
		if e := catalog.Default().Lookup(info.CatalogEntry); e != nil {
			return catalog.Default().HoverMarkdown(e)
		}
	}
	var b strings.Builder
	sigs := signatureListForInfo(info)
	if len(sigs) > 0 {
		b.WriteString("```lua\n")
		for i, line := range typedFunctionSnippets(info) {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString(line)
		}
		b.WriteString("\n```\n\n")
	} else {
		typ := info.Type
		if typ == nil {
			typ = types.Any()
		}
		b.WriteString("```lua\n")
		b.WriteString(fmt.Sprintf("(%s) %s: %s", info.Kind, info.Name, typ.String()))
		b.WriteString("\n```\n\n")
	}
	b.WriteString("**" + kindLabel(info.Kind) + "**")
	if loc := u.originLabel(info.DeclURI, info.DeclSpan, info.DeclURI == ""); loc != "" {
		b.WriteString(" — defined at `" + loc + "`")
	}
	if info.Deprecated {
		b.WriteString("\n\n**Deprecated.**")
		if strings.TrimSpace(info.DeprecatedText) != "" {
			b.WriteString(" " + strings.TrimSpace(info.DeprecatedText))
		}
	}
	if len(sigs) > 0 {
		for _, sig := range sigs {
			if strings.TrimSpace(sig.Doc) != "" {
				b.WriteString("\n\n" + strings.TrimSpace(sig.Doc))
				break
			}
		}
	}
	if info.Doc != nil && docRenderer != nil {
		if doc := docRenderer(info.Doc); doc != "" {
			b.WriteString("\n\n")
			b.WriteString(doc)
		}
	} else if strings.TrimSpace(info.DocSummary) != "" {
		b.WriteString("\n\n" + strings.TrimSpace(info.DocSummary))
	}
	return strings.TrimSpace(b.String())
}

func (u *Unit) typeDeclMarkdown(env *types.Env, name string) string {
	if env == nil || name == "" {
		return ""
	}
	if cd, ok := env.Classes[name]; ok {
		var b strings.Builder
		b.WriteString("```lua\n---@class " + cd.Name)
		if cd.ParentName != "" {
			b.WriteString(" : " + cd.ParentName)
		}
		b.WriteString("\n```\n\n**Class**")
		if loc := u.originLabel(cd.OriginURI, cd.Origin, cd.OriginURI == "" && (cd.Origin.Start != 0 || cd.Origin.End != 0)); loc != "" {
			b.WriteString(" — defined at `" + loc + "`")
		}
		if strings.TrimSpace(cd.Doc) != "" {
			b.WriteString("\n\n" + strings.TrimSpace(cd.Doc))
		}
		fields := orderedFieldsForHover(cd.Fields, cd.FieldOrder)
		if len(fields) > 0 {
			var lines []string
			for _, name := range fields {
				f := cd.Fields[name]
				if f == nil {
					continue
				}
				opt := ""
				if f.Optional {
					opt = "?"
				}
				line := fmt.Sprintf("- `%s%s: %s`", name, opt, f.Type.String())
				if strings.TrimSpace(f.Doc) != "" {
					line += ": " + strings.TrimSpace(f.Doc)
				}
				lines = append(lines, line)
			}
			b.WriteString("\n\n**Fields**\n" + strings.Join(lines, "\n"))
		}
		return strings.TrimSpace(b.String())
	}
	if ad, ok := env.Aliases[name]; ok {
		var b strings.Builder
		target := "any"
		if ad.Target != nil {
			target = ad.Target.String()
		}
		b.WriteString("```lua\n---@alias " + ad.Name + " " + target + "\n```\n\n**Type alias**")
		if loc := u.originLabel(ad.OriginURI, ad.Origin, ad.OriginURI == "" && (ad.Origin.Start != 0 || ad.Origin.End != 0)); loc != "" {
			b.WriteString(" — defined at `" + loc + "`")
		}
		if strings.TrimSpace(ad.Doc) != "" {
			b.WriteString("\n\n" + strings.TrimSpace(ad.Doc))
		}
		return b.String()
	}
	if ed, ok := env.Enums[name]; ok {
		var b strings.Builder
		b.WriteString("```lua\n---@enum " + ed.Name + "\n```\n\n**Enum**")
		if loc := u.originLabel(ed.OriginURI, ed.Origin, ed.OriginURI == "" && (ed.Origin.Start != 0 || ed.Origin.End != 0)); loc != "" {
			b.WriteString(" — defined at `" + loc + "`")
		}
		if strings.TrimSpace(ed.Doc) != "" {
			b.WriteString("\n\n" + strings.TrimSpace(ed.Doc))
		}
		names := append([]string(nil), ed.ValueOrder...)
		if len(names) == 0 {
			for k := range ed.Values {
				names = append(names, k)
			}
			sort.Strings(names)
		}
		if len(names) > 0 {
			b.WriteString("\n\n**Members**\n")
			for _, n := range names {
				v := ed.Values[n]
				vt := "any"
				if v != nil {
					vt = v.String()
				}
				b.WriteString(fmt.Sprintf("- `%s = %s`\n", n, vt))
			}
			return strings.TrimSpace(b.String())
		}
		return b.String()
	}
	return ""
}

func orderedFieldsForHover(fields map[string]*types.Field, order []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range order {
		if _, ok := fields[n]; ok && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	var rest []string
	for n := range fields {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func (u *Unit) metaGlobalCompletionItem(g *types.GlobalDef, group int, replaceURI string, replaceSpan source.Span) CompletionItem {
	kind := "function"
	if g.Kind == "callback" {
		kind = "function"
	} else if g.Kind == "variable" || g.Kind == "constant" {
		kind = "variable"
	}
	detail := ""
	if g.Type != nil {
		if g.Type.Kind == types.KindFunction && g.Type.Func != nil && len(g.Type.Func.Sigs) > 0 {
			detail = typedSignatureLabel(g.Name, g.Type.Func.Sigs[0], false)
		} else {
			detail = g.Type.String()
		}
	}
	var docs []string
	if g.Doc != nil && strings.TrimSpace(g.Doc.Summary()) != "" {
		docs = append(docs, strings.TrimSpace(g.Doc.Summary()))
	}
	if loc := u.originLabel(g.OriginURI, g.Origin, g.OriginURI == ""); loc != "" {
		docs = append(docs, "Defined at `"+loc+"`")
	}
	if g.Deprecated {
		note := "**Deprecated.**"
		if strings.TrimSpace(g.DeprecatedText) != "" {
			note += " " + strings.TrimSpace(g.DeprecatedText)
		}
		docs = append([]string{note}, docs...)
	}
	return CompletionItem{
		Label: g.Name, Kind: kind, Detail: detail, Documentation: strings.Join(docs, "\n\n"),
		SortText:   fmt.Sprintf("%d:%s:%s", group, strings.ToLower(g.Name), g.Name),
		FilterText: g.Name, InsertText: g.Name, InsertTextFormat: "plaintext",
		Deprecated: g.Deprecated, ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
	}
}

func (u *Unit) typedMemberCompletionItem(m types.Member, prefix, replaceURI string, replaceSpan source.Span, group int) CompletionItem {
	kind := "field"
	if m.Method {
		kind = "method"
	} else if m.Type != nil && m.Type.Kind == types.KindFunction {
		kind = "function"
	}
	detail := kind
	if m.Type != nil {
		if len(m.Signatures) > 0 {
			detail = kind + ": " + typedSignatureLabel(m.Name, m.Signatures[0], m.Method)
		} else if m.Type.Kind == types.KindFunction && m.Type.Func != nil && len(m.Type.Func.Sigs) > 0 {
			detail = kind + ": " + typedSignatureLabel(m.Name, m.Type.Func.Sigs[0], m.Method)
		} else {
			detail = kind + ": " + m.Type.String()
		}
	}
	var docs []string
	if strings.TrimSpace(m.Doc) != "" {
		docs = append(docs, strings.TrimSpace(m.Doc))
	}
	if loc := u.originLabel(m.OriginURI, m.Origin, m.OriginURI == "" && (m.Origin.Start != 0 || m.Origin.End != 0)); loc != "" {
		docs = append(docs, "Defined at `"+loc+"`")
	}
	if m.Deprecated {
		note := "**Deprecated.**"
		if strings.TrimSpace(m.DeprecatedText) != "" {
			note += " " + strings.TrimSpace(m.DeprecatedText)
		}
		docs = append([]string{note}, docs...)
	}
	return CompletionItem{
		Label: m.Name, Kind: kind, Detail: detail, Documentation: strings.Join(docs, "\n\n"),
		SortText:   fmt.Sprintf("%d:%s:%s", group, strings.ToLower(m.Name), m.Name),
		FilterText: m.Name, InsertText: m.Name, InsertTextFormat: "plaintext",
		Deprecated: m.Deprecated, ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
	}
}

func (u *Unit) typeAwareCompletionDetail(bind *Binding, offset int, existing string) string {
	if u == nil || bind == nil || u.TypeInfo == nil {
		return existing
	}
	start := bind.NameSpan.Start
	info := u.typeInfoAtFlat(start)
	if info == nil {
		if t := u.TypeInfo.BindingType(start); t != nil {
			if existing == "" || existing == t.String() {
				return t.String()
			}
			return existing + " — " + t.String()
		}
		return existing
	}
	if sigs := signatureListForInfo(info); len(sigs) > 0 {
		label := typedSignatureLabel(bind.Name, sigs[0], bind.IsMethod)
		if existing == "" {
			return label
		}
		return existing + " — " + label
	}
	if info.Type != nil {
		if existing == "" || existing == info.Type.String() {
			return info.Type.String()
		}
		if bind.IsFunction || info.Kind == "function" || info.Kind == "method" {
			label := typedSignatureLabel(bind.Name, &types.Signature{Returns: []*types.Type{info.Type}}, bind.IsMethod)
			_ = label
		}
		return existing + " — " + info.Type.String()
	}
	return existing
}

func (u *Unit) metaSignatureHelp(info *types.TokenInfo, hideSelf bool, activeParam, argCount int, openParenStart int) *SignatureHelpResult {
	sigs := signatureListForInfo(info)
	if len(sigs) == 0 {
		return nil
	}
	name := info.Name
	if name == "" {
		name = "function"
	}
	activeSig := 0
	resolved := u.TypeInfo.ResolvedCallAt(openParenStart)
	if resolved != nil {
		for i, s := range sigs {
			if s == resolved {
				activeSig = i
				break
			}
		}
	} else {
		for i, s := range sigs {
			if typesSignatureArityMatchesHidden(s, argCount, hideSelf) {
				activeSig = i
				break
			}
		}
	}
	res := &SignatureHelpResult{ActiveSignature: activeSig}
	for _, sig := range sigs {
		label := typedSignatureLabel(name, sig, hideSelf)
		infoOut := SignatureInfo{Label: label}
		var docs []string
		if strings.TrimSpace(sig.Doc) != "" {
			docs = append(docs, strings.TrimSpace(sig.Doc))
		}
		if sig.Deprecated {
			note := "**Deprecated.**"
			if strings.TrimSpace(sig.DeprecatedText) != "" {
				note += " " + strings.TrimSpace(sig.DeprecatedText)
			}
			docs = append(docs, note)
		}
		if len(sig.Returns) > 0 {
			rets := make([]string, 0, len(sig.Returns))
			for _, r := range sig.Returns {
				rets = append(rets, r.String())
			}
			docs = append(docs, "Returns: `"+strings.Join(rets, ", ")+"`")
		}
		infoOut.Documentation = strings.Join(docs, "\n\n")
		for i, p := range sig.Params {
			if hideSelf && (p.ImplicitSelf || (i == 0 && p.Name == "self")) {
				continue
			}
			labelPart := p.Name
			if p.Vararg {
				labelPart = "..."
			} else if p.Optional {
				labelPart += "?"
			}
			if p.Type != nil && !p.Vararg {
				labelPart += ": " + p.Type.String()
			} else if p.Type != nil && p.Vararg && !p.Type.IsAnyLike() {
				labelPart += ": " + p.Type.String()
			}
			infoOut.Parameters = append(infoOut.Parameters, SignatureParam{
				Label: labelPart, Documentation: p.Description,
			})
		}
		res.Signatures = append(res.Signatures, infoOut)
	}
	clamped := activeParam
	paramCount := len(res.Signatures[activeSig].Parameters)
	if paramCount == 0 {
		clamped = 0
	} else if clamped >= paramCount {
		clamped = paramCount - 1
	}
	res.ActiveParameter = clamped
	return res
}

func typesSignatureArityMatches(sig *types.Signature, argCount int) bool {
	if sig == nil {
		return false
	}
	minArgs := 0
	hasVararg := false
	for _, p := range sig.Params {
		if p.ImplicitSelf {
			// Caller counts explicit args for user/method help; account for
			// implicit self separately only when not hidden is complex, so
			// ignore implicit self in arity matching (handled by hideSelf).
			continue
		}
		if p.Vararg {
			hasVararg = true
			continue
		}
		if p.Optional {
			continue
		}
		minArgs++
	}
	if argCount < minArgs {
		return false
	}
	if hasVararg {
		return true
	}
	return argCount <= len(sig.Params)
}

// metaKeywordOrSnippet helpers are in symbol_query.go.
var _ = lexer.TokenIdentifier

func (idx *SymbolIndex) userSignatureHelpAtToken(tokens []lexer.Token, tokIdx int, activeParam, argCount, openParenStart int) *SignatureHelpResult {
	if idx == nil || idx.Unit == nil || idx.Unit.TypeInfo == nil || tokIdx < 0 || tokIdx >= len(tokens) {
		return nil
	}
	tok := tokens[tokIdx]
	if tok.Kind != lexer.TokenIdentifier {
		return nil
	}
	// Determine whether this is a colon method call.
	hideSelf := false
	before := prevSigTokenIdx(tokens, tok.Span.Start)
	if before >= 0 && tokens[before].Kind == lexer.TokenOperator && tokens[before].Text == ":" &&
		tokensJoinedByTrivia(tokens, before, tokIdx) {
		hideSelf = true
	}
	if isFunctionDeclarationNameToken(tokens, tokIdx) {
		return nil
	}
	info := idx.Unit.TypeInfo.TypeAt(tok.Span.Start)
	if info == nil {
		return nil
	}
	sigs := signatureListForInfo(info)
	if len(sigs) == 0 {
		return nil
	}
	res := idx.Unit.metaSignatureHelp(info, hideSelf, activeParam, argCount, openParenStart)
	if res == nil {
		return nil
	}
	// Prefer the type checker's resolved overload signature when available.
	if openParenStart >= 0 {
		if resolved := idx.Unit.TypeInfo.ResolvedCallAt(openParenStart); resolved != nil {
			for i, sig := range sigs {
				if sig == resolved {
					res.ActiveSignature = i
					break
				}
			}
		}
	}
	// Clamp active parameter again using the selected signature.
	if res.ActiveSignature >= 0 && res.ActiveSignature < len(res.Signatures) {
		pc := len(res.Signatures[res.ActiveSignature].Parameters)
		if pc == 0 {
			res.ActiveParameter = 0
		} else if res.ActiveParameter >= pc {
			res.ActiveParameter = pc - 1
		}
	}
	return res
}

func (idx *SymbolIndex) receiverHasExplicitAny(tokens []lexer.Token, triggerPos int) bool {
	if idx == nil || idx.Unit == nil || idx.Unit.Tree == nil {
		return false
	}
	lastIdx := prevSigTokenIdx(tokens, triggerPos)
	if lastIdx < 0 {
		return false
	}
	baseIdx, _, keys, ok := parseChainEndingAt(tokens, lastIdx)
	if !ok || baseIdx < 0 || baseIdx >= len(tokens) {
		return false
	}
	baseTok := tokens[baseIdx]
	if baseTok.Kind != lexer.TokenIdentifier {
		return false
	}
	scope := idx.scopeAtOffset(baseTok.Span.Start)
	var bind *Binding
	if scope != nil {
		bind = idx.resolveLocalAt(scope, baseTok.Text, baseTok.Span.Start)
	}
	if bind == nil {
		bind = idx.Globals[baseTok.Text]
	}
	if bind != nil {
		annot := strings.TrimSpace(bind.TypeAnnotation)
		if annot != "" && (strings.Contains(annot, "any") || strings.Contains(annot, "unknown")) {
			return true
		}
	}
	if idx.Unit.TypeInfo != nil {
		if info := idx.Unit.TypeInfo.TypeAt(baseTok.Span.Start); info != nil && info.Type != nil && info.Type.IsAnyLike() {
			return true
		}
	}
	if len(keys) == 0 && idx.Unit.TypeEnv != nil {
		if gd := idx.Unit.TypeEnv.LookupUserGlobal(baseTok.Text); gd != nil && gd.Type != nil && gd.Type.IsAnyLike() {
			return true
		}
	}
	return false
}

func (idx *SymbolIndex) typedReceiverTypeBefore(tokens []lexer.Token, receiverEnd int) *types.Type {
	if idx == nil || idx.Unit == nil || idx.Unit.TypeInfo == nil || idx.Unit.Tree == nil {
		return nil
	}
	tokIdx := prevSigTokenIdx(tokens, receiverEnd)
	if tokIdx < 0 {
		return nil
	}
	tok := tokens[tokIdx]
	if tok.Kind == lexer.TokenString || tok.Kind == lexer.TokenLongString {
		return types.String()
	}
	if tok.Kind == lexer.TokenOperator && tok.Text == ")" {
		openIdx := matchOpenParen(tokens, tokIdx)
		if openIdx < 0 || isCallParen(tokens, openIdx) {
			return nil
		}
		inner := sigTokenIndices(tokens, openIdx+1, tokIdx)
		if len(inner) == 0 {
			return nil
		}
		if len(inner) == 1 {
			return idx.typedReceiverTypeBefore(tokens, tokens[inner[0]].Span.End)
		}
		baseIdx, startIdx, keys, ok := parseChainEndingAt(tokens, inner[len(inner)-1])
		if !ok || startIdx != inner[0] {
			return nil
		}
		return idx.typedChainType(tokens, baseIdx, keys, tokens[tokIdx].Span.Start)
	}
	baseIdx, _, keys, ok := parseChainEndingAt(tokens, tokIdx)
	if !ok {
		return nil
	}
	return idx.typedChainType(tokens, baseIdx, keys, tok.Span.Start)
}

func (idx *SymbolIndex) typedChainType(tokens []lexer.Token, baseIdx int, keys []string, atOffset int) *types.Type {
	if baseIdx < 0 || baseIdx >= len(tokens) || tokens[baseIdx].Kind != lexer.TokenIdentifier {
		return nil
	}
	tok := tokens[baseIdx]
	typ := idx.typeOfIdentifierToken(tok)
	if typ == nil {
		return nil
	}
	for _, key := range keys {
		mem, st := types.LookupMember(typ, key)
		if st == types.LookupFound || st == types.LookupUnknown {
			typ = mem.Type
			if typ == nil {
				return nil
			}
			continue
		}
		return nil
	}
	_ = atOffset
	return typ
}

func (idx *SymbolIndex) typeOfIdentifierToken(tok lexer.Token) *types.Type {
	ti := idx.Unit.TypeInfo
	if ti == nil {
		return nil
	}
	if info := ti.TypeAt(tok.Span.Start); info != nil && info.Type != nil {
		return info.Type
	}
	// Token may be a declaration or earlier reference; consult binding maps.
	if idx.Unit.Symbols != nil {
		scope := idx.scopeAtOffset(tok.Span.Start)
		if bind := idx.resolveLocalAt(scope, tok.Text, tok.Span.Start); bind != nil {
			if t := ti.BindingType(bind.NameSpan.Start); t != nil {
				return t
			}
			if info := ti.TypeAt(bind.NameSpan.Start); info != nil {
				return info.Type
			}
		}
		if bind, ok := idx.Globals[tok.Text]; ok {
			if t := ti.BindingType(bind.NameSpan.Start); t != nil {
				return t
			}
			if t := ti.GlobalType(tok.Text); t != nil && t.Kind != types.KindUnknown {
				return t
			}
		}
	}
	if idx.Unit.TypeEnv != nil {
		if gd := idx.Unit.TypeEnv.LookupGlobal(tok.Text); gd != nil {
			return gd.Type
		}
	}
	return nil
}

func receiverIsOpenInferredTable(t *types.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == types.KindTable && t.Shape != nil && t.Shape.Open && t.Shape.Class == nil && t.Meta == nil {
		return true
	}
	if t.Kind == types.KindUnion {
		hasTable := false
		for _, m := range t.Members {
			if m.Kind == types.KindNil {
				continue
			}
			if m.Kind == types.KindTable && m.Shape != nil && m.Shape.Open && m.Shape.Class == nil && m.Meta == nil {
				hasTable = true
			} else {
				return false
			}
		}
		return hasTable
	}
	return false
}

func typesSignatureArityMatchesHidden(sig *types.Signature, argCount int, hideSelf bool) bool {
	if sig == nil {
		return false
	}
	minArgs := 0
	hasVararg := false
	params := 0
	for i, p := range sig.Params {
		if p.ImplicitSelf {
			continue
		}
		if hideSelf && i == 0 && p.Name == "self" && !p.ImplicitSelf {
			continue
		}
		params++
		if p.Vararg {
			hasVararg = true
			continue
		}
		if p.Optional {
			continue
		}
		minArgs++
	}
	if argCount < minArgs {
		return false
	}
	if hasVararg {
		return true
	}
	return argCount <= params
}
