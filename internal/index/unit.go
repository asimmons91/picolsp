package index

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func (idx *Index) buildUnitOccurrences(uc UnitContext) {
	u := uc.Unit
	if u == nil || u.Symbols == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return
	}
	folder := uc.FolderURI
	env := idx.metaEnvs[folder]
	cat := catalog.Default()
	unitSpan := map[string]int{}
	defSites := map[string]*analysis.Binding{}
	for _, bind := range u.Symbols.Bindings {
		if bind == nil || bind.ImplicitSelf {
			continue
		}
		for _, loc := range bind.DefinitionSites {
			key := locKey(loc.URI, loc.Span)
			if defSites[key] == nil {
				defSites[key] = bind
			}
		}
	}

	addOrMerge := func(occ Occurrence) int {
		occ.Unit = u
		occ.FolderURI = folder
		key := locKey(occ.URI, occ.Span)
		if existingIdx, ok := unitSpan[key]; ok {
			existing := &idx.occurrences[existingIdx]
			if existing.Unresolved && !occ.Unresolved {
				role := existing.Role
				*existing = occ
				if existing.Role == "" {
					existing.Role = role
				}
				idx.reindexOccurrence(existingIdx, *existing)
				return existingIdx
			}
			if existing.Builtin != nil && occ.MetaKey != "" && !occ.Unresolved {
				role := existing.Role
				*existing = occ
				if existing.Role == "" {
					existing.Role = role
				}
				idx.reindexOccurrence(existingIdx, *existing)
				return existingIdx
			}
			if existing.Binding == nil && existing.MetaKey == "" && existing.Builtin == nil && occ.Binding != nil {
				*existing = occ
				idx.reindexOccurrence(existingIdx, *existing)
				return existingIdx
			}
			return existingIdx
		}
		i := idx.addOccurrence(occ)
		unitSpan[key] = i
		return i
	}

	// 1. SymbolIndex references.
	for _, ref := range u.Symbols.Refs {
		uri, span, ok := u.Assembled.Map.MapSpan(ref.FlatSpan)
		if !ok || uri == "" || span.Start == span.End {
			continue
		}
		occ := Occurrence{
			URI: uri, Span: span, Name: ref.Name,
			Binding: ref.Binding, Builtin: ref.Builtin,
		}
		switch {
		case ref.Binding != nil:
			occ.Kind = symbolKindForBinding(ref.Binding)
			occ.IsType = ref.Binding.IsType
			if ref.Binding.Owner != nil {
				occ.OwnerName = ref.Binding.Owner.Name
			}
			if defSites[locKey(uri, span)] == ref.Binding {
				occ.Role = RoleDeclaration
			} else if ref.Write {
				occ.Role = RoleWrite
			} else {
				occ.Role = RoleReference
			}
		case ref.Builtin != nil:
			occ.Kind = "builtin"
			occ.Role = RoleReference
		case ref.Kind == analysis.RefType && len(ref.Decls) > 0:
			occ.IsType = true
			kind := "type"
			if env != nil {
				if k, _, _, _, found := env.LookupUserTypeDecl(ref.Name); found && k != "" {
					kind = mapMetaTypeKind(k)
				}
			}
			occ.Kind = kind
			occ.MetaKey = metaTypeKey(folder, kind, ref.Name)
			occ.Role = RoleReference
		default:
			continue
		}
		addOrMerge(occ)
	}

	// 2. Declaration occurrences from bindings (covers type declarations and
	// merged member declarations not represented by an explicit Ref).
	for _, bind := range u.Symbols.Bindings {
		if bind == nil || bind.ImplicitSelf {
			continue
		}
		locs := bind.DefinitionSites
		if len(locs) == 0 && bind.NameSpan.Start != bind.NameSpan.End {
			if uri, span, ok := u.Assembled.Map.MapSpan(bind.NameSpan); ok && uri != "" && span.Start != span.End {
				locs = []analysis.SourceLocation{{URI: uri, Span: span}}
			}
		}
		for _, loc := range locs {
			if loc.URI == "" || loc.Span.Start == loc.Span.End {
				continue
			}
			key := locKey(loc.URI, loc.Span)
			if existingIdx, ok := unitSpan[key]; ok {
				existing := &idx.occurrences[existingIdx]
				if existing.Binding == nil && existing.Builtin == nil && existing.MetaKey == "" {
					existing.Binding = bind
					existing.Kind = symbolKindForBinding(bind)
					existing.IsType = bind.IsType
					existing.Role = RoleDeclaration
				} else if existing.Binding == bind && existing.Role != RoleDeclaration {
					existing.Role = RoleDeclaration
				}
				continue
			}
			occ := Occurrence{
				URI: loc.URI, Span: loc.Span, Name: bind.Name, Role: RoleDeclaration,
				Kind: symbolKindForBinding(bind), Unit: u, FolderURI: folder,
				Binding: bind, IsType: bind.IsType,
			}
			if bind.Owner != nil {
				occ.OwnerName = bind.Owner.Name
			}
			addOrMerge(occ)
		}
	}

	// 3. Type-checker supplements for typed/meta fields and globals.
	tokenSpans := make(map[int]source.Span, len(u.Tree.Tokens))
	tokenByStart := make(map[int]lexer.Token, len(u.Tree.Tokens))
	if u.Tree != nil {
		for _, tok := range u.Tree.Tokens {
			tokenSpans[tok.Span.Start] = tok.Span
			tokenByStart[tok.Span.Start] = tok
		}
	}
	if u.TypeInfo != nil && len(u.TypeInfo.TokenInfos) > 0 && u.Tree != nil {
		keys := make([]int, 0, len(u.TypeInfo.TokenInfos))
		for k := range u.TypeInfo.TokenInfos {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		for _, k := range keys {
			info := u.TypeInfo.TokenInfos[k]
			if info == nil {
				continue
			}
			tokSpan, ok := tokenSpans[k]
			if !ok {
				continue
			}
			uri, span, ok := u.Assembled.Map.MapSpan(tokSpan)
			if !ok || uri == "" || span.Start == span.End {
				continue
			}
			if tok, hasTok := tokenByStart[k]; hasTok && (info.Kind == "field" || info.Kind == "method") {
				if inner, okInner := stringTokenInnerSpan(tok); okInner {
					if innerURI, innerSpan, okMap := u.Assembled.Map.MapSpan(inner); okMap && innerURI == uri && innerSpan.Start != innerSpan.End {
						span = innerSpan
					}
				}
			}
			if existingIdx, exists := unitSpan[locKey(uri, span)]; exists {
				existing := idx.occurrences[existingIdx]
				if !existing.Unresolved && !(existing.Builtin != nil && info.DeclURI != "" && !info.Builtin) {
					continue
				}
			}
			occ := Occurrence{URI: uri, Span: span, Role: RoleReference, FolderURI: folder}
			switch {
			case info.Builtin || (info.CatalogEntry != "" && info.DeclURI == ""):
				entryName := info.CatalogEntry
				if entryName == "" {
					entryName = info.Name
				}
				if entryName == "" {
					entryName = idx.rawText(uri, span)
				}
				e := cat.Lookup(entryName)
				if e == nil {
					continue
				}
				occ.Builtin = e
				occ.Kind = "builtin"
				occ.Name = idx.rawText(uri, span)
			case info.DeclURI != "":
				name := info.Name
				if name == "" {
					name = idx.rawText(uri, span)
				}
				occ.Name = name
				switch info.Kind {
				case "class", "alias", "enum":
					kind := mapMetaTypeKind(info.Kind)
					occ.Kind = kind
					occ.IsType = true
					occ.MetaKey = metaTypeKey(folder, kind, name)
				case "field", "method":
					if decl, found := idx.metaDeclMatch(folder, info.DeclURI, name, info.DeclSpan); found {
						occ.MetaKey = decl.MetaKey
						occ.Kind = decl.Kind
						occ.OwnerName = decl.OwnerName
						occ.Name = decl.Name
					} else {
						occ.MetaKey = "meta-member-ref:" + folder + ":" + info.DeclURI + ":" + name
						occ.Kind = info.Kind
					}
				default:
					if decl, found := idx.metaDeclMatch(folder, info.DeclURI, name, info.DeclSpan); found {
						occ.MetaKey = decl.MetaKey
						occ.Kind = decl.Kind
						occ.OwnerName = decl.OwnerName
						occ.Name = decl.Name
					} else {
						occ.MetaKey = "meta-global:" + folder + ":" + name
						occ.Kind = info.Kind
						if occ.Kind == "" || occ.Kind == "global" {
							occ.Kind = "variable"
						}
					}
				}
			case info.DeclSpan.Start != info.DeclSpan.End:
				declURI, declSpan, ok := u.Assembled.Map.MapSpan(info.DeclSpan)
				if !ok || declURI == "" {
					continue
				}
				declKey := locKey(declURI, declSpan)
				declIdx, found := unitSpan[declKey]
				if !found {
					// Declaration occurrence may be added after; search current occurrences.
					for i := range idx.occurrences {
						o := idx.occurrences[i]
						if o.Unit == u && locKey(o.URI, o.Span) == declKey {
							declIdx, found = i, true
							break
						}
					}
				}
				if !found {
					continue
				}
				decl := idx.occurrences[declIdx]
				occ.Binding = decl.Binding
				occ.MetaKey = decl.MetaKey
				occ.Kind = decl.Kind
				occ.OwnerName = decl.OwnerName
				occ.IsType = decl.IsType
				occ.Name = decl.Name
				if occ.Name == "" {
					occ.Name = idx.rawText(uri, span)
				}
			case info.Kind == "field" || info.Kind == "method":
				name := info.Name
				if name == "" {
					name = idx.rawText(uri, span)
				}
				occ.Name = name
				occ.Kind = info.Kind
				occ.Unresolved = true
			default:
				continue
			}
			if occ.Name == "" {
				occ.Name = idx.rawText(uri, span)
			}
			if occ.Binding != nil && defSites[locKey(uri, span)] == occ.Binding {
				occ.Role = RoleDeclaration
			}
			addOrMerge(occ)
		}
	}

	// 4. Unresolved annotation type occurrences so prepareRename can report
	// unresolved annotation names instead of null.
	idx.addUnresolvedDocRefs(uc, unitSpan, addOrMerge)
}

func (idx *Index) reindexOccurrence(i int, occ Occurrence) {
	// Rebuild meta index buckets for a replaced occurrence.
	idx.removeOccurrenceFromBuckets(i)
	if occ.MetaKey != "" {
		idx.metaByKey[occ.MetaKey] = append(idx.metaByKey[occ.MetaKey], i)
		if occ.Role == RoleDeclaration {
			idx.metaDecls[occ.MetaKey] = append(idx.metaDecls[occ.MetaKey], i)
		}
	}
	if occ.Unit == nil && occ.URI != "" {
		idx.metaByURI[occ.URI] = append(idx.metaByURI[occ.URI], i)
	}
	if occ.Unit != nil {
		// Unit buckets are built by addOccurrence; scan-and-remove stale entry
		// only in the uncommon merge case.
		bucket := idx.byUnit[occ.Unit]
		for j, n := range bucket {
			if n == i {
				idx.byUnit[occ.Unit] = append(bucket[:j], bucket[j+1:]...)
				break
			}
		}
		idx.byUnit[occ.Unit] = append(idx.byUnit[occ.Unit], i)
	}
}

func removeInt(bucket []int, target int) []int {
	out := bucket[:0]
	for _, v := range bucket {
		if v != target {
			out = append(out, v)
		}
	}
	return out
}

func (idx *Index) removeOccurrenceFromBuckets(i int) {
	old := idx.occurrences[i]
	if old.MetaKey != "" {
		idx.metaByKey[old.MetaKey] = removeInt(idx.metaByKey[old.MetaKey], i)
		idx.metaDecls[old.MetaKey] = removeInt(idx.metaDecls[old.MetaKey], i)
	}
	if old.Unit == nil && old.URI != "" {
		idx.metaByURI[old.URI] = removeInt(idx.metaByURI[old.URI], i)
	}
}

func stringTokenInnerSpan(tok lexer.Token) (source.Span, bool) {
	if tok.Kind == lexer.TokenString && len(tok.Text) >= 2 {
		quote := tok.Text[0]
		if tok.Text[len(tok.Text)-1] != quote || tok.Invalid {
			return source.Span{}, false
		}
		if len(tok.Text) <= 2 {
			return source.Span{}, false
		}
		return source.Span{Start: tok.Span.Start + 1, End: tok.Span.End - 1}, true
	}
	if tok.Kind == lexer.TokenLongString && !tok.Invalid && len(tok.Text) >= 4 {
		i := 1
		for i < len(tok.Text) && tok.Text[i] == '=' {
			i++
		}
		if i < len(tok.Text) && tok.Text[i] == '[' {
			openLen := i + 1
			closeLen := openLen
			if len(tok.Text) >= openLen+closeLen {
				close := "]" + strings.Repeat("=", openLen-2) + "]"
				if strings.HasSuffix(tok.Text, close) && len(tok.Text) > openLen+closeLen {
					return source.Span{Start: tok.Span.Start + openLen, End: tok.Span.End - closeLen}, true
				}
			}
		}
	}
	return source.Span{}, false
}

func (idx *Index) addUnresolvedDocRefs(uc UnitContext, unitSpan map[string]int, addOrMerge func(Occurrence) int) {
	u := uc.Unit
	if u == nil || u.Tree == nil {
		return
	}
	_, _, _, allInfos := types.ScanDocBlocks(u.Tree)
	for _, info := range allInfos {
		if info == nil || info.Doc == nil {
			continue
		}
		for _, ref := range analysis.DocTypeRefs(info.Doc) {
			uri, span, ok := u.Assembled.Map.MapSpan(ref.Span)
			if !ok || uri == "" || span.Start == span.End {
				continue
			}
			if _, exists := unitSpan[locKey(uri, span)]; exists {
				continue
			}
			addOrMerge(Occurrence{
				URI: uri, Span: span, Name: ref.Name, Role: RoleReference,
				Kind: "type", IsType: true, Unresolved: true,
			})
		}
	}
}
