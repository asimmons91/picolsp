package types

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

// CheckOptions configures a single unit type-checking pass.
type CheckOptions struct {
	Tree            *parser.Tree
	Env             *Env // base environment (catalog + meta); cloned per check
	Catalog         *catalog.Catalog
	EmitDiagnostics bool
	OriginKey       func(flatOffset int) string
}

// TokenInfo is the resolved type information for one token start offset.
type TokenInfo struct {
	Type           *Type
	Kind           string // local, parameter, loop-variable, global, function, method, field, builtin, class, alias, enum
	Name           string
	Signature      *Signature
	Signatures     []*Signature
	Doc            *luacats.DocBlock
	DocSummary     string
	Deprecated     bool
	DeprecatedText string
	DeclSpan       source.Span // flat in unit unless DeclURI set
	DeclURI        string
	Builtin        bool
	CatalogEntry   string
	TypeDeclKind   string
	TypeDeclDoc    string
	GlobalDef      *GlobalDef
	TypedReceiver  bool // field came from a closed/annotated receiver type
	Env            *Env // environment to resolve class/alias/enum fields for hover
}

// Result is the immutable type-checking output for one unit pass.
type Result struct {
	Tree            *parser.Tree
	Env             *Env
	Diagnostics     []Diagnostic
	ExprTypes       map[*parser.Node]*Type
	TokenInfos      map[int]*TokenInfo
	BindingTypes    map[int]*Type
	BindingSigs     map[int][]*Signature
	GlobalTypes     map[string]*Type
	ReceiverTypes   map[int]*Type      // keyed by . or : trigger token start
	CallResolutions map[int]*Signature // keyed by call open-paren token start
	Directives      []DirectiveSpec
}

// TypeAt returns token info at a flat token start offset.
func (r *Result) TypeAt(start int) *TokenInfo {
	if r == nil || r.TokenInfos == nil {
		return nil
	}
	return r.TokenInfos[start]
}

// ExprType returns the inferred type of an expression node.
func (r *Result) ExprType(n *parser.Node) *Type {
	if r == nil || r.ExprTypes == nil || n == nil {
		return nil
	}
	return r.ExprTypes[n]
}

// ReceiverType returns the receiver type recorded for a . or : trigger.
func (r *Result) ReceiverType(triggerPos int) *Type {
	if r == nil || r.ReceiverTypes == nil {
		return nil
	}
	return r.ReceiverTypes[triggerPos]
}

// ReceiverMembers enumerates typed members for a receiver trigger position.
func (r *Result) ReceiverMembers(triggerPos int) ([]Member, bool) {
	t := r.ReceiverType(triggerPos)
	if t == nil {
		return nil, false
	}
	return EnumerateMembers(t, r.Env)
}

// BindingType returns the declared/inferred type for a binding name token start.
func (r *Result) BindingType(declStart int) *Type {
	if r == nil {
		return nil
	}
	if t, ok := r.BindingTypes[declStart]; ok {
		return t
	}
	return nil
}

// BindingSignatures returns signatures attached to a binding declaration.
func (r *Result) BindingSignatures(declStart int) []*Signature {
	if r == nil {
		return nil
	}
	return r.BindingSigs[declStart]
}

// GlobalType returns the inferred type of a unit global.
// ResolvedCallAt returns the chosen call signature at an open-paren token start.
func (r *Result) ResolvedCallAt(openParenStart int) *Signature {
	if r == nil || r.CallResolutions == nil {
		return nil
	}
	return r.CallResolutions[openParenStart]
}

func (r *Result) GlobalType(name string) *Type {
	if r == nil {
		return nil
	}
	return r.GlobalTypes[name]
}

// --- scopes and symbols ---

type VarSymbol struct {
	Name           string
	Type           *Type
	CastType       *Type
	NarrowedBase   *Type
	IsGlobal       bool
	IsLocal        bool
	IsFunction     bool
	IsMethod       bool
	Kind           string
	NameSpan       source.Span
	FullSpan       source.Span
	VisibleFrom    int
	Order          int
	Doc            *DocInfo
	Signature      *Signature
	Signatures     []*Signature
	Deprecated     bool
	DeprecatedText string
	ImplicitSelf   bool
	Dynamic        bool
	ExplicitType   bool
	Inferred       bool
	Uninitialized  bool
	Declared       bool
	URI            string // non-empty for meta/catalog-origin globals
	BindingStart   int
}

func (v *VarSymbol) setCast(t *Type) { v.CastType = t }
func (v *VarSymbol) effectiveType() *Type {
	if v == nil {
		return Any()
	}
	if v.CastType != nil {
		return v.CastType
	}
	if v.Type == nil {
		return Unknown()
	}
	return v.Type
}

type scopeNode struct {
	parent  *scopeNode
	span    source.Span
	vars    []*VarSymbol
	funcCtx *funcCtx
}

func (s *scopeNode) lookup(name string, offset int) *VarSymbol {
	for sc := s; sc != nil; sc = sc.parent {
		var best *VarSymbol
		for i := len(sc.vars) - 1; i >= 0; i-- {
			v := sc.vars[i]
			if v.Name != name || !v.IsLocal {
				continue
			}
			if v.VisibleFrom >= 0 && v.VisibleFrom > offset {
				continue
			}
			best = v
			break
		}
		if best != nil {
			return best
		}
	}
	return nil
}

func (s *scopeNode) addLocal(v *VarSymbol) {
	if s == nil || v == nil {
		return
	}
	s.vars = append(s.vars, v)
}

type funcCtx struct {
	sym             *VarSymbol
	sig             *Signature
	overloads       []*Signature
	typeParams      map[string]*TypeParam
	varargType      *Type
	expectedReturns []*Type
	returnSpans     []source.Span
	returnAnnotated bool
	returnLists     [][]*Type
	inferredVararg  bool
	node            *parser.Node
	inferring       bool
	doc             *DocInfo
}

type checker struct {
	opts                     CheckOptions
	tree                     *parser.Tree
	flat                     []byte
	env                      *Env
	res                      *Result
	attached                 map[int]*luacats.DocBlock
	docInfos                 map[int]*DocInfo
	allInfos                 []*DocInfo
	globals                  map[string]*VarSymbol
	scopes                   []*scopeNode
	rootScope                *scopeNode
	casts                    []CastSpec
	castIdx                  int
	emit                     bool
	diags                    []Diagnostic
	curFunc                  *funcCtx
	stmtSignatures           map[*parser.Node]*Signature
	order                    int
	suppression              *SuppressionIndex
	metaCasts                map[string]*Type
	branch                   *branchGuard
	suppressUnknownFieldRead bool
}

// Check runs type checking over a single flat unit tree.
func Check(opts CheckOptions) *Result {
	cat := opts.Catalog
	if cat == nil {
		cat = catalog.Default()
	}
	base := opts.Env
	if base == nil {
		base = newCatalogEnv(cat)
	}
	c := &checker{
		opts: opts, tree: opts.Tree, flat: nil, env: base.Clone(),
		emit: opts.EmitDiagnostics, globals: map[string]*VarSymbol{},
		stmtSignatures: map[*parser.Node]*Signature{},
		metaCasts:      map[string]*Type{},
	}
	if c.tree != nil {
		c.flat = c.tree.Source
	}
	c.res = &Result{
		Tree: c.tree, Env: c.env,
		ExprTypes: map[*parser.Node]*Type{}, TokenInfos: map[int]*TokenInfo{},
		BindingTypes: map[int]*Type{}, BindingSigs: map[int][]*Signature{},
		GlobalTypes: map[string]*Type{}, ReceiverTypes: map[int]*Type{},
		CallResolutions: map[int]*Signature{},
	}
	if c.tree == nil {
		return c.res
	}
	c.attached, _, c.docInfos, c.allInfos = ScanDocBlocks(c.tree)
	for _, info := range c.allInfos {
		for _, md := range info.Malformed {
			c.addDiag(md.Code, md.Message, md.Span)
		}
		for _, d := range info.Directives {
			dd := d
			dd.Line = c.tree.Lines.Line(d.Offset)
			c.res.Directives = append(c.res.Directives, dd)
		}
		for _, cs := range info.Casts {
			c.casts = append(c.casts, cs)
		}
	}
	sort.SliceStable(c.casts, func(i, j int) bool { return c.casts[i].Offset < c.casts[j].Offset })
	c.suppression = NewSuppressionIndexWithOrigin(c.flat, c.res.Directives, opts.OriginKey)
	c.mergeInlineTypes()
	c.precollectGlobals()
	// Prepass without diagnostics infers unannotated global return types so
	// forward calls see inferred results. It runs against an isolated clone of
	// the unit environment and globals so type-shape mutations from inference
	// do not leak into the diagnostic pass; only inferred function signatures
	// are carried back.
	if opts.EmitDiagnostics && c.hasUnannotatedGlobalFunction() {
		c.runInferencePrepass()
	}
	c.resetPassState()
	c.runPass(true)
	c.finishDirectives()
	c.res.Diagnostics = c.filterDiagnostics(c.diags)
	c.res.Env = c.env
	c.res.GlobalTypes = map[string]*Type{}
	for name, sym := range c.globals {
		c.res.GlobalTypes[name] = sym.effectiveType()
	}
	return c.res
}

func (c *checker) runPass(emit bool) {
	if c.tree == nil || c.tree.Root == nil {
		return
	}
	var rootBlock *parser.Node
	for _, ch := range c.tree.Root.Children() {
		if ch.Kind == parser.NodeBlock {
			rootBlock = ch
			break
		}
	}
	if rootBlock == nil {
		return
	}
	root := &scopeNode{span: source.Span{Start: 0, End: len(c.flat)}}
	c.scopes = []*scopeNode{root}
	c.rootScope = root
	c.walkBlock(rootBlock, root)
}

func (c *checker) runInferencePrepass() {
	c.runIsolatedInferencePrepass()
}

func (c *checker) resetPassState() {
	c.scopes = nil
	c.castIdx = 0
	c.curFunc = nil
	c.rootScope = nil
	c.res.ExprTypes = map[*parser.Node]*Type{}
	c.res.TokenInfos = map[int]*TokenInfo{}
	c.res.BindingTypes = map[int]*Type{}
	c.res.BindingSigs = map[int][]*Signature{}
	c.res.ReceiverTypes = map[int]*Type{}
	c.res.CallResolutions = map[int]*Signature{}
	c.metaCasts = map[string]*Type{}
	c.branch = nil
}

func (c *checker) resetTransient() {
	for _, sym := range c.globals {
		sym.CastType = nil
		sym.Dynamic = false
	}
}

func signatureMayNeedReturnInference(sig *Signature) bool {
	if sig == nil {
		return false
	}
	// Partial annotations (fewer returns than returned positions) still need
	// body inference for the remaining positions, so the prepass covers all
	// fixed-return signatures as well as fully unannotated ones.
	return !sig.ReturnAnnotated || !sig.VarargReturns
}

func (c *checker) hasUnannotatedGlobalFunction() bool {
	for _, sym := range c.globals {
		if sym.IsFunction && signatureMayNeedReturnInference(sym.Signature) {
			return true
		}
	}
	return false
}

func (c *checker) addDiag(code, msg string, span source.Span, related ...Related) {
	if !c.emit {
		return
	}
	if c.tree != nil && c.tree.InErrorRegion(span.Start) {
		return
	}
	c.diags = append(c.diags, Diagnostic{Code: code, Message: msg, Span: span, Related: related, Flat: true})
}

func (c *checker) addDiagURI(code, msg string, span source.Span, uri string, related ...Related) {
	if !c.emit {
		return
	}
	c.diags = append(c.diags, Diagnostic{Code: code, Message: msg, Span: span, URI: uri, Related: related})
}

func (c *checker) filterDiagnostics(in []Diagnostic) []Diagnostic {
	var out []Diagnostic
	seen := map[string]bool{}
	for _, d := range in {
		if d.URI == "" && c.suppression != nil && c.suppression.Suppressed(d.Code, d.Span.Start) {
			continue
		}
		key := d.URI + "\x00" + d.Code + "\x00" + d.Message + "\x00" + itoaSpan(d.Span)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.URI != b.URI {
			return a.URI < b.URI
		}
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
	return out
}

func itoaSpan(sp source.Span) string {
	return fmt.Sprintf("%d:%d", sp.Start, sp.End)
}

func (c *checker) finishDirectives() {
	// Any cast directive not consumed before a statement is still validated.
	for ; c.castIdx < len(c.casts); c.castIdx++ {
		c.applyCast(c.casts[c.castIdx], c.rootScope)
	}
}

// --- inline type declarations ---

type inlineDecl struct {
	info     *DocInfo
	class    luacats.ClassAnnotation
	alias    luacats.AliasAnnotation
	enum     luacats.EnumAnnotation
	kind     string
	name     string
	span     source.Span
	fields   []FieldSpec
	generics []luacats.GenericParam
}

func (c *checker) mergeInlineTypes() {
	var decls []inlineDecl
	for _, info := range c.allInfos {
		for ci, cl := range info.Classes {
			fields := info.Fields
			if ci < len(info.ClassFields) {
				fields = info.ClassFields[ci]
			}
			span := classTagSpan(info, cl.Name)
			if ci < len(info.ClassSpans) {
				span = info.ClassSpans[ci]
			}
			decls = append(decls, inlineDecl{
				info: info, kind: "class", name: cl.Name, class: cl,
				span: span, fields: fields, generics: info.Generics,
			})
		}
		for ai, al := range info.Aliases {
			span := aliasTagSpan(info, al.Name)
			if ai < len(info.AliasSpans) {
				span = info.AliasSpans[ai]
			}
			decls = append(decls, inlineDecl{
				info: info, kind: "alias", name: al.Name, alias: al,
				span: span, generics: info.Generics,
			})
		}
		for ei, en := range info.Enums {
			fields := info.Fields
			if ei < len(info.EnumFields) {
				fields = info.EnumFields[ei]
			}
			span := enumTagSpan(info, en.Name)
			if ei < len(info.EnumSpans) {
				span = info.EnumSpans[ei]
			}
			decls = append(decls, inlineDecl{
				info: info, kind: "enum", name: en.Name, enum: en,
				span: span, fields: fields,
			})
		}
	}
	// Placeholders first.
	for _, d := range decls {
		switch d.kind {
		case "class":
			if _, ok := c.env.Classes[d.name]; !ok {
				cd := &ClassDef{
					Name: d.name, Fields: map[string]*Field{}, Origin: d.span,
					OriginURI: "", Layer: LayerInline,
				}
				if d.info.Doc != nil {
					cd.Doc = d.info.Doc.Summary()
					cd.DocBlock = d.info.Doc
				}
				c.env.Classes[d.name] = cd
			}
		case "alias":
			if _, ok := c.env.Aliases[d.name]; !ok {
				ad := &AliasDef{Name: d.name, Origin: d.span, Layer: LayerInline}
				if d.info.Doc != nil {
					ad.Doc = d.info.Doc.Summary()
				}
				c.env.Aliases[d.name] = ad
			}
		case "enum":
			if _, ok := c.env.Enums[d.name]; !ok {
				ed := &EnumDef{Name: d.name, Values: map[string]*Type{}, ValueOrigins: map[string]source.Span{}, ValueOriginURIs: map[string]string{}, ValueDocs: map[string]string{}, Origin: d.span, Layer: LayerInline}
				if d.info.Doc != nil {
					ed.Doc = d.info.Doc.Summary()
				}
				c.env.Enums[d.name] = ed
			}
		}
	}
	for _, d := range decls {
		c.mergeInlineDecl(d)
	}
	// Resolve parents after all classes exist.
	for _, cd := range c.env.Classes {
		if cd.Parent == nil && cd.ParentName != "" {
			if p := c.env.Classes[cd.ParentName]; p != nil {
				cd.Parent = p
			}
		}
	}
}

func (c *checker) mergeInlineDecl(d inlineDecl) {
	var unresolved []string
	switch d.kind {
	case "class":
		cd := c.env.Classes[d.name]
		if cd == nil {
			return
		}
		params := reuseGenericParams(&cd.Generics, genericParams(mergeClassGenerics(d.class, d.generics), c.env, &unresolved))
		if d.class.Parent != "" {
			if cd.ParentName == "" {
				cd.ParentName = d.class.Parent
				if p := c.env.Classes[d.class.Parent]; p != nil {
					cd.Parent = p
				} else {
					cd.Parent = nil
					if !isPrimitiveName(d.class.Parent) {
						unresolved = append(unresolved, d.class.Parent)
					}
				}
			} else if cd.ParentName != d.class.Parent {
				rel := []Related{{URI: cd.OriginURI, Span: cd.Origin, Message: "Previous class declaration"}}
				c.addDiag("type-declaration-conflict",
					"Conflicting parent for class '"+d.name+"': '"+cd.ParentName+"' vs '"+d.class.Parent+"'", d.span, rel...)
				cd.ParentName = d.class.Parent
				if p := c.env.Classes[d.class.Parent]; p != nil {
					cd.Parent = p
				} else {
					cd.Parent = nil
					if !isPrimitiveName(d.class.Parent) {
						unresolved = append(unresolved, d.class.Parent)
					}
				}
			}
		}
		for _, fs := range d.fields {
			if fs.Ann.Indexer {
				key, u1 := resolveTypeExprDiag(fs.Ann.Key, c.env, paramMap(params))
				val, u2 := resolveTypeExprDiag(fs.Ann.Type, c.env, paramMap(params))
				for _, un := range append(u1, u2...) {
					c.addDiag("malformed-annotation", "Unresolved type name '"+un+"' in annotation", fs.Span)
				}
				if cd.Indexer != nil && (TypeKey(cd.Indexer.Key) != TypeKey(key) || TypeKey(cd.Indexer.Value) != TypeKey(val)) {
					rel := []Related{}
					if cd.OriginURI != "" || cd.Origin.Start != cd.Origin.End {
						rel = append(rel, Related{URI: cd.OriginURI, Span: cd.Origin, Message: "Previous class declaration"})
					}
					c.addDiag("type-declaration-conflict",
						"Conflicting indexer type on class '"+d.name+"'", fs.Span, rel...)
				}
				cd.Indexer = &Indexer{Key: key, Value: val}
				continue
			}
			ft, u := resolveTypeExprDiag(fs.Ann.Type, c.env, paramMap(params))
			for _, un := range u {
				c.addDiag("malformed-annotation", "Unresolved type name '"+un+"' in annotation", fs.Span)
			}
			field := &Field{
				Name: fs.Ann.Name, Type: ft, Optional: fs.Ann.Optional,
				Origin: fs.Span, OriginURI: "", Doc: fs.Ann.Description,
			}
			if existing := cd.Fields[fs.Ann.Name]; existing != nil {
				if TypeKey(existing.Type) != TypeKey(field.Type) || existing.Optional != field.Optional {
					rel := []Related{{URI: existing.OriginURI, Span: existing.Origin, Message: "Previous field declaration"}}
					c.addDiag("type-declaration-conflict",
						"Conflicting type for field '"+fs.Ann.Name+"' on class '"+d.name+"': "+existing.Type.String()+" vs "+field.Type.String(),
						fs.Span, rel...)
					*existing = *field
				}
				continue
			}
			cd.Fields[field.Name] = field
			cd.FieldOrder = append(cd.FieldOrder, field.Name)
		}
		if cd.Layer != LayerInline && len(d.fields) == 0 {
			// Existing meta/catalog class extension is silent when no conflicts.
		}
	case "alias":
		ad := c.env.Aliases[d.name]
		if ad == nil {
			return
		}
		params := reuseGenericParams(&ad.Generics, genericParams(d.generics, c.env, &unresolved))
		target, u := resolveTypeExprDiag(d.alias.Type, c.env, paramMap(params))
		unresolved = append(unresolved, u...)
		if ad.Target == nil {
			ad.Target = target
			ad.TargetExpr = d.alias.Type
			if ad.OriginURI == "" && ad.Origin == (source.Span{}) {
				ad.Origin = d.span
				ad.Layer = LayerInline
			}
		} else if TypeKey(ad.Target) != TypeKey(target) {
			rel := []Related{{URI: ad.OriginURI, Span: ad.Origin, Message: "Previous alias declaration"}}
			c.addDiag("type-declaration-conflict",
				"Conflicting redefinition of alias '"+d.name+"': "+ad.Target.String()+" vs "+target.String(), d.span, rel...)
			// Higher/later declarations win on conflict.
			ad.Target = target
			ad.TargetExpr = d.alias.Type
			ad.Origin = d.span
			ad.OriginURI = ""
			ad.Layer = LayerInline
		}
		if d.info.Doc != nil && ad.Doc == "" {
			ad.Doc = d.info.Doc.Summary()
		}
	case "enum":
		ed := c.env.Enums[d.name]
		if ed == nil {
			return
		}
		if d.enum.ValueType != nil {
			vt, u := resolveTypeExprDiag(d.enum.ValueType, c.env, nil)
			unresolved = append(unresolved, u...)
			if ed.Underlying == nil {
				ed.Underlying = vt
				ed.UnderlyingExplicit = true
				if ed.OriginURI == "" && ed.Origin == (source.Span{}) {
					ed.Origin = d.span
					ed.Layer = LayerInline
				}
			} else if TypeKey(ed.Underlying) != TypeKey(vt) {
				rel := []Related{{URI: ed.OriginURI, Span: ed.Origin, Message: "Previous enum declaration"}}
				c.addDiag("type-declaration-conflict",
					"Conflicting value type for enum '"+d.name+"': "+ed.Underlying.String()+" vs "+vt.String(), d.span, rel...)
				ed.Underlying = vt
				ed.UnderlyingExplicit = true
			}
		}
		if ed.ValueOrigins == nil {
			ed.ValueOrigins = map[string]source.Span{}
		}
		if ed.ValueOriginURIs == nil {
			ed.ValueOriginURIs = map[string]string{}
		}
		if ed.ValueDocs == nil {
			ed.ValueDocs = map[string]string{}
		}
		for _, fs := range d.fields {
			if fs.Ann.Indexer || fs.Ann.Name == "" {
				continue
			}
			ft, u := resolveTypeExprDiag(fs.Ann.Type, c.env, nil)
			for _, un := range u {
				c.addDiag("malformed-annotation", "Unresolved type name '"+un+"' in annotation", fs.Span)
			}
			if existing := ed.Values[fs.Ann.Name]; existing != nil {
				if TypeKey(existing) != TypeKey(ft) {
					rel := []Related{}
					if ed.OriginURI != "" || ed.Origin.Start != ed.Origin.End {
						rel = append(rel, Related{URI: ed.OriginURI, Span: ed.Origin, Message: "Previous enum declaration"})
					}
					c.addDiag("type-declaration-conflict",
						"Conflicting value for enum '"+d.name+"' member '"+fs.Ann.Name+"'", fs.Span, rel...)
					ed.Values[fs.Ann.Name] = ft
					ed.ValueOrigins[fs.Ann.Name] = fs.Span
					ed.ValueOriginURIs[fs.Ann.Name] = ""
				}
				if fs.Ann.Description != "" {
					ed.ValueDocs[fs.Ann.Name] = fs.Ann.Description
				}
				continue
			}
			ed.Values[fs.Ann.Name] = ft
			ed.ValueOrigins[fs.Ann.Name] = fs.Span
			ed.ValueOriginURIs[fs.Ann.Name] = ""
			if fs.Ann.Description != "" {
				ed.ValueDocs[fs.Ann.Name] = fs.Ann.Description
			}
			ed.ValueOrder = append(ed.ValueOrder, fs.Ann.Name)
		}
	}
	for _, name := range unresolved {
		c.addDiag("malformed-annotation", "Unresolved type name '"+name+"' in annotation", d.span)
	}
}

// --- precollect globals ---

func (c *checker) ensureGlobal(name string) *VarSymbol {
	if sym, ok := c.globals[name]; ok {
		return sym
	}
	sym := &VarSymbol{Name: name, Type: Unknown(), IsGlobal: true, Kind: "global", VisibleFrom: -1}
	sym.Order = c.order
	c.order++
	c.globals[name] = sym
	return sym
}

func (c *checker) precollectGlobals() {
	if c.tree == nil || c.tree.Root == nil {
		return
	}
	for _, ch := range c.tree.Root.Children() {
		if ch.Kind == parser.NodeBlock {
			c.precollectBlock(ch, map[string]bool{})
			break
		}
	}
}

func cloneLocalNames(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *checker) precollectBlock(block *parser.Node, locals map[string]bool) {
	if block == nil {
		return
	}
	for _, stmt := range block.Children() {
		c.precollectStmt(stmt, locals)
	}
}

func (c *checker) precollectParams(paramsNode *parser.Node, locals map[string]bool) {
	for _, p := range fnParamsFromNode(c.tree, paramsNode) {
		if !p.Vararg {
			locals[p.Name] = true
		}
	}
}

func (c *checker) predeclareFunctionChain(docInfo *DocInfo, stmt *parser.Node, names []string, paramsNode *parser.Node, lastSep string, baseIsLocal bool) {
	if len(names) < 2 || baseIsLocal {
		return
	}
	var ownerType *Type
	if cd := c.env.Classes[names[0]]; cd != nil {
		ownerType = NamedClass(cd)
	} else if sym := c.lookupGlobal(names[0]); sym != nil && sym.Type != nil {
		ownerType = sym.Type
	} else if gd := c.lookupEnvGlobal(names[0]); gd != nil {
		ownerType = gd.Type
	}
	if ownerType == nil || ownerType.IsAnyLike() || ownerType.Dynamic {
		return
	}
	nameSpan := stmtNameSpan(c.tree, stmt)
	for _, seg := range names[1 : len(names)-1] {
		ownerType = expandForOp(ownerType)
		if ownerType.Kind != KindClass && ownerType.Kind != KindTable {
			return
		}
		f := directFieldOf(ownerType, seg)
		if f == nil {
			child := NewShape(true)
			c.setFieldOnType(ownerType, seg, child, FieldMeta{Origin: nameSpan})
			ownerType = child
			continue
		}
		ownerType = f.Type
		if ownerType == nil {
			return
		}
	}
	if ownerType == nil || ownerType.IsAnyLike() || ownerType.Dynamic {
		return
	}
	fieldName := names[len(names)-1]
	if directFieldOf(ownerType, fieldName) != nil {
		return
	}
	sig := BuildSignature(docInfo, fnParamsFromNode(c.tree, paramsNode), c.env, stmt.Span, "", func(code, msg string, span source.Span) {})
	if !sig.ReturnAnnotated {
		sig.ReturnsPending = true
	}
	isMethod := lastSep == ":"
	if isMethod {
		prependImplicitSelf(sig, ownerType)
	} else {
		applyInferredSelfType(sig, concreteSelfType(ownerType), docInfo)
	}
	fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigWithOverloads(sig)}}
	c.setFieldOnType(ownerType, fieldName, fnType, FieldMeta{
		Origin: nameSpan, Method: isMethod, Doc: docSummary(docInfo),
		Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
	})
}

func (c *checker) precollectStmt(stmt *parser.Node, locals map[string]bool) {
	if stmt == nil {
		return
	}
	docInfo := DocForNode(c.tree, c.attached, c.docInfos, stmt)
	switch stmt.Kind {
	case parser.NodeLocalDeclStmt:
		names, rhs := plainDeclTargets(c.tree, stmt)
		for _, r := range rhs {
			c.precollectExpr(r, locals)
		}
		for _, n := range names {
			if n.name != "" {
				locals[n.name] = true
			}
		}
	case parser.NodeLocalFunctionStmt:
		names, paramsNode := functionStmtHeader(c.tree, stmt)
		var body *parser.Node
		for _, p := range stmt.Parts {
			if p.Node != nil && p.Node.Kind == parser.NodeBlock {
				body = p.Node
				break
			}
		}
		if len(names) == 1 {
			locals[names[0]] = true
		}
		child := cloneLocalNames(locals)
		c.precollectParams(paramsNode, child)
		c.precollectBlock(body, child)
	case parser.NodeFunctionStmt:
		names, paramsNode, lastSep := functionStmtHeaderWithSep(c.tree, stmt)
		var body *parser.Node
		for _, p := range stmt.Parts {
			if p.Node != nil && p.Node.Kind == parser.NodeBlock {
				body = p.Node
				break
			}
		}
		nameSpan := stmtNameSpan(c.tree, stmt)
		if len(names) == 1 {
			name := names[0]
			if !locals[name] {
				sym := c.ensureGlobal(name)
				sym.IsFunction = true
				sym.IsMethod = false
				sym.Kind = "function"
				sym.NameSpan = nameSpan
				sym.FullSpan = stmt.Span
				sym.Declared = true
				sym.BindingStart = nameSpan.Start
				if docInfo != nil {
					sym.Doc = docInfo
					sym.Deprecated = docInfo.Deprecated
					sym.DeprecatedText = docInfo.DeprecatedText
				}
				sig := BuildSignature(docInfo, fnParamsFromNode(c.tree, paramsNode), c.env, stmt.Span, "", func(code, msg string, span source.Span) {
					c.addDiag(code, msg, span)
				})
				if docInfo != nil && docInfo.Deprecated {
					sig.Deprecated = true
					sig.DeprecatedText = docInfo.DeprecatedText
				}
				sym.Signature = sig
				sym.Signatures = sigWithOverloads(sig)
				sym.Type = &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sym.Signatures}}
				c.stmtSignatures[stmt] = sig
				c.recordBinding(sym)
			}
		} else if len(names) > 1 {
			baseName := names[0]
			if !locals[baseName] && c.lookupEnvGlobal(baseName) == nil {
				c.ensureGlobal(baseName)
			}
			c.predeclareFunctionChain(docInfo, stmt, names, paramsNode, lastSep, locals[baseName])
		}
		child := cloneLocalNames(locals)
		c.precollectParams(paramsNode, child)
		c.precollectBlock(body, child)
	case parser.NodeAssignStmt:
		targets, rhs := assignParts(c.tree, stmt)
		for ti, t := range targets {
			if t != nil && t.Kind == parser.NodeNameExpr {
				idx := FirstTokenIdx(c.tree, t)
				if idx >= 0 {
					tok := c.tree.Tokens[idx]
					if tok.Kind == lexer.TokenIdentifier && !locals[tok.Text] {
						sym := c.ensureGlobal(tok.Text)
						if sym.NameSpan.Start == sym.NameSpan.End {
							sym.NameSpan = tok.Span
							sym.FullSpan = stmt.Span
							sym.BindingStart = tok.Span.Start
						}
						var rhsNode *parser.Node
						if ti < len(rhs) {
							rhsNode = rhs[ti]
						} else if len(rhs) > 0 {
							rhsNode = rhs[len(rhs)-1]
						}
						if docInfo != nil {
							if sym.Doc == nil {
								sym.Doc = docInfo
							}
							if docInfo.Deprecated {
								sym.Deprecated = true
								sym.DeprecatedText = docInfo.DeprecatedText
							}
							if docInfo.HasType || len(docInfo.Classes) > 0 || len(docInfo.Enums) > 0 {
								typ := c.declTypeForDoc(sym, docInfo, rhs, ti, false)
								if typ != nil {
									sym.Type = typ
									sym.ExplicitType = true
								}
							} else if rhsNode != nil && rhsNode.Kind == parser.NodeFunctionExpr &&
								(len(docInfo.Params) > 0 || len(docInfo.Returns) > 0 || docInfo.Vararg != nil || len(docInfo.Overloads) > 0 || len(docInfo.Generics) > 0) {
								sig := BuildSignature(docInfo, fnParamsFromNode(c.tree, functionExprParamsNode(rhsNode)), c.env, rhsNode.Span, "", func(code, msg string, span source.Span) {})
								if docInfo.Deprecated {
									sig.Deprecated = true
									sig.DeprecatedText = docInfo.DeprecatedText
								}
								if !sig.ReturnAnnotated {
									sig.ReturnsPending = true
								}
								sym.Signature = sig
								sym.Signatures = sigWithOverloads(sig)
								sym.Type = &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sym.Signatures}}
								sym.IsFunction = true
								sym.Kind = "function"
							}
						}
						if sym.Kind == "" {
							sym.Kind = "global"
						}
					}
				}
			} else if t != nil && (t.Kind == parser.NodeFieldExpr || t.Kind == parser.NodeIndexExpr) {
				// Base variable of an assignment chain may create a global.
				if base := baseNameNode(t); base != nil {
					if idx := FirstTokenIdx(c.tree, base); idx >= 0 {
						tok := c.tree.Tokens[idx]
						if tok.Kind == lexer.TokenIdentifier && !locals[tok.Text] && c.lookupEnvGlobal(tok.Text) == nil {
							c.ensureGlobal(tok.Text)
						}
					}
				}
			}
			if t != nil {
				c.precollectExpr(t, locals)
			}
		}
		for _, r := range rhs {
			c.precollectExpr(r, locals)
		}
	case parser.NodeCompoundAssignStmt:
		children := stmt.Children()
		if len(children) > 0 {
			t := children[0]
			if t.Kind == parser.NodeNameExpr {
				if idx := FirstTokenIdx(c.tree, t); idx >= 0 {
					tok := c.tree.Tokens[idx]
					if tok.Kind == lexer.TokenIdentifier && !locals[tok.Text] {
						c.ensureGlobal(tok.Text)
					}
				}
			} else if base := baseNameNode(t); base != nil {
				if idx := FirstTokenIdx(c.tree, base); idx >= 0 {
					tok := c.tree.Tokens[idx]
					if tok.Kind == lexer.TokenIdentifier && !locals[tok.Text] && c.lookupEnvGlobal(tok.Text) == nil {
						c.ensureGlobal(tok.Text)
					}
				}
			}
		}
		for _, ch := range stmt.Children() {
			c.precollectExpr(ch, locals)
		}
	case parser.NodeIfStmt, parser.NodeShorthandIfStmt, parser.NodeWhileStmt, parser.NodeShorthandWhileStmt, parser.NodeDoStmt:
		for _, part := range stmt.Parts {
			if part.Node == nil {
				continue
			}
			if part.Node.Kind == parser.NodeBlock {
				c.precollectBlock(part.Node, cloneLocalNames(locals))
			} else {
				c.precollectExpr(part.Node, locals)
			}
		}
	case parser.NodeNumericForStmt:
		var body *parser.Node
		var varName string
		seenEq := false
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if part.Node.Kind == parser.NodeBlock {
					body = part.Node
				} else if part.Node.Kind == parser.NodeNameExpr && !seenEq && varName == "" {
					if idx := FirstTokenIdx(c.tree, part.Node); idx >= 0 {
						varName = c.tree.Tokens[idx].Text
					}
				} else {
					c.precollectExpr(part.Node, locals)
				}
			} else if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "=" {
				seenEq = true
			}
		}
		child := cloneLocalNames(locals)
		if varName != "" {
			child[varName] = true
		}
		c.precollectBlock(body, child)
	case parser.NodeGenericForStmt:
		var body *parser.Node
		seenIn := false
		child := cloneLocalNames(locals)
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if part.Node.Kind == parser.NodeBlock {
					if body == nil {
						body = part.Node
					}
				} else if part.Node.Kind == parser.NodeNameExpr && !seenIn {
					if idx := FirstTokenIdx(c.tree, part.Node); idx >= 0 {
						child[c.tree.Tokens[idx].Text] = true
					}
				} else {
					c.precollectExpr(part.Node, locals)
				}
			} else if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "in" {
				seenIn = true
			}
		}
		c.precollectBlock(body, child)
	case parser.NodeRepeatStmt:
		var body *parser.Node
		seenUntil := false
		child := cloneLocalNames(locals)
		var cond *parser.Node
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if part.Node.Kind == parser.NodeBlock && !seenUntil {
					body = part.Node
				} else if seenUntil {
					cond = part.Node
				}
			} else if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "until" {
				seenUntil = true
			}
		}
		c.precollectBlock(body, child)
		c.precollectExpr(cond, child)
	default:
		for _, ch := range stmt.Children() {
			if ch.Kind == parser.NodeBlock {
				c.precollectBlock(ch, cloneLocalNames(locals))
			} else {
				c.precollectExpr(ch, locals)
			}
		}
	}
}

func (c *checker) precollectExpr(expr *parser.Node, locals map[string]bool) {
	if expr == nil {
		return
	}
	if expr.Kind == parser.NodeFunctionExpr {
		var paramsNode, body *parser.Node
		for _, ch := range expr.Children() {
			if ch.Kind == parser.NodeFunctionParams {
				paramsNode = ch
			} else if ch.Kind == parser.NodeBlock && body == nil {
				body = ch
			}
		}
		child := cloneLocalNames(locals)
		c.precollectParams(paramsNode, child)
		c.precollectBlock(body, child)
		return
	}
	for _, ch := range expr.Children() {
		c.precollectExpr(ch, locals)
	}
}

func baseNameNode(n *parser.Node) *parser.Node {
	for n != nil {
		switch n.Kind {
		case parser.NodeNameExpr:
			return n
		case parser.NodeFieldExpr, parser.NodeIndexExpr, parser.NodeMethodCallExpr, parser.NodeCallExpr:
			ch := n.Children()
			if len(ch) == 0 {
				return nil
			}
			n = ch[0]
		default:
			return nil
		}
	}
	return nil
}

func assignParts(tree *parser.Tree, stmt *parser.Node) ([]*parser.Node, []*parser.Node) {
	var targets, rhs []*parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if !seenEq {
				targets = append(targets, part.Node)
			} else {
				rhs = append(rhs, part.Node)
			}
			continue
		}
		if part.Token >= 0 && tree.Tokens[part.Token].Kind == lexer.TokenOperator && tree.Tokens[part.Token].Text == "=" {
			seenEq = true
		}
	}
	return targets, rhs
}

func (c *checker) declTypeForDoc(sym *VarSymbol, doc *DocInfo, rhs []*parser.Node, rhsIndex int, emit bool) *Type {
	if doc == nil {
		return nil
	}
	if doc.HasType {
		t, unresolved := resolveTypeExprDiag(doc.TypeExpr, c.env, c.activeTypeParams())
		c.ownTypeShapes(t)
		span := doc.Span
		if doc.TypeSpan.Start != 0 || doc.TypeSpan.End != 0 {
			span = doc.TypeSpan
		}
		if emit {
			for _, u := range unresolved {
				c.addDiag("malformed-annotation", "Unresolved type name '"+u+"' in @type annotation", span)
			}
		}
		return t
	}
	if len(doc.Classes) > 0 {
		name := doc.Classes[0].Name
		if cd := c.env.Classes[name]; cd != nil {
			return NamedClass(cd)
		}
	}
	if len(doc.Enums) > 0 {
		ed := c.env.Enums[doc.Enums[0].Name]
		if ed != nil {
			return c.enumTableType(ed, rhs, rhsIndex, doc.Span)
		}
	}
	return nil
}

func (c *checker) enumTableType(ed *EnumDef, rhs []*parser.Node, rhsIndex int, span source.Span) *Type {
	c.guardEnum(ed)
	if rhsIndex < len(rhs) && rhs[rhsIndex] != nil && rhs[rhsIndex].Kind == parser.NodeTableExpr {
		values, order, origins := extractTableConstants(c.tree, rhs[rhsIndex])
		if len(order) > 0 {
			if ed.ValueOrigins == nil {
				ed.ValueOrigins = map[string]source.Span{}
			}
			if ed.ValueOriginURIs == nil {
				ed.ValueOriginURIs = map[string]string{}
			}
			if len(ed.Values) > 0 && !enumMapsEqual(ed.Values, values) {
				c.addDiag("type-declaration-conflict",
					"Conflicting redefinition of enum '"+ed.Name+"'", span)
			}
			if len(ed.Values) == 0 || !enumMapsEqual(ed.Values, values) {
				ed.Values = map[string]*Type{}
				ed.ValueOrder = nil
				for _, k := range order {
					ed.Values[k] = values[k]
					ed.ValueOrder = append(ed.ValueOrder, k)
					if sp, ok := origins[k]; ok {
						ed.ValueOrigins[k] = sp
					}
					ed.ValueOriginURIs[k] = ""
				}
				if !ed.UnderlyingExplicit {
					var ms []*Type
					for _, k := range ed.ValueOrder {
						ms = append(ms, ed.Values[k])
					}
					ed.Underlying = Union(ms...)
				}
			}
		}
	}
	result := enumTableShape(ed)
	c.ownTypeShapes(result)
	return result
}

func (c *checker) activeTypeParams() map[string]*TypeParam {
	if c.curFunc == nil {
		return nil
	}
	return c.curFunc.typeParams
}

func (c *checker) recordBinding(sym *VarSymbol) {
	if sym == nil {
		return
	}
	if sym.BindingStart > 0 || sym.NameSpan.Start > 0 || (sym.NameSpan.Start == 0 && sym.NameSpan.End > 0) {
		start := sym.NameSpan.Start
		if sym.BindingStart != 0 {
			start = sym.BindingStart
		}
		c.res.BindingTypes[start] = sym.effectiveType()
		if len(sym.Signatures) > 0 {
			c.res.BindingSigs[start] = sym.Signatures
		}
	}
}

func (c *checker) setTokenInfo(start int, info *TokenInfo) {
	if info == nil {
		return
	}
	c.res.TokenInfos[start] = info
}

func (c *checker) tokenInfoForSymbol(sym *VarSymbol, typ *Type) *TokenInfo {
	if sym == nil {
		return &TokenInfo{Type: typ}
	}
	if typ == nil {
		typ = sym.effectiveType()
	}
	info := &TokenInfo{
		Type: typ, Kind: sym.Kind, Name: sym.Name,
		Signature: sym.Signature, Signatures: sym.Signatures,
		Deprecated: sym.Deprecated, DeprecatedText: sym.DeprecatedText,
		DeclSpan: sym.NameSpan, DeclURI: sym.URI, Env: c.env,
	}
	if typ != nil && typ.Kind == KindFunction && typ.Func != nil && len(typ.Func.Sigs) > 0 {
		// Casts/narrowing can replace a function-valued symbol's effective
		// type; keep hover/signature help metadata aligned with that type.
		info.Signature = typ.Func.Sigs[0]
		info.Signatures = typ.Func.Sigs
	}
	if sym.Doc != nil {
		info.Doc = sym.Doc.Doc
		if sym.Doc.Doc != nil {
			info.DocSummary = sym.Doc.Doc.Summary()
		}
	}
	if info.Kind == "" {
		if sym.IsLocal {
			info.Kind = "local"
		} else {
			info.Kind = "global"
		}
	}
	return info
}

func (c *checker) tokenInfoForGlobalDef(gd *GlobalDef) *TokenInfo {
	if gd == nil {
		return nil
	}
	info := &TokenInfo{
		Type: gd.Type, Kind: gd.Kind, Name: gd.Name, Doc: gd.Doc,
		Deprecated: gd.Deprecated, DeprecatedText: gd.DeprecatedText,
		DeclSpan: gd.Origin, DeclURI: gd.OriginURI, GlobalDef: gd, Env: c.env,
	}
	if gd.Doc != nil {
		info.DocSummary = gd.Doc.Summary()
	}
	if gd.Signature != nil {
		info.Signature = gd.Signature
		info.Signatures = gd.Type.Func.Sigs
	}
	if gd.Builtin != nil {
		info.Builtin = true
		info.CatalogEntry = gd.Builtin.Name
		info.Kind = string(gd.Builtin.Kind)
		if gd.Builtin.Kind == catalog.KindCallback {
			info.Kind = "callback"
		}
		if gd.Builtin.ManualURL != "" {
			// Manual URL is available through CatalogEntry lookup in analysis.
		}
	}
	return info
}

func (c *checker) lookupGlobal(name string) *VarSymbol {
	if c == nil {
		return nil
	}
	if sym, ok := c.globals[name]; ok {
		return sym
	}
	return nil
}

func (c *checker) lookupEnvGlobal(name string) *GlobalDef {
	if c.env == nil {
		return nil
	}
	return c.env.Globals[name]
}

// symRelated builds relatedInformation pointing at a declaration.
func (c *checker) symRelated(sym *VarSymbol, msg string) []Related {
	if sym == nil || (sym.NameSpan.Start == sym.NameSpan.End && sym.URI == "") {
		return nil
	}
	if msg == "" {
		msg = "Declared here"
	}
	return []Related{{URI: sym.URI, Span: sym.NameSpan, Message: msg}}
}

func (c *checker) docRelated(span source.Span, msg string) []Related {
	if msg == "" {
		msg = "Annotation"
	}
	return []Related{{URI: "", Span: span, Message: msg}}
}

func (c *checker) addMalformed(msg string, span source.Span) {
	c.addDiag("malformed-annotation", msg, span)
}

func (c *checker) typeNameForDisplay(t *Type) string {
	if t == nil {
		return "any"
	}
	return t.String()
}

func formatNumberNormalized(raw string) (string, bool) { return ParseNumberNormalized(raw) }

var _ = fmt.Sprintf
var _ = strings.TrimSpace

func mergeClassGenerics(ann luacats.ClassAnnotation, extra []luacats.GenericParam) []luacats.GenericParam {
	seen := map[string]int{}
	var out []luacats.GenericParam
	add := func(g luacats.GenericParam) {
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" {
			return
		}
		if i, ok := seen[g.Name]; ok {
			if out[i].Constraint == nil && g.Constraint != nil {
				out[i].Constraint = g.Constraint
				out[i].ConstraintText = g.ConstraintText
			}
			return
		}
		seen[g.Name] = len(out)
		out = append(out, g)
	}
	if len(ann.GenericDefs) > 0 {
		for _, g := range ann.GenericDefs {
			add(g)
		}
	}
	for _, n := range ann.Generics {
		add(luacats.GenericParam{Name: n})
	}
	for _, g := range extra {
		add(g)
	}
	return out
}
