package index

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func metaTypeKey(folder, kind, name string) string {
	return "meta-type:" + folder + ":" + kind + ":" + name
}

func metaMemberKey(folder, owner, name string) string {
	return "meta-member:" + folder + ":" + owner + ":" + name
}

func metaGlobalKey(folder, name string) string {
	return "meta-global:" + folder + ":" + name
}

func metaGenericKey(folder string, docStart int, name string) string {
	return "meta-generic:" + folder + ":" + itoa(docStart) + ":" + name
}

func mapMetaTypeKind(kind string) string {
	switch kind {
	case "class":
		return "class"
	case "enum":
		return "enum"
	case "alias":
		return "type"
	default:
		return "type"
	}
}

type metaTypeTag struct {
	index int
	name  string
	kind  string // class, enum
}

func metaFieldOwners(tags []luacats.DocTag) map[int]metaTypeTag {
	var typesFound []metaTypeTag
	for i, tag := range tags {
		switch tag.Name {
		case "class":
			if ann, err := luacats.ParseClassTag(tag); err == nil {
				typesFound = append(typesFound, metaTypeTag{index: i, name: ann.Name, kind: "class"})
			}
		case "enum":
			if ann, err := luacats.ParseEnumTag(tag); err == nil {
				typesFound = append(typesFound, metaTypeTag{index: i, name: ann.Name, kind: "enum"})
			}
		}
	}
	owners := map[int]metaTypeTag{}
	if len(typesFound) == 0 {
		return owners
	}
	for i, tag := range tags {
		if tag.Name != "field" {
			continue
		}
		owner := typesFound[0]
		for _, tt := range typesFound {
			if tt.index < i {
				owner = tt
			}
		}
		owners[i] = owner
	}
	return owners
}

func (idx *Index) addOccurrence(occ Occurrence) int {
	idx.occurrences = append(idx.occurrences, occ)
	i := len(idx.occurrences) - 1
	if occ.Unit != nil {
		idx.byUnit[occ.Unit] = append(idx.byUnit[occ.Unit], i)
	}
	if occ.MetaKey != "" {
		idx.metaByKey[occ.MetaKey] = append(idx.metaByKey[occ.MetaKey], i)
		if occ.Role == RoleDeclaration {
			idx.metaDecls[occ.MetaKey] = append(idx.metaDecls[occ.MetaKey], i)
		}
	}
	if occ.Unit == nil && occ.URI != "" {
		idx.metaByURI[occ.URI] = append(idx.metaByURI[occ.URI], i)
	}
	return i
}

func (idx *Index) buildMetaFile(mf MetaFile) {
	if len(mf.Source) == 0 {
		return
	}
	folder := mf.FolderURI
	env := idx.metaEnvs[folder]
	cat := catalog.Default()
	tree := parser.Parse(mf.Source)
	_, _, _, allInfos := types.ScanDocBlocks(tree)

	// Annotation declarations and references.
	for _, info := range allInfos {
		doc := info.Doc
		if doc == nil {
			continue
		}
		genericKeys := map[string]string{}
		// First pass: type declarations and generic parameters.
		for _, tag := range doc.Tags {
			switch tag.Name {
			case "class":
				if ann, err := luacats.ParseClassTag(tag); err == nil {
					span := metaTypeNameSpan(tag, ann.Name)
					if span.Start != span.End {
						idx.addOccurrence(Occurrence{
							URI: mf.URI, Span: span, Name: ann.Name, Role: RoleDeclaration,
							Kind: "class", IsType: true, FolderURI: folder,
							MetaKey: metaTypeKey(folder, "class", ann.Name),
						})
					}
					for _, gp := range ann.GenericDefs {
						idx.addMetaGeneric(mf, doc, tag, gp, genericKeys)
					}
				}
			case "alias":
				if ann, err := luacats.ParseAliasTag(tag); err == nil {
					span := metaTypeNameSpan(tag, ann.Name)
					if span.Start != span.End {
						idx.addOccurrence(Occurrence{
							URI: mf.URI, Span: span, Name: ann.Name, Role: RoleDeclaration,
							Kind: "type", IsType: true, FolderURI: folder,
							MetaKey: metaTypeKey(folder, "type", ann.Name),
						})
					}
				}
			case "enum":
				if ann, err := luacats.ParseEnumTag(tag); err == nil {
					span := metaTypeNameSpan(tag, ann.Name)
					if span.Start != span.End {
						idx.addOccurrence(Occurrence{
							URI: mf.URI, Span: span, Name: ann.Name, Role: RoleDeclaration,
							Kind: "enum", IsType: true, FolderURI: folder,
							MetaKey: metaTypeKey(folder, "enum", ann.Name),
						})
					}
				}
			case "generic":
				if gps, err := luacats.ParseGenericTag(tag); err == nil {
					for _, gp := range gps {
						idx.addMetaGeneric(mf, doc, tag, gp, genericKeys)
					}
				}
			}
		}
		// Fields belong to class/enum declarations in the same block.
		owners := metaFieldOwners(doc.Tags)
		for ti, tag := range doc.Tags {
			if tag.Name != "field" {
				continue
			}
			owner, ok := owners[ti]
			if !ok {
				continue
			}
			ann, err := luacats.ParseFieldTag(tag)
			if err != nil || ann.Indexer || ann.Name == "" {
				continue
			}
			span, ok := analysis.DocFieldNameSpan(tag, ann)
			if !ok {
				continue
			}
			kind := "field"
			if owner.kind == "enum" {
				kind = "enum-member"
			}
			idx.addOccurrence(Occurrence{
				URI: mf.URI, Span: span, Name: ann.Name, Role: RoleDeclaration,
				Kind: kind, OwnerName: owner.name, FolderURI: folder,
				MetaKey: metaMemberKey(folder, owner.name, ann.Name),
			})
		}
		// Named-type references in all annotations.
		for _, ref := range analysis.DocTypeRefs(doc) {
			if key := genericKeys[ref.Name]; key != "" {
				idx.addOccurrence(Occurrence{
					URI: mf.URI, Span: ref.Span, Name: ref.Name, Role: RoleReference,
					Kind: "generic", FolderURI: folder, MetaKey: key,
				})
				continue
			}
			occ := Occurrence{
				URI: mf.URI, Span: ref.Span, Name: ref.Name, Role: RoleReference,
				IsType: true, FolderURI: folder,
			}
			if env != nil {
				if kind, _, _, _, ok := env.LookupUserTypeDecl(ref.Name); ok && kind != "" {
					mk := mapMetaTypeKind(kind)
					occ.Kind = mk
					occ.MetaKey = metaTypeKey(folder, mk, ref.Name)
					idx.addOccurrence(occ)
					continue
				}
			}
			if e := cat.Lookup(ref.Name); e != nil && (e.Kind == catalog.KindAlias || e.Kind == catalog.KindClass || e.Kind == catalog.KindEnum) {
				occ.Kind = "type"
				if e.Kind == catalog.KindClass {
					occ.Kind = "class"
				} else if e.Kind == catalog.KindEnum {
					occ.Kind = "enum"
				}
				occ.Builtin = e
				idx.addOccurrence(occ)
				continue
			}
			occ.Kind = "type"
			occ.Unresolved = true
			idx.addOccurrence(occ)
		}
	}

	// Meta globals/functions/members from stub statements (definitions only).
	if tree.Root != nil {
		for _, ch := range tree.Root.Children() {
			if ch.Kind != parser.NodeBlock {
				continue
			}
			for _, stmt := range ch.Children() {
				idx.scanMetaStatement(mf, tree, stmt, folder)
			}
		}
	}
}

func (idx *Index) addMetaGeneric(mf MetaFile, doc *luacats.DocBlock, tag luacats.DocTag, gp luacats.GenericParam, genericKeys map[string]string) {
	if gp.Name == "" {
		return
	}
	if _, exists := genericKeys[gp.Name]; exists {
		return
	}
	span := analysis.DocGenericSpan(tag, gp)
	if span.Start == span.End {
		return
	}
	key := metaGenericKey(mf.FolderURI, doc.Span.Start, gp.Name)
	genericKeys[gp.Name] = key
	idx.addOccurrence(Occurrence{
		URI: mf.URI, Span: span, Name: gp.Name, Role: RoleDeclaration,
		Kind: "generic", FolderURI: mf.FolderURI, MetaKey: key,
	})
}

func metaTypeNameSpan(tag luacats.DocTag, name string) source.Span {
	if name == "" {
		return source.Span{}
	}
	idx := strings.Index(tag.Args, name)
	if idx < 0 {
		return source.Span{}
	}
	start := tag.ArgsOffset + idx
	return source.Span{Start: start, End: start + len(name)}
}

func (idx *Index) scanMetaStatement(mf MetaFile, tree *parser.Tree, stmt *parser.Node, folder string) {
	if stmt == nil || tree == nil {
		return
	}
	switch stmt.Kind {
	case parser.NodeFunctionStmt:
		var names []lexer.Token
		lastSep := ""
		pendingSep := ""
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if part.Node.Kind == parser.NodeNameExpr {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						tok := tree.Tokens[toks[0]]
						if tok.Kind == lexer.TokenIdentifier {
							names = append(names, tok)
							lastSep = pendingSep
							pendingSep = ""
						}
					}
				}
				continue
			}
			if part.Token >= 0 {
				tok := tree.Tokens[part.Token]
				if tok.Kind == lexer.TokenOperator && (tok.Text == "." || tok.Text == ":") {
					pendingSep = tok.Text
				}
			}
		}
		if len(names) == 0 {
			return
		}
		if len(names) == 1 {
			tok := names[0]
			idx.addOccurrence(Occurrence{
				URI: mf.URI, Span: tok.Span, Name: tok.Text, Role: RoleDeclaration,
				Kind: "function", FolderURI: folder, MetaKey: metaGlobalKey(folder, tok.Text),
			})
			return
		}
		tok := names[len(names)-1]
		owner := names[0].Text
		kind := "function"
		if lastSep == ":" {
			kind = "method"
		}
		idx.addOccurrence(Occurrence{
			URI: mf.URI, Span: tok.Span, Name: tok.Text, Role: RoleDeclaration,
			Kind: kind, OwnerName: owner, FolderURI: folder,
			MetaKey: metaMemberKey(folder, owner, tok.Text),
		})
	case parser.NodeAssignStmt:
		seenEq := false
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if !seenEq && part.Node.Kind == parser.NodeNameExpr {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						tok := tree.Tokens[toks[0]]
						if tok.Kind == lexer.TokenIdentifier {
							idx.addOccurrence(Occurrence{
								URI: mf.URI, Span: tok.Span, Name: tok.Text, Role: RoleDeclaration,
								Kind: "variable", FolderURI: folder,
								MetaKey: metaGlobalKey(folder, tok.Text),
							})
						}
					}
				}
				continue
			}
			if part.Token >= 0 {
				tok := tree.Tokens[part.Token]
				if tok.Kind == lexer.TokenOperator && tok.Text == "=" {
					seenEq = true
				}
			}
		}
	}
}

// metaDeclMatch finds the meta declaration occurrence matching a TypeInfo
// origin declaration.
func (idx *Index) metaDeclMatch(folder, uri, name string, declSpan source.Span) (Occurrence, bool) {
	if idx == nil || uri == "" {
		return Occurrence{}, false
	}
	idxs := idx.metaByURI[uri]
	var best Occurrence
	found := false
	for _, i := range idxs {
		occ := idx.occurrences[i]
		if occ.Role != RoleDeclaration || occ.Name != name {
			continue
		}
		if folder != "" && occ.FolderURI != folder {
			continue
		}
		if declSpan.Start == declSpan.End || (occ.Span.Start >= declSpan.Start && occ.Span.End <= declSpan.End) ||
			(occ.Span.Start == declSpan.Start && occ.Span.End == declSpan.End) {
			if !found || (occ.Span.End-occ.Span.Start) < (best.Span.End-best.Span.Start) {
				best = occ
				found = true
			}
		}
	}
	if !found {
		// Fallback by name within URI if declaration span is coarse/absent.
		for _, i := range idxs {
			occ := idx.occurrences[i]
			if occ.Role == RoleDeclaration && occ.Name == name && (folder == "" || occ.FolderURI == folder) {
				best, found = occ, true
				break
			}
		}
	}
	return best, found
}

func sortOccurrenceLocations(locs []Location) []Location {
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
