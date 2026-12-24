package index

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

const WorkspaceSymbolLimit = 1000

func (idx *Index) unitOccurrenceAt(uc UnitContext, uri string, offset int) (Occurrence, bool) {
	if idx == nil || uc.Unit == nil {
		return Occurrence{}, false
	}
	var best Occurrence
	found := false
	bestWidth := 0
	for _, i := range idx.byUnit[uc.Unit] {
		occ := idx.occurrences[i]
		if occ.URI != uri {
			continue
		}
		if offset < occ.Span.Start || offset >= occ.Span.End {
			continue
		}
		width := occ.Span.End - occ.Span.Start
		better := !found || width < bestWidth
		if !better && width == bestWidth {
			if (best.Unresolved && !occ.Unresolved) ||
				(best.Binding == nil && best.MetaKey == "" && best.Builtin == nil && (occ.Binding != nil || occ.MetaKey != "" || occ.Builtin != nil)) {
				better = true
			}
		}
		if better {
			best = occ
			bestWidth = width
			found = true
		}
	}
	return best, found
}

func (idx *Index) bindingDeclLocations(unit *analysis.Unit, bind *analysis.Binding) []Location {
	if bind == nil {
		return nil
	}
	var locs []Location
	for _, loc := range bind.DefinitionSites {
		if loc.URI == "" || loc.Span.Start == loc.Span.End {
			continue
		}
		locs = append(locs, Location{URI: loc.URI, Span: loc.Span})
	}
	if len(locs) == 0 && unit != nil && unit.Assembled != nil && unit.Assembled.Map != nil &&
		bind.NameSpan.Start != bind.NameSpan.End {
		if uri, span, ok := unit.Assembled.Map.MapSpan(bind.NameSpan); ok && uri != "" && span.Start != span.End {
			locs = append(locs, Location{URI: uri, Span: span})
		}
	}
	sort.SliceStable(locs, func(i, j int) bool {
		if locs[i].URI != locs[j].URI {
			return locs[i].URI < locs[j].URI
		}
		if locs[i].Span.Start != locs[j].Span.Start {
			return locs[i].Span.Start < locs[j].Span.Start
		}
		return locs[i].Span.End < locs[j].Span.End
	})
	out := locs[:0]
	for _, loc := range locs {
		if len(out) > 0 && out[len(out)-1] == loc {
			continue
		}
		out = append(out, loc)
	}
	return out
}

func (idx *Index) primaryBindingLocation(unit *analysis.Unit, bind *analysis.Binding) (Location, bool) {
	if bind == nil {
		return Location{}, false
	}
	var best Location
	found := false
	less := func(a, b Location) bool {
		if a.URI != b.URI {
			return a.URI < b.URI
		}
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		return a.Span.End < b.Span.End
	}
	for _, loc := range bind.DefinitionSites {
		if loc.URI == "" || loc.Span.Start == loc.Span.End {
			continue
		}
		l := Location{URI: loc.URI, Span: loc.Span}
		if !found || less(l, best) {
			best = l
			found = true
		}
	}
	if !found && unit != nil && unit.Assembled != nil && unit.Assembled.Map != nil &&
		bind.NameSpan.Start != bind.NameSpan.End {
		if uri, span, ok := unit.Assembled.Map.MapSpan(bind.NameSpan); ok && uri != "" && span.Start != span.End {
			best = Location{URI: uri, Span: span}
			found = true
		}
	}
	return best, found
}

func declsKey(locs []Location) string {
	if len(locs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(locs))
	for _, loc := range locs {
		parts = append(parts, locKey(loc.URI, loc.Span))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (idx *Index) metaDeclLocations(key string) []Location {
	var locs []Location
	for _, i := range idx.metaByKey[key] {
		occ := idx.occurrences[i]
		if occ.Role == RoleDeclaration && occ.URI != "" && occ.Span.Start != occ.Span.End {
			locs = append(locs, Location{URI: occ.URI, Span: occ.Span})
		}
	}
	sort.SliceStable(locs, func(i, j int) bool {
		if locs[i].URI != locs[j].URI {
			return locs[i].URI < locs[j].URI
		}
		if locs[i].Span.Start != locs[j].Span.Start {
			return locs[i].Span.Start < locs[j].Span.Start
		}
		return locs[i].Span.End < locs[j].Span.End
	})
	out := locs[:0]
	for _, loc := range locs {
		if len(out) > 0 && out[len(out)-1] == loc {
			continue
		}
		out = append(out, loc)
	}
	return out
}

func (idx *Index) ownerKey(unit *analysis.Unit, owner *analysis.Binding) string {
	if owner == nil {
		return "none"
	}
	switch {
	case owner.IsType:
		return "type:" + owner.TypeTag + "|" + declsKey(idx.bindingDeclLocations(unit, owner))
	case owner.IsGlobal || owner.Kind == analysis.BindGlobal || owner.Kind == analysis.BindFunction:
		return "global:" + owner.Name
	case owner.IsLocal || owner.Kind == analysis.BindLocal || owner.Kind == analysis.BindParameter || owner.Kind == analysis.BindLoopVariable:
		return "local|" + declsKey(idx.bindingDeclLocations(unit, owner))
	case owner.Kind == analysis.BindTableMember || owner.Kind == analysis.BindMethod:
		return "member:" + idx.ownerKey(unit, owner.Owner) + "." + owner.Name
	default:
		return string(owner.Kind)
	}
}

func (idx *Index) resolutionKey(uc UnitContext, occ Occurrence) string {
	switch {
	case occ.Builtin != nil:
		return "builtin:" + occ.Builtin.Name
	case occ.MetaKey != "":
		return occ.MetaKey
	case occ.Binding != nil:
		bind := occ.Binding
		cat := kindCategoryForBinding(bind)
		switch cat {
		case "global":
			return "global"
		case "member":
			return "member:" + idx.ownerKey(uc.Unit, bind.Owner)
		default:
			dk := declsKey(idx.bindingDeclLocations(uc.Unit, bind))
			if dk == "" {
				dk = "nodecl:" + uc.Unit.RootURI + ":" + itoa(bind.ID)
			}
			return cat + "|" + dk
		}
	case occ.Unresolved:
		return "unresolved:" + occ.Name
	default:
		return "missing"
	}
}

func (idx *Index) contextFromOccurrence(uc UnitContext, occ Occurrence) ContextResolution {
	cr := ContextResolution{
		Unit: uc.Unit, UnitRoot: unitRoot(uc.Unit), FolderURI: uc.FolderURI,
		Container: containerName(unitRoot(uc.Unit)), Name: occ.Name,
		Kind: occ.Kind, OwnerName: occ.OwnerName, IsType: occ.IsType,
		Binding: occ.Binding, Builtin: occ.Builtin, MetaKey: occ.MetaKey,
		Span: occ.Span, RawText: idx.rawText(occ.URI, occ.Span),
		Unresolved: occ.Unresolved,
	}
	if cr.RawText == "" {
		cr.RawText = occ.Name
	}
	if occ.Builtin != nil {
		cr.Kind = "builtin"
		cr.IsBuiltin = true
		cr.Key = "builtin:" + occ.Builtin.Name
	}
	if occ.Binding != nil {
		cr.Decls = idx.bindingDeclLocations(uc.Unit, occ.Binding)
		if occ.Binding.Owner != nil {
			cr.OwnerName = occ.Binding.Owner.Name
		}
		cr.Key = idx.resolutionKey(uc, occ)
	} else if occ.MetaKey != "" {
		cr.Decls = idx.metaDeclLocations(occ.MetaKey)
		cr.Key = occ.MetaKey
		if cr.Kind == "class" || cr.Kind == "type" || cr.Kind == "enum" {
			cr.IsType = true
		}
		if cr.OwnerName == "" && len(cr.Decls) > 0 {
			// OwnerName is populated by meta occurrence records where known.
		}
	} else if occ.Unresolved {
		cr.Key = "unresolved:" + occ.Name
	} else {
		cr.Key = "missing"
	}
	return cr
}

func (idx *Index) ResolveAt(uri string, offset int) *Resolved {
	if idx == nil || uri == "" || offset < 0 {
		return nil
	}
	// Meta file cursor: resolve directly against meta occurrences.
	if idx.metaByURI[uri] != nil {
		var best Occurrence
		found := false
		bestWidth := 0
		for _, i := range idx.metaByURI[uri] {
			occ := idx.occurrences[i]
			if offset < occ.Span.Start || offset >= occ.Span.End {
				continue
			}
			width := occ.Span.End - occ.Span.Start
			if !found || width < bestWidth || (width == bestWidth && best.Unresolved && !occ.Unresolved) {
				best = occ
				bestWidth = width
				found = true
			}
		}
		if found {
			cr := idx.contextFromOccurrence(UnitContext{FolderURI: best.FolderURI}, best)
			cr.Key = best.MetaKey
			if best.Unresolved {
				cr.Key = "unresolved:" + best.Name
			}
			r := &Resolved{
				URI: uri, Span: best.Span, Name: best.Name,
				RawText: idx.rawText(uri, best.Span), Kind: best.Kind,
				OwnerName: best.OwnerName, IsType: best.IsType,
				MetaKey: best.MetaKey, MetaFolder: best.FolderURI,
				Unresolved: best.Unresolved, Contexts: []ContextResolution{cr},
			}
			if r.RawText == "" {
				r.RawText = best.Name
			}
			if best.Builtin != nil {
				r.IsBuiltin = true
				r.BuiltinName = best.Builtin.Name
			}
			return r
		}
		return nil
	}

	units := idx.byDocument[uri]
	if len(units) == 0 {
		return nil
	}
	var contexts []ContextResolution
	var firstOcc *Occurrence
	anyFound := false
	anyUnresolved := false
	for _, u := range units {
		uc := UnitContext{Unit: u, FolderURI: idx.folderForUnit(u)}
		occ, ok := idx.unitOccurrenceAt(uc, uri, offset)
		if !ok {
			if !unitMapsOffset(u, uri, offset) {
				// This unit includes a different tab/region of the document
				// and has no mapped code at the queried offset; it is not a
				// conflicting context for this symbol.
				continue
			}
			contexts = append(contexts, ContextResolution{
				Unit: u, UnitRoot: u.RootURI, FolderURI: uc.FolderURI,
				Container: containerName(u.RootURI), Key: "missing", Missing: true,
			})
			continue
		}
		anyFound = true
		if occ.Unresolved {
			anyUnresolved = true
		}
		if firstOcc == nil {
			copyOcc := occ
			firstOcc = &copyOcc
		}
		contexts = append(contexts, idx.contextFromOccurrence(uc, occ))
	}
	if !anyFound {
		return idx.resolveRawIdentifier(uri, offset)
	}
	// Pick a representative context: prefer a resolved non-missing context.
	repIdx := 0
	for i, cr := range contexts {
		if !cr.Missing && !cr.Unresolved {
			repIdx = i
			break
		}
	}
	rep := contexts[repIdx]
	span := rep.Span
	raw := rep.RawText
	if span.Start == span.End {
		// Fall back to first occurrence span.
		if firstOcc != nil {
			span = firstOcc.Span
			raw = idx.rawText(uri, span)
		}
	}
	r := &Resolved{
		URI: uri, Span: span, Name: rep.Name, RawText: raw,
		Kind: rep.Kind, OwnerName: rep.OwnerName, IsType: rep.IsType,
		Contexts: contexts,
	}
	if r.Name == "" && firstOcc != nil {
		r.Name = firstOcc.Name
	}
	if r.RawText == "" {
		r.RawText = r.Name
	}
	if rep.IsBuiltin && rep.Builtin != nil {
		r.IsBuiltin = true
		r.BuiltinName = rep.Builtin.Name
		r.Kind = "builtin"
	}
	for _, cr := range contexts {
		if cr.MetaKey != "" {
			r.MetaKey = cr.MetaKey
			r.MetaFolder = cr.FolderURI
			break
		}
	}
	// All contexts unresolved and no real symbol -> unresolved refusal target.
	if anyUnresolved && !anyResolvedContext(contexts) {
		r.Unresolved = true
	}
	// Detect inconsistency across contexts.
	keys := map[string]bool{}
	var carts []string
	cartSeen := map[string]bool{}
	for _, cr := range contexts {
		key := cr.Key
		if key == "" {
			key = "missing"
		}
		keys[key] = true
		if key == "missing" || cr.Unresolved {
			// include context as conflicting if other contexts resolved
		}
		if cr.Container != "" && !cartSeen[cr.Container] {
			cartSeen[cr.Container] = true
			carts = append(carts, cr.Container)
		}
	}
	if len(keys) > 1 {
		r.Conflicting = true
		sort.Strings(carts)
		r.ConflictCarts = carts
	}
	return r
}

func anyResolvedContext(contexts []ContextResolution) bool {
	for _, cr := range contexts {
		if !cr.Missing && !cr.Unresolved && (cr.Binding != nil || cr.Builtin != nil || cr.MetaKey != "") {
			return true
		}
	}
	return false
}

func (idx *Index) resolveRawIdentifier(uri string, offset int) *Resolved {
	data, ok := idx.texts[uri]
	if !ok {
		return nil
	}
	// Only report unresolved code identifiers inside mapped code regions of at
	// least one unit (not cart headers/non-code regions).
	mapped := false
	for _, u := range idx.byDocument[uri] {
		if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
			continue
		}
		for _, seg := range u.Assembled.Map.SegmentsForOrigin(uri) {
			if offset >= seg.OriginStart && offset < seg.OriginEnd {
				mapped = true
				break
			}
		}
		if mapped {
			break
		}
	}
	if !mapped {
		return nil
	}
	res := lexer.Lex(data)
	for _, tok := range res.Tokens {
		if offset < tok.Span.Start || offset >= tok.Span.End {
			continue
		}
		if tok.Kind != lexer.TokenIdentifier {
			return nil
		}
		return &Resolved{
			URI: uri, Span: tok.Span, Name: tok.Text, RawText: tok.Text,
			Kind: "unresolved", Unresolved: true,
		}
	}
	return nil
}

func (idx *Index) occurrenceIndicesForTarget(r *Resolved) []int {
	if r == nil || r.Unresolved {
		return nil
	}
	var out []int
	seen := map[int]bool{}
	add := func(i int) {
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	if r.IsBuiltin {
		for i := range idx.occurrences {
			occ := idx.occurrences[i]
			if occ.Builtin != nil && !occ.Unresolved && occ.Builtin.Name == r.BuiltinName {
				add(i)
			}
		}
		if !r.Conflicting {
			return out
		}
	}
	if r.MetaKey != "" {
		for _, i := range idx.metaByKey[r.MetaKey] {
			add(i)
		}
		// Also collect occurrences reconstructed with the same key across units
		// (metaByKey is global, but ensure coverage if keys were added directly).
		return out
	}
	for _, cr := range r.Contexts {
		if cr.Missing {
			continue
		}
		if cr.Binding != nil {
			for _, i := range idx.byUnit[cr.Unit] {
				occ := idx.occurrences[i]
				if occ.Binding == cr.Binding {
					add(i)
				}
			}
			continue
		}
		if cr.Builtin != nil {
			for i := range idx.occurrences {
				occ := idx.occurrences[i]
				if occ.Builtin != nil && !occ.Unresolved && occ.Builtin.Name == cr.Builtin.Name {
					add(i)
				}
			}
			continue
		}
		if cr.MetaKey != "" {
			for _, i := range idx.metaByKey[cr.MetaKey] {
				add(i)
			}
		}
	}
	return out
}

func (idx *Index) occurrencesLocations(indices []int, includeDeclaration bool) []Location {
	var locs []Location
	for _, i := range indices {
		occ := idx.occurrences[i]
		if occ.Unresolved || occ.URI == "" || occ.Span.Start == occ.Span.End {
			continue
		}
		if !includeDeclaration && occ.Role == RoleDeclaration {
			continue
		}
		locs = append(locs, Location{URI: occ.URI, Span: occ.Span})
	}
	return sortOccurrenceLocations(locs)
}

// References returns all resolved reference locations for the symbol at the
// given origin document offset. A nil result means no symbol at that position.
func (idx *Index) References(uri string, offset int, includeDeclaration bool) []Location {
	r := idx.ResolveAt(uri, offset)
	if r == nil || r.Unresolved {
		return nil
	}
	indices := idx.occurrenceIndicesForTarget(r)
	return idx.occurrencesLocations(indices, includeDeclaration)
}

// RenameOccurrences returns all physical occurrences that a rename of the
// resolved symbol must edit. Declarations are always included.
func (idx *Index) RenameOccurrences(r *Resolved) []Occurrence {
	if r == nil || r.Unresolved || r.IsBuiltin {
		return nil
	}
	indices := idx.occurrenceIndicesForTarget(r)
	var out []Occurrence
	seen := map[string]bool{}
	for _, i := range indices {
		occ := idx.occurrences[i]
		if occ.Unresolved || occ.URI == "" || occ.Span.Start == occ.Span.End {
			continue
		}
		key := locKey(occ.URI, occ.Span)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, occ)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].URI != out[j].URI {
			return out[i].URI < out[j].URI
		}
		return out[i].Span.Start < out[j].Span.Start
	})
	return out
}

func relativeSymbolPath(folderRoots map[string]string, folderURI, uri string) string {
	root := ""
	if folderRoots != nil {
		root = folderRoots[folderURI]
	}
	if p, ok := source.URIToPath(uri); ok && p != "" {
		if root != "" {
			if rel, err := filepath.Rel(root, p); err == nil {
				return filepath.ToSlash(rel)
			}
		}
		return filepath.ToSlash(p)
	}
	return uri
}

func (idx *Index) buildSymbols() {
	var syms []WorkspaceSymbol
	add := func(s WorkspaceSymbol) {
		if s.Name == "" || s.URI == "" || s.Span.Start == s.Span.End {
			return
		}
		if s.ContainerName == "" {
			s.ContainerName = containerName(s.URI)
		}
		if s.RelativePath == "" {
			s.RelativePath = relativeSymbolPath(idx.folderRoots, s.FolderURI, s.URI)
		}
		syms = append(syms, s)
	}
	for _, uc := range idx.units {
		u := uc.Unit
		if u == nil || u.Symbols == nil || u.Assembled == nil || u.Assembled.Map == nil {
			continue
		}
		for _, bind := range u.Symbols.Bindings {
			if bind == nil || bind.ImplicitSelf || bind.Name == "" {
				continue
			}
			if bind.IsLocal || bind.IsType == false && (bind.Kind == analysis.BindLocal || bind.Kind == analysis.BindParameter || bind.Kind == analysis.BindLoopVariable || bind.Kind == analysis.BindAnnotationParam) {
				continue
			}
			if bind.Builtin != nil {
				continue
			}
			loc, ok := idx.primaryBindingLocation(u, bind)
			if !ok {
				continue
			}
			kind := symbolKindForBinding(bind)
			if kind == "field" && bind.Kind == analysis.BindTableMember && bind.Owner != nil && u.TypeEnv != nil {
				if _, ok := u.TypeEnv.Enums[bind.Owner.Name]; ok {
					kind = "enum-member"
				}
			}
			if kind == "" {
				continue
			}
			full := loc.Span
			if bind.FullSpan.Start != bind.FullSpan.End {
				if uri, span, ok := u.Assembled.Map.MapSpan(bind.FullSpan); ok && uri == loc.URI {
					full = span
				}
			}
			add(WorkspaceSymbol{
				Name: bind.Name, ContainerName: containerName(loc.URI), Kind: kind,
				URI: loc.URI, Span: loc.Span, FullSpan: full, FolderURI: uc.FolderURI,
				RelativePath: relativeSymbolPath(idx.folderRoots, uc.FolderURI, loc.URI), binding: bind,
			})
		}
	}
	// Meta declarations.
	for _, occ := range idx.occurrences {
		if occ.Unit != nil || occ.Role != RoleDeclaration || occ.Name == "" || occ.Unresolved {
			continue
		}
		if occ.Kind == "" || occ.Kind == "generic" {
			continue
		}
		add(WorkspaceSymbol{
			Name: occ.Name, ContainerName: containerName(occ.URI), Kind: occ.Kind,
			URI: occ.URI, Span: occ.Span, FullSpan: occ.Span, FolderURI: occ.FolderURI,
			RelativePath: relativeSymbolPath(idx.folderRoots, occ.FolderURI, occ.URI),
		})
	}
	// Enum member constants from meta type environments (including enum table
	// literal values not represented by @field tags).
	folderKeys := make([]string, 0, len(idx.metaEnvs))
	for folder := range idx.metaEnvs {
		folderKeys = append(folderKeys, folder)
	}
	sort.Strings(folderKeys)
	for _, folder := range folderKeys {
		env := idx.metaEnvs[folder]
		if env == nil {
			continue
		}
		names := make([]string, 0, len(env.Enums))
		for name := range env.Enums {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			ed := env.Enums[name]
			if ed == nil || ed.Layer != types.LayerMeta {
				continue
			}
			for _, member := range ed.ValueOrder {
				uri := ""
				if ed.ValueOriginURIs != nil {
					uri = ed.ValueOriginURIs[member]
				}
				span := source.Span{}
				if ed.ValueOrigins != nil {
					span = ed.ValueOrigins[member]
				}
				if uri == "" || span.Start == span.End {
					continue
				}
				covered := false
				for _, existing := range syms {
					if existing.URI == uri && existing.Name == member &&
						existing.Span.Start >= span.Start && existing.Span.End <= span.End {
						covered = true
						break
					}
				}
				if covered {
					continue
				}
				add(WorkspaceSymbol{
					Name: member, ContainerName: containerName(uri), Kind: "enum-member",
					URI: uri, Span: span, FullSpan: span, FolderURI: folder,
					RelativePath: relativeSymbolPath(idx.folderRoots, folder, uri),
				})
			}
		}
	}

	// Dedupe physical definitions and deterministic base order.
	seen := map[string]bool{}
	out := syms[:0]
	for _, s := range syms {
		key := s.URI + "\x00" + itoa(s.Span.Start) + ":" + itoa(s.Span.End) + "\x00" + s.Name + "\x00" + s.Kind
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RelativePath != out[j].RelativePath {
			return out[i].RelativePath < out[j].RelativePath
		}
		if out[i].Span.Start != out[j].Span.Start {
			return out[i].Span.Start < out[j].Span.Start
		}
		if kindOrder(out[i].Kind) != kindOrder(out[j].Kind) {
			return kindOrder(out[i].Kind) < kindOrder(out[j].Kind)
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].URI < out[j].URI
	})
	idx.symbols = out
}

func kindOrder(kind string) int {
	switch kind {
	case "class":
		return 5
	case "method":
		return 6
	case "field":
		return 8
	case "enum":
		return 10
	case "function":
		return 12
	case "variable":
		return 13
	case "enum-member":
		return 22
	case "type":
		return 26
	default:
		return 99
	}
}

// WorkspaceSymbols returns ranked/filtered workspace symbols, capped at 1000.
func (idx *Index) WorkspaceSymbols(query string) []WorkspaceSymbol {
	if idx == nil {
		return nil
	}
	type ranked struct {
		sym  WorkspaceSymbol
		rank int
	}
	var matched []ranked
	for _, s := range idx.symbols {
		rank := -1
		switch {
		case query == "":
			rank = 0
		case s.Name == query:
			rank = 0
		case strings.HasPrefix(s.Name, query):
			rank = 1
		case strings.Contains(s.Name, query):
			rank = 2
		}
		if rank >= 0 {
			matched = append(matched, ranked{sym: s, rank: rank})
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.sym.RelativePath != b.sym.RelativePath {
			return a.sym.RelativePath < b.sym.RelativePath
		}
		if a.sym.Span.Start != b.sym.Span.Start {
			return a.sym.Span.Start < b.sym.Span.Start
		}
		if kindOrder(a.sym.Kind) != kindOrder(b.sym.Kind) {
			return kindOrder(a.sym.Kind) < kindOrder(b.sym.Kind)
		}
		if a.sym.Name != b.sym.Name {
			return a.sym.Name < b.sym.Name
		}
		return a.sym.URI < b.sym.URI
	})
	if len(matched) > WorkspaceSymbolLimit {
		matched = matched[:WorkspaceSymbolLimit]
	}
	out := make([]WorkspaceSymbol, 0, len(matched))
	for _, m := range matched {
		out = append(out, m.sym)
	}
	return out
}

// LookupBuiltin is a small helper used by callers that need catalog lookups.
func LookupBuiltin(name string) *catalog.Entry {
	return catalog.Default().Lookup(name)
}
