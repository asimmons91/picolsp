package analysis

import (
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

// BindingKind classifies a symbol binding.
type BindingKind string

const (
	BindLocal           BindingKind = "local"
	BindParameter       BindingKind = "parameter"
	BindLoopVariable    BindingKind = "loop-variable"
	BindGlobal          BindingKind = "global"
	BindFunction        BindingKind = "function"
	BindTableMember     BindingKind = "table-member"
	BindMethod          BindingKind = "method"
	BindTypeName        BindingKind = "type-name"
	BindAnnotationParam BindingKind = "annotation-param"
)

// SourceLocation is an origin-mapped location in a source document.
type SourceLocation struct {
	URI  string
	Span source.Span
}

// MemberSet is the statically collected member table for a table-like binding.
type MemberSet struct {
	Known   bool
	Members map[string]*Binding
}

// Scope is a lexical scope over the assembled flat program.
type Scope struct {
	ID       int
	Parent   *Scope
	Span     source.Span
	Depth    int
	Bindings []*Binding
	Children []*Scope
}

// OutlineDecl records outline metadata for a binding.
type OutlineDecl struct {
	Kind          string // optional override: class,type,enum,enum-member,field,function,method,variable
	FullSpan      source.Span
	SelectionSpan source.Span
	ParentFunc    *Binding
	ParentOwner   *Binding
	AllowTopLevel bool
}

type stringState struct {
	Offset   int
	IsString bool
}

type memberSetState struct {
	Offset int
	Set    *MemberSet
}

type functionState struct {
	Offset      int
	Kind        BindingKind
	IsFunction  bool
	IsMethod    bool
	DeclSnippet string
	Params      []string
	Vararg      bool
	FullSpan    source.Span
}

// Binding is one lexical/global/member/type symbol binding.
type Binding struct {
	ID              int
	Kind            BindingKind
	BaseKind        BindingKind
	Name            string
	QualifiedName   string
	NameSpan        source.Span // flat
	FullSpan        source.Span // flat
	Scope           *Scope
	DefinitionSites []SourceLocation
	MemberSet       *MemberSet
	MemberHistory   []memberSetState
	FuncHistory     []functionState
	Doc             *luacats.DocBlock
	Builtin         *catalog.Entry
	Owner           *Binding
	Outline         *OutlineDecl
	ExtraDecls      []*OutlineDecl
	VisibleFrom     int
	IsLocal         bool
	IsGlobal        bool
	IsFunction      bool
	IsMethod        bool
	IsType          bool
	TypeTag         string // class, alias, enum
	Params          []string
	Vararg          bool
	TypeAnnotation  string
	ParamDocumented bool
	StringAnnotated bool
	StringValue     bool
	StringHistory   []stringState
	ImplicitSelf    bool
	OutlineAnchor   *Binding // type binding used to anchor member outlines
	DeclSnippet     string
	DeclaredIn      string
	Order           int
}

func (b *Binding) setStringAt(offset int, isString bool) {
	if b == nil {
		return
	}
	b.StringValue = isString
	b.StringHistory = append(b.StringHistory, stringState{Offset: offset, IsString: isString})
}

func (b *Binding) isStringAt(offset int) bool {
	if b == nil {
		return false
	}
	if b.StringAnnotated {
		return true
	}
	state := false
	bestOffset := -1
	for _, h := range b.StringHistory {
		if h.Offset <= offset && h.Offset >= bestOffset {
			bestOffset = h.Offset
			state = h.IsString
		}
	}
	if bestOffset >= 0 {
		return state
	}
	return b.StringValue && len(b.StringHistory) == 0
}

func cloneMemberSet(in *MemberSet) *MemberSet {
	if in == nil {
		return nil
	}
	out := &MemberSet{Known: in.Known, Members: make(map[string]*Binding, len(in.Members))}
	for k, v := range in.Members {
		out.Members[k] = v
	}
	return out
}

func (b *Binding) recordMemberSet(offset int, set *MemberSet) {
	if b == nil || offset < 0 {
		return
	}
	b.MemberHistory = append(b.MemberHistory, memberSetState{Offset: offset, Set: cloneMemberSet(set)})
}

func (b *Binding) memberSetAt(offset int) *MemberSet {
	if b == nil {
		return nil
	}
	best := -1
	var set *MemberSet
	found := false
	for _, h := range b.MemberHistory {
		if h.Offset <= offset && h.Offset >= best {
			best = h.Offset
			set = h.Set
			found = true
		}
	}
	if found {
		return set
	}
	if b.IsGlobal || b.IsType {
		return b.MemberSet
	}
	return nil
}

func (b *Binding) recordFunctionState(offset int) {
	if b == nil || offset < 0 {
		return
	}
	params := append([]string(nil), b.Params...)
	b.FuncHistory = append(b.FuncHistory, functionState{
		Offset: offset, Kind: b.Kind, IsFunction: b.IsFunction, IsMethod: b.IsMethod,
		DeclSnippet: b.DeclSnippet, Params: params, Vararg: b.Vararg, FullSpan: b.FullSpan,
	})
}

func (b *Binding) functionStateAt(offset int) *functionState {
	if b == nil || len(b.FuncHistory) == 0 {
		return nil
	}
	best := -1
	var state *functionState
	var earliest *functionState
	for i := range b.FuncHistory {
		h := &b.FuncHistory[i]
		if earliest == nil || h.Offset < earliest.Offset {
			earliest = h
		}
		if h.Offset <= offset && h.Offset >= best {
			best = h.Offset
			state = h
		}
	}
	if state == nil {
		state = earliest
	}
	cp := *state
	cp.Params = append([]string(nil), state.Params...)
	return &cp
}

func (b *builder) clearFunctionMetadata(bind *Binding) {
	if bind == nil {
		return
	}
	bind.IsFunction = false
	bind.IsMethod = false
	bind.DeclSnippet = ""
	bind.Params = nil
	bind.Vararg = false
	if bind.BaseKind != "" {
		bind.Kind = bind.BaseKind
	} else if bind.IsLocal {
		bind.Kind = BindLocal
	} else if bind.IsGlobal {
		bind.Kind = BindGlobal
	} else if bind.Kind == BindFunction || bind.Kind == BindMethod {
		bind.Kind = BindTableMember
	}
}

func (b *builder) markNonTableValue(bind *Binding, offset int) {
	if bind == nil {
		return
	}
	b.clearFunctionMetadata(bind)
	bind.recordFunctionState(offset)
	bind.MemberSet = nil
	bind.recordMemberSet(offset, nil)
}

// RefKind classifies a reference occurrence.
type RefKind int

const (
	RefName RefKind = iota
	RefField
	RefMethod
	RefType
)

// Ref is a resolved reference occurrence in the assembled flat buffer.
type Ref struct {
	FlatSpan source.Span
	Name     string
	Kind     RefKind
	Binding  *Binding
	Builtin  *catalog.Entry
	InDoc    bool
	Read     bool
	Write    bool
	Decls    []SourceLocation // meta/type declaration targets when no Binding
}

// OutlineSymbol is one document-summary node in flat/origin coordinates.
type OutlineSymbol struct {
	Name          string
	Detail        string
	Kind          string // function, method, variable, field, class, type, enum, enum-member
	URI           string
	FullSpan      source.Span // origin
	Selection     source.Span // origin
	FlatStart     int
	Children      []*OutlineSymbol
	Parent        *OutlineSymbol
	ParentBinding *Binding
	Binding       *Binding
	Order         int
}

// SymbolIndex is the immutable symbol analysis over one Unit.
type SymbolIndex struct {
	Unit            *Unit
	RootScope       *Scope
	Scopes          []*Scope
	Globals         map[string]*Binding
	Types           map[string]*Binding
	Bindings        []*Binding
	Refs            []Ref
	Outline         []*OutlineSymbol
	OutlineAll      []*OutlineSymbol
	refPrefixMaxEnd []int
}

// CompletionItem is an LSP-neutral completion candidate.
type CompletionItem struct {
	Label            string
	Kind             string // function, method, variable, field, keyword, snippet, class, enum, type-parameter, constant
	Detail           string
	Documentation    string
	SortText         string
	FilterText       string
	InsertText       string
	InsertTextFormat string // "plaintext" or "snippet"
	Deprecated       bool
	ReplaceURI       string
	ReplaceSpan      source.Span
}

// CompletionResult is the result of a completion query.
type CompletionResult struct {
	IsIncomplete bool
	Items        []CompletionItem
	// Annotation is true when the result was produced by doc-comment
	// annotation completion (including an empty handled annotation context).
	Annotation bool
}

// HoverResult is a symbol hover result in origin coordinates.
type HoverResult struct {
	Markdown string
	URI      string
	Span     source.Span
	HasRange bool
}

// SignatureParam is one signature-help parameter.
type SignatureParam struct {
	Label         string
	Documentation string
}

// SignatureInfo is one signature-help signature.
type SignatureInfo struct {
	Label         string
	Documentation string
	Parameters    []SignatureParam
}

// SignatureHelpResult is a signature-help response.
type SignatureHelpResult struct {
	Signatures      []SignatureInfo
	ActiveSignature int
	ActiveParameter int
}

// DocumentSymbol is an LSP-neutral hierarchical document symbol.
type DocumentSymbol struct {
	Name           string
	Detail         string
	Kind           string
	URI            string
	Range          source.Span
	SelectionRange source.Span
	Children       []DocumentSymbol
}

// pendingRef is a reference awaiting final resolution after all bindings are
// known.
type pendingRefKind int

const (
	pName pendingRefKind = iota
	pField
	pMethod
	pType
	pDirect
)

type pendingRef struct {
	kind     pendingRefKind
	flatSpan source.Span
	name     string
	scope    *Scope
	baseNode *parser.Node
	atOffset int
	binding  *Binding
	builtin  *catalog.Entry
	inDoc    bool
	read     bool
	write    bool
}

type builder struct {
	u           *Unit
	idx         *SymbolIndex
	catalog     *catalog.Catalog
	flat        []byte
	tree        *parser.Tree
	attachedDoc map[int]*luacats.DocBlock
	pending     []pendingRef
	nextScopeID int
	nextBindID  int
	nextOrder   int
	funcDepth   int
	userGlobals map[string]bool
	sigTokens   []int
}

func (b *builder) addScope(parent *Scope, span source.Span) *Scope {
	s := &Scope{ID: b.nextScopeID, Parent: parent, Span: span}
	b.nextScopeID++
	if parent != nil {
		s.Depth = parent.Depth + 1
		parent.Children = append(parent.Children, s)
	}
	if s.Span.End < s.Span.Start {
		s.Span.End = s.Span.Start
	}
	b.idx.Scopes = append(b.idx.Scopes, s)
	return s
}

func (b *builder) locForFlatSpan(span source.Span) (SourceLocation, bool) {
	if b.u.Assembled == nil || b.u.Assembled.Map == nil {
		return SourceLocation{}, false
	}
	uri, sp, ok := b.u.Assembled.Map.MapSpan(span)
	if !ok || uri == "" {
		return SourceLocation{}, false
	}
	return SourceLocation{URI: uri, Span: sp}, true
}

func (b *builder) addDefinitionSite(bind *Binding, flatSpan source.Span) {
	if bind == nil || flatSpan.Start == flatSpan.End {
		return
	}
	loc, ok := b.locForFlatSpan(flatSpan)
	if !ok {
		return
	}
	// Duplicate expansion sites (for example repeated #includes) and repeated
	// global assignments are deduplicated by definition queries; appending
	// keeps analysis linear for carts with many assignment statements.
	bind.DefinitionSites = append(bind.DefinitionSites, loc)
}

func (b *builder) newBinding(scope *Scope, kind BindingKind, name string, nameSpan, fullSpan source.Span) *Binding {
	bind := &Binding{
		ID: b.nextBindID, Kind: kind, BaseKind: kind, Name: name, NameSpan: nameSpan,
		FullSpan: fullSpan, Scope: scope, VisibleFrom: -1, Order: b.nextOrder,
	}
	b.nextBindID++
	b.nextOrder++
	b.idx.Bindings = append(b.idx.Bindings, bind)
	if scope != nil {
		scope.Bindings = append(scope.Bindings, bind)
		if bind.VisibleFrom < 0 {
			bind.VisibleFrom = bind.NameSpan.End
		}
	}
	if nameSpan.Start != nameSpan.End {
		b.addDefinitionSite(bind, nameSpan)
	}
	return bind
}

func (b *builder) memberSetFor(bind *Binding) *MemberSet {
	if bind.MemberSet == nil {
		bind.MemberSet = &MemberSet{Known: true, Members: map[string]*Binding{}}
	}
	if bind.MemberSet.Members == nil {
		bind.MemberSet.Members = map[string]*Binding{}
	}
	bind.MemberSet.Known = true
	return bind.MemberSet
}

func (b *builder) addExtraOutline(bind *Binding, decl *OutlineDecl) {
	if bind == nil || decl == nil {
		return
	}
	if bind.Outline == nil {
		bind.Outline = decl
		return
	}
	if bind.Outline.SelectionSpan == decl.SelectionSpan && bind.Outline.FullSpan == decl.FullSpan {
		return
	}
	for _, existing := range bind.ExtraDecls {
		if existing.SelectionSpan == decl.SelectionSpan && existing.FullSpan == decl.FullSpan {
			return
		}
	}
	bind.ExtraDecls = append(bind.ExtraDecls, decl)
}

func (b *builder) ensureGlobal(name string) *Binding {
	if bind, ok := b.idx.Globals[name]; ok {
		return bind
	}
	bind := &Binding{Kind: BindGlobal, BaseKind: BindGlobal, Name: name, IsGlobal: true, VisibleFrom: -1, ID: b.nextBindID, Order: b.nextOrder}
	b.nextBindID++
	b.nextOrder++
	b.idx.Bindings = append(b.idx.Bindings, bind)
	b.idx.Globals[name] = bind
	return bind
}

func (b *builder) ensureGlobalForMemberBase(name string, baseSpan source.Span) *Binding {
	if bind, ok := b.idx.Globals[name]; ok {
		b.ensureMemberBaseOutline(bind, baseSpan)
		return bind
	}
	// Do not fabricate a user global that shadows a catalog built-in unless
	// another direct global declaration/assignment exists in the unit.
	if e := b.catalog.Lookup(name); e != nil && (e.Kind == catalog.KindFunction || e.Kind == catalog.KindCallback) && !b.userGlobals[name] {
		return nil
	}
	bind := b.ensureGlobal(name)
	if bind.QualifiedName == "" {
		bind.QualifiedName = name
	}
	if baseSpan.Start != baseSpan.End {
		b.addDefinitionSite(bind, baseSpan)
	}
	b.ensureMemberBaseOutline(bind, baseSpan)
	return bind
}

func (b *builder) ensureMemberBaseOutline(bind *Binding, baseSpan source.Span) {
	if bind == nil || b.funcDepth != 0 || bind.Outline != nil || baseSpan.Start == baseSpan.End {
		return
	}
	if bind.OutlineAnchor != nil && bind.OutlineAnchor.Outline != nil {
		return
	}
	bind.Outline = &OutlineDecl{
		FullSpan: baseSpan, SelectionSpan: baseSpan, AllowTopLevel: true,
	}
}

func (b *builder) outlineOwnerFor(owner *Binding) *Binding {
	if owner == nil {
		return nil
	}
	if owner.Outline != nil {
		return owner
	}
	if owner.OutlineAnchor != nil && owner.OutlineAnchor.Outline != nil {
		return owner.OutlineAnchor
	}
	return owner
}

func (b *builder) memberAllowTop(owner *Binding) bool {
	if b == nil || b.funcDepth != 0 {
		return false
	}
	oo := b.outlineOwnerFor(owner)
	return oo != nil && oo.Outline != nil
}

func (b *builder) setOutlineDeclParent(bind *Binding, fullSpan, selSpan source.Span, parentFunc, parentOwner *Binding) {
	if bind == nil {
		return
	}
	matches := func(decl *OutlineDecl) bool {
		return decl != nil && decl.FullSpan == fullSpan && decl.SelectionSpan == selSpan
	}
	if matches(bind.Outline) {
		bind.Outline.ParentFunc = parentFunc
		bind.Outline.ParentOwner = parentOwner
		return
	}
	for _, decl := range bind.ExtraDecls {
		if matches(decl) {
			decl.ParentFunc = parentFunc
			decl.ParentOwner = parentOwner
			return
		}
	}
}

func (b *builder) mergeMember(owner *Binding, name string, nameSpan, fullSpan source.Span, kind BindingKind, doc *luacats.DocBlock, allowTop bool) *Binding {
	if owner == nil {
		return nil
	}
	outlineOwner := b.outlineOwnerFor(owner)
	ms := b.memberSetFor(owner)
	var existing *Binding
	if anchor := owner.OutlineAnchor; anchor != nil && anchor != owner && anchor.MemberSet != nil {
		if m := anchor.MemberSet.Members[name]; m != nil {
			existing = m
			ms.Members[name] = m
		}
	}
	if existing == nil {
		existing = ms.Members[name]
	}
	if existing != nil {
		if nameSpan.Start != nameSpan.End {
			b.addDefinitionSite(existing, nameSpan)
		}
		if kindPriority(kind) > kindPriority(existing.Kind) {
			existing.Kind = kind
		}
		if existing.Doc == nil && doc != nil {
			existing.Doc = doc
		}
		if existing.FullSpan.Start == existing.FullSpan.End && fullSpan.Start != fullSpan.End {
			existing.FullSpan = fullSpan
		}
		ownedByType := existing.Owner != nil && existing.Owner.IsType
		if existing.Outline == nil && (allowTop || outlineOwner.Outline != nil) {
			existing.Outline = &OutlineDecl{FullSpan: fullSpan, SelectionSpan: nameSpan, ParentOwner: outlineOwner, AllowTopLevel: allowTop}
		} else if existing.Outline != nil && !ownedByType && nameSpan.Start != nameSpan.End && existing.Outline.SelectionSpan != nameSpan {
			b.addExtraOutline(existing, &OutlineDecl{FullSpan: fullSpan, SelectionSpan: nameSpan, ParentOwner: outlineOwner, AllowTopLevel: allowTop})
		}
		if existing.QualifiedName == "" {
			existing.QualifiedName = qualifiedMemberName(owner, name)
		}
		owner.recordMemberSet(fullSpan.End, ms)
		return existing
	}
	member := &Binding{
		Kind: kind, BaseKind: BindTableMember, Name: name, QualifiedName: qualifiedMemberName(owner, name),
		NameSpan: nameSpan, FullSpan: fullSpan, Owner: owner, Doc: doc,
		VisibleFrom: -1, ID: b.nextBindID, Order: b.nextOrder,
	}
	b.nextBindID++
	b.nextOrder++
	b.idx.Bindings = append(b.idx.Bindings, member)
	ms.Members[name] = member
	if nameSpan.Start != nameSpan.End {
		b.addDefinitionSite(member, nameSpan)
	}
	if owner.IsType {
		member.Outline = &OutlineDecl{FullSpan: fullSpan, SelectionSpan: nameSpan, ParentOwner: owner, AllowTopLevel: true}
	} else if allowTop || outlineOwner.Outline != nil {
		member.Outline = &OutlineDecl{FullSpan: fullSpan, SelectionSpan: nameSpan, ParentOwner: outlineOwner, AllowTopLevel: allowTop}
	}
	owner.recordMemberSet(fullSpan.End, ms)
	return member
}

func qualifiedMemberName(owner *Binding, name string) string {
	if owner == nil {
		return name
	}
	if owner.QualifiedName != "" {
		return owner.QualifiedName + "." + name
	}
	return owner.Name + "." + name
}

func kindPriority(k BindingKind) int {
	switch k {
	case BindMethod:
		return 4
	case BindFunction:
		return 3
	case BindTableMember:
		return 2
	default:
		return 1
	}
}
