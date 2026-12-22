package analysis

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// InlayHint is one LSP-neutral inlay hint model in origin coordinates.
type InlayHint struct {
	URI          string
	Offset       int // origin byte offset (zero-width position)
	Label        string
	Kind         string // "type" or "parameter"
	PaddingLeft  bool
	PaddingRight bool
}

func collectErrorSpans(tree *parser.Tree) []source.Span {
	if tree == nil || tree.Root == nil {
		return nil
	}
	var out []source.Span
	for _, tok := range tree.Tokens {
		if tok.Invalid {
			out = append(out, tok.Span)
		}
	}
	tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		if n.Kind == parser.NodeError || n.Kind == parser.NodeMissingToken {
			out = append(out, n.Span)
		}
		return true
	})
	return out
}

func inErrorSpans(spans []source.Span, off int) bool {
	for _, sp := range spans {
		if sp.Start == sp.End {
			if sp.Start == off {
				return true
			}
			continue
		}
		if off >= sp.Start && off < sp.End {
			return true
		}
	}
	return false
}

func (u *Unit) hintOriginForFlatStart(uri string, flatStart int) (int, bool) {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return 0, false
	}
	seg := u.Assembled.Map.SegmentAt(flatStart)
	if seg == nil || seg.Kind == assembly.SegmentSynthetic || seg.OriginURI != uri {
		return 0, false
	}
	if flatStart < seg.FlatStart || flatStart > seg.FlatEnd {
		return 0, false
	}
	return seg.OriginStart + (flatStart - seg.FlatStart), true
}

func concreteHintType(t *types.Type) bool {
	if t == nil {
		return false
	}
	if t.IsAnyLike() || t.ContainsAnyLike() {
		return false
	}
	if t.Kind == types.KindInvalid || t.Kind == types.KindError || t.Kind == types.KindUnknown {
		return false
	}
	return true
}

func explicitDeclAnnotation(doc *types.DocInfo) bool {
	if doc == nil {
		return false
	}
	return doc.HasType || len(doc.Classes) > 0 || len(doc.Enums) > 0 || len(doc.Casts) > 0 || len(doc.Fields) > 0
}

func (u *Unit) collectTypeHints(uri string, cfg config.InlayHintsConfig, errSpans []source.Span) []InlayHint {
	if !cfg.Types || u == nil || u.Tree == nil || u.TypeInfo == nil {
		return nil
	}
	attached, _, docInfos, _ := types.ScanDocBlocks(u.Tree)
	var out []InlayHint
	addHint := func(tokIdx int, typ *types.Type) {
		if !concreteHintType(typ) {
			return
		}
		if tokIdx < 0 || tokIdx >= len(u.Tree.Tokens) {
			return
		}
		tok := u.Tree.Tokens[tokIdx]
		if tok.Kind != lexer.TokenIdentifier || inErrorSpans(errSpans, tok.Span.Start) {
			return
		}
		oURI, oSpan, ok := u.exactFlatOrigin(tok.Span)
		if !ok || oURI != uri || oSpan.Start == oSpan.End {
			return
		}
		out = append(out, InlayHint{
			URI: uri, Offset: oSpan.End,
			Label: ": " + typ.String(), Kind: "type",
		})
	}
	targetNameToken := func(n *parser.Node) int {
		if n == nil || n.Kind != parser.NodeNameExpr {
			return -1
		}
		toks := n.Tokens()
		if len(toks) == 0 {
			return -1
		}
		return toks[0]
	}
	u.Tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		switch n.Kind {
		case parser.NodeLocalDeclStmt:
			doc := types.DocForNode(u.Tree, attached, docInfos, n)
			if explicitDeclAnnotation(doc) {
				return true
			}
			seenEq := false
			for _, part := range n.Parts {
				if part.Node != nil {
					if !seenEq && part.Node.Kind == parser.NodeNameExpr {
						if idx := targetNameToken(part.Node); idx >= 0 {
							tok := u.Tree.Tokens[idx]
							typ := u.TypeInfo.BindingType(tok.Span.Start)
							if typ == nil {
								typ = u.tokenTypeAtFlat(tok.Span.Start)
							}
							addHint(idx, typ)
						}
					}
					continue
				}
				if part.Token >= 0 && u.Tree.Tokens[part.Token].Text == "=" {
					seenEq = true
				}
			}
		case parser.NodeAssignStmt:
			doc := types.DocForNode(u.Tree, attached, docInfos, n)
			if explicitDeclAnnotation(doc) {
				return true
			}
			seenEq := false
			for _, part := range n.Parts {
				if part.Node != nil {
					if !seenEq && part.Node.Kind == parser.NodeNameExpr {
						idx := targetNameToken(part.Node)
						if idx >= 0 {
							tok := u.Tree.Tokens[idx]
							// Only first/declaration assignments get type hints.
							var ref *Ref
							if u.Symbols != nil {
								ref = u.Symbols.refAt(tok.Span.Start)
							}
							if ref != nil && ref.Binding != nil {
								bind := ref.Binding
								if bind.IsGlobal && bind.NameSpan == tok.Span {
									typ := u.TypeInfo.BindingType(tok.Span.Start)
									if typ == nil {
										typ = u.tokenTypeAtFlat(tok.Span.Start)
									}
									addHint(idx, typ)
								}
							}
						}
					}
					continue
				}
				if part.Token >= 0 && u.Tree.Tokens[part.Token].Text == "=" {
					seenEq = true
				}
			}
		case parser.NodeNumericForStmt:
			doc := types.DocForNode(u.Tree, attached, docInfos, n)
			if explicitDeclAnnotation(doc) {
				return true
			}
			seenEq := false
			for _, part := range n.Parts {
				if part.Node != nil {
					if !seenEq && part.Node.Kind == parser.NodeNameExpr {
						if idx := targetNameToken(part.Node); idx >= 0 {
							tok := u.Tree.Tokens[idx]
							typ := u.TypeInfo.BindingType(tok.Span.Start)
							if typ == nil {
								typ = u.tokenTypeAtFlat(tok.Span.Start)
							}
							addHint(idx, typ)
						}
						break
					}
					continue
				}
				if part.Token >= 0 && u.Tree.Tokens[part.Token].Text == "=" {
					seenEq = true
				}
			}
		case parser.NodeGenericForStmt:
			doc := types.DocForNode(u.Tree, attached, docInfos, n)
			if explicitDeclAnnotation(doc) {
				return true
			}
			seenIn := false
			for _, part := range n.Parts {
				if part.Node != nil {
					if !seenIn && part.Node.Kind == parser.NodeNameExpr {
						if idx := targetNameToken(part.Node); idx >= 0 {
							tok := u.Tree.Tokens[idx]
							typ := u.TypeInfo.BindingType(tok.Span.Start)
							if typ == nil {
								typ = u.tokenTypeAtFlat(tok.Span.Start)
							}
							addHint(idx, typ)
						}
					}
					continue
				}
				if part.Token >= 0 && u.Tree.Tokens[part.Token].Text == "in" {
					seenIn = true
				}
			}
		}
		return true
	})
	return out
}

func (u *Unit) tokenTypeAtFlat(flatStart int) *types.Type {
	if u == nil || u.TypeInfo == nil {
		return nil
	}
	if info := u.TypeInfo.TypeAt(flatStart); info != nil {
		return info.Type
	}
	return nil
}

func hintParamRequired(p types.Param) bool {
	if p.Vararg || p.Optional {
		return false
	}
	rest, hasNil := types.SplitOptional(p.Type)
	if hasNil || rest == nil || rest.IsAnyLike() || rest.ContainsAnyLike() || rest.ContainsNil() {
		return false
	}
	return true
}

func (u *Unit) paramHintApplicable(sig *types.Signature, argTypes []*types.Type, colon, unknownTail bool) bool {
	if sig == nil {
		return false
	}
	params := sig.Params
	if colon && len(params) > 0 {
		// A colon call always passes its receiver as positional argument 0,
		// whether the signature spells that parameter implicitly or explicitly.
		params = params[1:]
	}
	argc := len(argTypes)
	hasVararg := false
	for _, p := range params {
		if p.Vararg {
			hasVararg = true
		}
	}
	if !unknownTail {
		if !hasVararg && argc > len(params) {
			return false
		}
		for i := argc; i < len(params); i++ {
			if params[i].Vararg {
				continue
			}
			if hintParamRequired(params[i]) {
				return false
			}
		}
	}
	for i := 0; i < argc && i < len(params); i++ {
		p := params[i]
		if p.Vararg {
			continue
		}
		at := argTypes[i]
		if at != nil && p.Type != nil && !at.IsAnyLike() && !p.Type.IsAnyLike() && !p.Type.ContainsAnyLike() {
			if types.DefiniteMismatch(at, p.Type) {
				return false
			}
		}
	}
	return true
}

func signatureHasOpenParams(sig *types.Signature) bool {
	if sig == nil {
		return true
	}
	for _, p := range sig.Params {
		if p.Vararg {
			continue
		}
		if p.Type == nil || p.Type.IsAnyLike() || p.Type.ContainsAnyLike() || p.Type.Dynamic {
			return true
		}
	}
	return false
}

func (u *Unit) selectParamSignature(calleeType *types.Type, resolved *types.Signature, argTypes []*types.Type, colon, unknownTail bool) *types.Signature {
	if calleeType == nil || calleeType.IsAnyLike() || calleeType.Dynamic {
		return nil
	}
	calleeType = expandSemanticAlias(calleeType)
	if calleeType.Kind != types.KindFunction || calleeType.Func == nil || len(calleeType.Func.Sigs) == 0 {
		return nil
	}
	sigs := calleeType.Func.Sigs
	if len(sigs) == 1 {
		return sigs[0]
	}
	var match *types.Signature
	count := 0
	for _, candidate := range sigs {
		if u.paramHintApplicable(candidate, argTypes, colon, unknownTail) {
			match = candidate
			count++
		}
	}
	if count == 1 {
		return match
	}
	if count > 1 && resolved != nil && !signatureHasOpenParams(resolved) {
		for _, candidate := range sigs {
			if candidate == resolved && u.paramHintApplicable(candidate, argTypes, colon, unknownTail) {
				return resolved
			}
		}
	}
	return nil
}

func (u *Unit) chooseParamSignature(calleeType *types.Type, sig *types.Signature, argTypes []*types.Type, colon, unknownTail bool) *types.Signature {
	if sig == nil {
		return nil
	}
	return u.selectParamSignature(calleeType, sig, argTypes, colon, unknownTail)
}

func expandSemanticAlias(t *types.Type) *types.Type {
	seen := map[*types.Type]bool{}
	for t != nil && t.Kind == types.KindAlias && t.Alias != nil && t.Alias.Target != nil && !seen[t] {
		seen[t] = true
		t = t.Alias.Target
	}
	return t
}

func callOpenParenTokenIdx(tree *parser.Tree, n *parser.Node) int {
	if tree == nil || n == nil {
		return -1
	}
	for _, part := range n.Parts {
		if part.Node == nil && part.Token >= 0 && part.Token < len(tree.Tokens) &&
			tree.Tokens[part.Token].Text == "(" {
			return part.Token
		}
	}
	return -1
}

func (u *Unit) innerCallSignature(n *parser.Node) *types.Signature {
	if u == nil || u.Tree == nil || u.TypeInfo == nil || n == nil {
		return nil
	}
	if n.Kind != parser.NodeCallExpr && n.Kind != parser.NodeMethodCallExpr {
		return nil
	}
	if openIdx := callOpenParenTokenIdx(u.Tree, n); openIdx >= 0 {
		if sig := u.TypeInfo.ResolvedCallAt(u.Tree.Tokens[openIdx].Span.Start); sig != nil {
			return sig
		}
	}
	children := n.Children()
	if len(children) == 0 {
		return nil
	}
	var calleeType *types.Type
	if n.Kind == parser.NodeMethodCallExpr {
		colonIdx := -1
		methodName := ""
		seenColon := false
		for _, part := range n.Parts {
			if part.Node != nil || part.Token < 0 {
				continue
			}
			tok := u.Tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator && tok.Text == ":" && !seenColon {
				seenColon = true
				colonIdx = part.Token
				continue
			}
			if seenColon && tok.Kind == lexer.TokenIdentifier {
				methodName = tok.Text
				break
			}
		}
		if colonIdx < 0 || methodName == "" {
			return nil
		}
		receiverType := u.TypeInfo.ReceiverType(u.Tree.Tokens[colonIdx].Span.Start)
		if receiverType == nil {
			receiverType = u.TypeInfo.ExprType(children[0])
		}
		if receiverType == nil || receiverType.IsAnyLike() || receiverType.Dynamic {
			return nil
		}
		mem, st := types.LookupMember(receiverType, methodName)
		if st != types.LookupFound || mem.Type == nil {
			return nil
		}
		calleeType = mem.Type
	} else {
		calleeType = u.TypeInfo.ExprType(children[0])
		if calleeType == nil {
			if idx := firstTokenIdxNode(children[0]); idx >= 0 {
				if info := u.tokenInfoAt(u.Tree.Tokens[idx].Span.Start); info != nil {
					calleeType = info.Type
				}
			}
		}
	}
	calleeType = expandSemanticAlias(calleeType)
	if calleeType == nil || calleeType.IsAnyLike() || calleeType.Dynamic ||
		calleeType.Kind != types.KindFunction || calleeType.Func == nil || len(calleeType.Func.Sigs) == 0 {
		return nil
	}
	if len(calleeType.Func.Sigs) == 1 {
		return calleeType.Func.Sigs[0]
	}
	innerArgs := children[1:]
	innerTypes := make([]*types.Type, 0, len(innerArgs))
	unknown := false
	for i, a := range innerArgs {
		if i == len(innerArgs)-1 && a != nil && a.Kind == parser.NodeVarargExpr {
			unknown = true
			innerTypes = append(innerTypes, u.TypeInfo.ExprType(a))
			continue
		}
		if a != nil {
			innerTypes = append(innerTypes, u.TypeInfo.ExprType(a))
		} else {
			innerTypes = append(innerTypes, nil)
		}
	}
	return u.selectParamSignature(calleeType, nil, innerTypes, n.Kind == parser.NodeMethodCallExpr, unknown)
}

// expandedCallArgTypes returns the argument-slot types passed to overload
// applicability checks. Only the final call/vararg argument can expand to
// multiple return values under Lua semantics; hints still map to the AST
// argument expression's starting parameter index. The second result marks an
// unknown-length tail (vararg expression or variadic-return call).
func (u *Unit) expandedCallArgTypes(args []*parser.Node) ([]*types.Type, bool) {
	out := make([]*types.Type, 0, len(args))
	unknownTail := false
	for i, arg := range args {
		if i == len(args)-1 && arg != nil {
			if arg.Kind == parser.NodeVarargExpr {
				unknownTail = true
				out = append(out, u.TypeInfo.ExprType(arg))
				continue
			}
			if arg.Kind == parser.NodeCallExpr || arg.Kind == parser.NodeMethodCallExpr {
				if sig := u.innerCallSignature(arg); sig != nil && !sig.ReturnsPending {
					if sig.VarargReturns {
						if len(sig.Returns) > 0 {
							out = append(out, sig.Returns...)
						} else {
							out = append(out, u.TypeInfo.ExprType(arg))
						}
						unknownTail = true
						continue
					}
					if len(sig.Returns) != 1 {
						out = append(out, sig.Returns...)
						continue
					}
				}
			}
		}
		if arg == nil {
			out = append(out, nil)
			continue
		}
		out = append(out, u.TypeInfo.ExprType(arg))
	}
	return out, unknownTail
}

func (u *Unit) collectParamHints(uri string, cfg config.InlayHintsConfig, errSpans []source.Span) []InlayHint {
	if !cfg.ParameterNames || u == nil || u.Tree == nil || u.TypeInfo == nil {
		return nil
	}
	var out []InlayHint
	directTokenText := func(n *parser.Node, text string) int {
		for _, part := range n.Parts {
			if part.Node == nil && part.Token >= 0 && u.Tree.Tokens[part.Token].Text == text {
				return part.Token
			}
		}
		return -1
	}
	u.Tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		if n.Kind != parser.NodeCallExpr && n.Kind != parser.NodeMethodCallExpr {
			return true
		}
		openIdx := directTokenText(n, "(")
		if openIdx < 0 {
			return true // table-call/string-call syntax
		}
		openStart := u.Tree.Tokens[openIdx].Span.Start
		if inErrorSpans(errSpans, n.Span.Start) || inErrorSpans(errSpans, openStart) {
			return true
		}
		sig := u.TypeInfo.ResolvedCallAt(openStart)
		if sig == nil {
			return true
		}
		children := n.Children()
		if len(children) == 0 {
			return true
		}
		args := children[1:]
		argTypes, unknownTail := u.expandedCallArgTypes(args)
		colon := n.Kind == parser.NodeMethodCallExpr
		var calleeType *types.Type
		if colon {
			// Receiver type is keyed by the colon token start.
			colonIdx := directTokenText(n, ":")
			if colonIdx < 0 {
				return true
			}
			receiverType := u.TypeInfo.ReceiverType(u.Tree.Tokens[colonIdx].Span.Start)
			if receiverType == nil || receiverType.IsAnyLike() || receiverType.Dynamic {
				return true
			}
			// Find the method name token following the colon.
			methodTok := -1
			seenColon := false
			for _, part := range n.Parts {
				if part.Node != nil || part.Token < 0 {
					continue
				}
				tok := u.Tree.Tokens[part.Token]
				if tok.Kind == lexer.TokenOperator && tok.Text == ":" && !seenColon {
					seenColon = true
					continue
				}
				if seenColon && tok.Kind == lexer.TokenIdentifier {
					methodTok = part.Token
					break
				}
			}
			if methodTok < 0 {
				return true
			}
			mem, st := types.LookupMember(receiverType, u.Tree.Tokens[methodTok].Text)
			if st != types.LookupFound || mem.Type == nil {
				return true
			}
			calleeType = mem.Type
		} else {
			calleeType = u.TypeInfo.ExprType(children[0])
			if calleeType == nil || calleeType.IsAnyLike() || calleeType.Dynamic {
				// Fall back to token signature info for simple named calls.
				if idx := firstTokenIdxNode(children[0]); idx >= 0 {
					if info := u.TypeInfo.TypeAt(u.Tree.Tokens[idx].Span.Start); info != nil && info.Type != nil {
						calleeType = info.Type
					}
				}
			}
		}
		chosen := u.chooseParamSignature(calleeType, sig, argTypes, colon, unknownTail)
		if chosen == nil {
			return true
		}
		params := chosen.Params
		skipReceiver := colon && len(params) > 0
		for i, arg := range args {
			if arg == nil || i >= len(argTypes) {
				continue
			}
			paramIdx := i
			if skipReceiver {
				paramIdx++
			}
			if paramIdx < 0 || paramIdx >= len(chosen.Params) {
				continue
			}
			param := chosen.Params[paramIdx]
			if param.Name == "" || param.Name == "..." || param.Vararg {
				continue
			}
			argText := ""
			if arg.Span.Start >= 0 && arg.Span.End <= len(u.Tree.Source) && arg.Span.Start <= arg.Span.End {
				argText = strings.TrimSpace(string(u.Tree.Source[arg.Span.Start:arg.Span.End]))
			}
			if strings.EqualFold(argText, param.Name) {
				continue
			}
			originOff, ok := u.hintOriginForFlatStart(uri, arg.Span.Start)
			if !ok || inErrorSpans(errSpans, arg.Span.Start) {
				continue
			}
			out = append(out, InlayHint{
				URI: uri, Offset: originOff,
				Label: param.Name + ":", Kind: "parameter",
				PaddingLeft: false, PaddingRight: true,
			})
		}
		return true
	})
	return out
}

func firstTokenIdxNode(n *parser.Node) int {
	if n == nil {
		return -1
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if idx := firstTokenIdxNode(part.Node); idx >= 0 {
				return idx
			}
		} else if part.Token >= 0 {
			return part.Token
		}
	}
	return -1
}

// InlayHintsFor returns type and parameter hints within uri for this context.
func (u *Unit) InlayHintsFor(uri string, cfg config.InlayHintsConfig) []InlayHint {
	if u == nil || u.Tree == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return nil
	}
	if !cfg.Types && !cfg.ParameterNames {
		return nil
	}
	errSpans := collectErrorSpans(u.Tree)
	out := append([]InlayHint(nil), u.collectTypeHints(uri, cfg, errSpans)...)
	out = append(out, u.collectParamHints(uri, cfg, errSpans)...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Offset != out[j].Offset {
			return out[i].Offset < out[j].Offset
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Label < out[j].Label
	})
	// Deduplicate identical hints.
	unique := out[:0]
	for _, h := range out {
		if len(unique) > 0 && unique[len(unique)-1] == h {
			continue
		}
		unique = append(unique, h)
	}
	return unique
}
