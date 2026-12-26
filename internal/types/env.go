package types

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/p8scii"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

// MetaSource is one configured meta stub file.
type MetaSource struct {
	URI    string
	Source []byte
}

// GlobalDef is a global function/variable definition from a meta file or
// catalog built-in.
type GlobalDef struct {
	Name           string
	Kind           string // function, callback, variable, constant
	Type           *Type
	Doc            *luacats.DocBlock
	DocInfo        *DocInfo
	Deprecated     bool
	DeprecatedText string
	Origin         source.Span
	OriginURI      string
	Layer          Layer
	Builtin        *catalog.Entry
	Signature      *Signature
}

// Env holds the type environment visible to a compilation unit.
type Env struct {
	Catalog     *catalog.Catalog
	Classes     map[string]*ClassDef
	Aliases     map[string]*AliasDef
	Enums       map[string]*EnumDef
	Globals     map[string]*GlobalDef
	MetaSources map[string][]byte // URI -> meta source bytes
}

func newEnv(cat *catalog.Catalog) *Env {
	return &Env{
		Catalog:     cat,
		Classes:     map[string]*ClassDef{},
		Aliases:     map[string]*AliasDef{},
		Enums:       map[string]*EnumDef{},
		Globals:     map[string]*GlobalDef{},
		MetaSources: map[string][]byte{},
	}
}

// Clone copies the environment for a single unit so inline declarations and
// checker mutations do not leak between carts sharing a base meta environment.
func (e *Env) Clone() *Env {
	if e == nil {
		return nil
	}
	return e.cloneState().env
}

// LookupGlobal returns a meta/catalog global by name.
func (e *Env) LookupGlobal(name string) *GlobalDef {
	if e == nil {
		return nil
	}
	return e.Globals[name]
}

// LookupUserTypeDecl returns user (meta/inline) class/alias/enum metadata,
// excluding catalog built-ins.
func (e *Env) LookupUserTypeDecl(name string) (kind, doc string, origin source.Span, uri string, ok bool) {
	if e == nil {
		return "", "", source.Span{}, "", false
	}
	if c, found := e.Classes[name]; found && c.Layer != LayerCatalog {
		return "class", c.Doc, c.Origin, c.OriginURI, true
	}
	if a, found := e.Aliases[name]; found && a.Layer != LayerCatalog {
		return "alias", a.Doc, a.Origin, a.OriginURI, true
	}
	if en, found := e.Enums[name]; found && en.Layer != LayerCatalog {
		return "enum", en.Doc, en.Origin, en.OriginURI, true
	}
	return "", "", source.Span{}, "", false
}

// LookupUserGlobal returns a non-catalog global definition (meta/inline).
func (e *Env) LookupUserGlobal(name string) *GlobalDef {
	if e == nil {
		return nil
	}
	gd := e.Globals[name]
	if gd == nil || gd.Layer == LayerCatalog {
		return nil
	}
	return gd
}

// LookupTypeDecl returns class/alias/enum metadata for a type name.
func (e *Env) LookupTypeDecl(name string) (kind string, doc string, origin source.Span, uri string, ok bool) {
	if e == nil {
		return "", "", source.Span{}, "", false
	}
	if c, found := e.Classes[name]; found {
		return "class", c.Doc, c.Origin, c.OriginURI, true
	}
	if a, found := e.Aliases[name]; found {
		return "alias", a.Doc, a.Origin, a.OriginURI, true
	}
	if en, found := e.Enums[name]; found {
		return "enum", en.Doc, en.Origin, en.OriginURI, true
	}
	return "", "", source.Span{}, "", false
}

// --- Catalog conversion ---

func newCatalogEnv(cat *catalog.Catalog) *Env {
	env := newEnv(cat)
	if cat == nil {
		return env
	}
	// Placeholders first for forward references and recursive classes.
	for _, e := range cat.Ordered {
		switch e.Kind {
		case catalog.KindClass:
			env.Classes[e.Name] = &ClassDef{
				Name: e.Name, Fields: map[string]*Field{}, Layer: LayerCatalog,
				Doc: e.Summary, DocBlock: e.Doc,
			}
		case catalog.KindAlias:
			env.Aliases[e.Name] = &AliasDef{
				Name: e.Name, Layer: LayerCatalog, Doc: e.Summary,
			}
		case catalog.KindEnum:
			env.Enums[e.Name] = &EnumDef{
				Name: e.Name, Values: map[string]*Type{}, Layer: LayerCatalog, Doc: e.Summary,
			}
		}
	}
	for _, e := range cat.Ordered {
		switch e.Kind {
		case catalog.KindClass:
			cd := env.Classes[e.Name]
			cd.ParentName = e.ClassParent
			for _, field := range e.Fields {
				if field.Indexer {
					key := resolveTypeExpr(field.Key, env, nil)
					val := resolveTypeExpr(field.Type, env, nil)
					cd.Indexer = &Indexer{Key: key, Value: val}
					continue
				}
				ft := resolveTypeExpr(field.Type, env, nil)
				cd.Fields[field.Name] = &Field{Name: field.Name, Type: ft, Optional: field.Optional, Doc: field.Description, Deprecated: e.Deprecated}
				cd.FieldOrder = append(cd.FieldOrder, field.Name)
			}
		case catalog.KindAlias:
			ad := env.Aliases[e.Name]
			ad.Target = resolveTypeExpr(e.AliasType, env, nil)
			if ad.Target == nil {
				ad.Target = Any()
			}
			ad.TargetExpr = e.AliasType
			ad.Deprecated = e.Deprecated
		case catalog.KindEnum:
			ed := env.Enums[e.Name]
			for _, f := range e.Fields {
				ft := resolveTypeExpr(f.Type, env, nil)
				ed.Values[f.Name] = ft
				ed.ValueOrder = append(ed.ValueOrder, f.Name)
			}
		}
	}
	// Resolve class parents after all placeholders exist.
	for _, e := range cat.Ordered {
		if e.Kind != catalog.KindClass || e.ClassParent == "" {
			continue
		}
		if parent := env.Classes[e.ClassParent]; parent != nil {
			env.Classes[e.Name].Parent = parent
		}
	}
	// Globals and callbacks.
	for _, e := range cat.Ordered {
		switch e.Kind {
		case catalog.KindFunction, catalog.KindCallback, catalog.KindMethod:
			if e.Kind == catalog.KindMethod && e.StringMethod {
				// String methods remain in Catalog.StringMethods; type-aware
				// member lookup consults them directly.
			}
			sigs := make([]*Signature, 0, len(e.Signatures))
			for _, cs := range e.Signatures {
				sig := &Signature{
					Doc: e.Summary, Deprecated: e.Deprecated, DeprecatedText: e.DeprecatedNote,
					Builtin: true, CatalogEntry: e.Name, ReturnAnnotated: len(cs.Returns) > 0,
				}
				for _, p := range cs.Params {
					pt := resolveTypeExpr(p.Type, env, nil)
					if pt == nil {
						pt = Any()
					}
					sig.Params = append(sig.Params, Param{
						Name: p.Name, Type: pt, Optional: p.Optional || p.Vararg,
						Vararg: p.Vararg || p.Name == "...", Description: p.Description,
					})
				}
				for _, r := range cs.Returns {
					rt := resolveTypeExpr(r.Type, env, nil)
					if rt == nil {
						rt = Any()
					}
					sig.Returns = append(sig.Returns, rt)
				}
				sig.VarargReturns = e.VariadicReturns
				sigs = append(sigs, sig)
			}
			kind := "function"
			if e.Kind == catalog.KindCallback {
				kind = "callback"
			}
			var sig *Signature
			if len(sigs) > 0 {
				sig = sigs[0]
			}
			fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigs}}
			env.Globals[e.Name] = &GlobalDef{
				Name: e.Name, Kind: kind, Type: fnType, Doc: e.Doc,
				Deprecated: e.Deprecated, DeprecatedText: e.DeprecatedNote,
				Layer: LayerCatalog, Builtin: e, Signature: sig,
			}
		}
	}
	for _, g := range p8scii.ConstantGlyphs() {
		raw := g.Constant
		norm, ok := ParseNumberNormalized(raw)
		if !ok {
			norm = raw
		}
		env.Globals[g.Text] = &GlobalDef{
			Name: g.Text, Kind: "constant", Type: LiteralNumber(raw, norm),
			Layer: LayerCatalog,
		}
	}
	return env
}

// --- Type expression resolution ---

type resolveScope struct {
	env    *Env
	params map[string]*TypeParam
}

func resolveTypeExpr(expr *luacats.TypeExpr, env *Env, params map[string]*TypeParam) *Type {
	t, _ := resolveTypeExprDiag(expr, env, params)
	return t
}

// resolveTypeExprDiag resolves a parsed type expression and returns any
// unresolved named-type names.
func resolveTypeExprDiag(expr *luacats.TypeExpr, env *Env, params map[string]*TypeParam) (*Type, []string) {
	var unresolved []string
	var walk func(*luacats.TypeExpr) *Type
	walk = func(e *luacats.TypeExpr) *Type {
		if e == nil {
			return Any()
		}
		switch e.Kind {
		case luacats.TypeNamed:
			name := e.Name
			switch name {
			case "nil":
				return Nil()
			case "boolean":
				return Boolean()
			case "number":
				return Number()
			case "string":
				return String()
			case "table":
				if len(e.GenericArgs) == 1 {
					return ArrayType(walk(e.GenericArgs[0]))
				}
				if len(e.GenericArgs) >= 2 {
					s := &Shape{
						Fields:  map[string]*Field{},
						Indexer: &Indexer{Key: walk(e.GenericArgs[0]), Value: walk(e.GenericArgs[1])},
					}
					return NewShapeType(s)
				}
				return Table()
			case "function":
				return Function()
			case "thread":
				return Thread()
			case "any":
				return Any()
			case "unknown":
				return Unknown()
			}
			if params != nil {
				if tp, ok := params[name]; ok {
					return &Type{Kind: KindTypeParam, Name: name, TypeParam: tp}
				}
			}
			if env != nil {
				if c, ok := env.Classes[name]; ok {
					t := NamedClass(c)
					for _, a := range e.GenericArgs {
						t.TypeArgs = append(t.TypeArgs, walk(a))
					}
					return t
				}
				if a, ok := env.Aliases[name]; ok {
					t := NamedAlias(a)
					for _, ga := range e.GenericArgs {
						t.TypeArgs = append(t.TypeArgs, walk(ga))
					}
					return t
				}
				if en, ok := env.Enums[name]; ok {
					t := NamedEnum(en)
					for _, ga := range e.GenericArgs {
						t.TypeArgs = append(t.TypeArgs, walk(ga))
					}
					return t
				}
			}
			unresolved = append(unresolved, name)
			return Unknown()
		case luacats.TypeLiteral:
			raw := e.Literal
			if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') {
				if s, ok := DecodeStringLiteral(raw); ok {
					return LiteralString(raw, s)
				}
				return LiteralString(raw, raw)
			}
			if strings.HasPrefix(raw, "[") {
				if s, ok := DecodeStringLiteral(raw); ok {
					return LiteralString(raw, s)
				}
				return LiteralString(raw, raw)
			}
			if raw == "true" || raw == "false" {
				return LiteralBool(raw == "true")
			}
			if norm, ok := ParseNumberNormalized(raw); ok {
				return LiteralNumber(raw, norm)
			}
			return Number()
		case luacats.TypeUnion:
			var ms []*Type
			for _, m := range e.Members {
				ms = append(ms, walk(m))
			}
			return Union(ms...)
		case luacats.TypeOptional:
			return Optional(walk(e.Elem))
		case luacats.TypeArray:
			return ArrayType(walk(e.Elem))
		case luacats.TypeTable:
			s := &Shape{Fields: map[string]*Field{}, Open: false}
			for _, f := range e.Fields {
				if f.Indexer {
					s.Indexer = &Indexer{Key: walk(f.Key), Value: walk(f.Value)}
					continue
				}
				ft := walk(f.Value)
				s.Fields[f.Name] = &Field{Name: f.Name, Type: ft, Optional: f.Optional}
				s.FieldOrder = append(s.FieldOrder, f.Name)
			}
			return NewShapeType(s)
		case luacats.TypeFunction:
			sig := &Signature{}
			for _, p := range e.Params {
				pt := Any()
				if p.Type != nil {
					pt = walk(p.Type)
				}
				sig.Params = append(sig.Params, Param{
					Name: p.Name, Type: pt, Optional: p.Optional,
					Vararg: p.Vararg || p.Name == "...",
				})
			}
			for _, r := range e.Returns {
				sig.Returns = append(sig.Returns, walk(r))
			}
			sig.ReturnAnnotated = true
			return &Type{Kind: KindFunction, Func: &FunctionType{Sigs: []*Signature{sig}}}
		}
		return Any()
	}
	return walk(expr), unresolved
}

func funcTypeToSignature(expr *luacats.TypeExpr, env *Env, params map[string]*TypeParam, unresolved *[]string) *Signature {
	if expr == nil || expr.Kind != luacats.TypeFunction {
		return nil
	}
	sig := &Signature{ReturnAnnotated: true}
	for _, p := range expr.Params {
		pt := Any()
		if p.Type != nil {
			var u []string
			pt, u = resolveTypeExprDiag(p.Type, env, params)
			*unresolved = append(*unresolved, u...)
		}
		sig.Params = append(sig.Params, Param{
			Name: p.Name, Type: pt, Optional: p.Optional,
			Vararg: p.Vararg || p.Name == "...",
		})
	}
	for _, r := range expr.Returns {
		var u []string
		rt, u := resolveTypeExprDiag(r, env, params)
		*unresolved = append(*unresolved, u...)
		sig.Returns = append(sig.Returns, rt)
	}
	return sig
}

func containsOptionalType(e *luacats.TypeExpr) bool {
	return e != nil && e.Kind == luacats.TypeOptional
}

// FnParam describes a syntactic function parameter for annotation matching.
type FnParam struct {
	Name   string
	Span   source.Span
	Vararg bool
}

// BuildSignature builds a function signature from annotations and syntactic
// parameters. report receives malformed-annotation diagnostics (code/message/span).
func BuildSignature(doc *DocInfo, params []FnParam, env *Env, origin source.Span, originURI string, report func(code, msg string, span source.Span)) *Signature {
	sig := &Signature{Origin: origin, OriginURI: originURI}
	typeParams := map[string]*TypeParam{}
	var unresolved []string
	if doc != nil {
		for gi, gp := range doc.Generics {
			tp := &TypeParam{Name: gp.Name}
			if gp.Constraint != nil {
				ct, u := resolveTypeExprDiag(gp.Constraint, env, typeParams)
				span := doc.Span
				if gi < len(doc.GenericSpans) {
					span = doc.GenericSpans[gi]
				}
				for _, name := range u {
					report("malformed-annotation", "Unresolved type name '"+name+"' in annotation", span)
				}
				tp.Constraint = ct
			}
			typeParams[gp.Name] = tp
			sig.TypeParams = append(sig.TypeParams, tp)
		}
	}
	// Parameter annotations.
	paramAnns := map[string]luacats.ParamAnnotation{}
	paramSpans := map[string]source.Span{}
	var varargAnn *luacats.ParamAnnotation
	var varargSpan source.Span
	validNames := map[string]bool{}
	hasVararg := false
	for _, p := range params {
		validNames[p.Name] = true
		if p.Vararg {
			hasVararg = true
		}
	}
	if doc != nil {
		for _, ps := range doc.Params {
			ann := ps.Ann
			if ann.Name == "..." || ann.Vararg {
				if !hasVararg {
					report("malformed-annotation", "Malformed @param annotation: unknown vararg parameter '...'", ps.Span)
					continue
				}
				if varargAnn != nil {
					report("malformed-annotation", "Malformed @param annotation: duplicate vararg parameter annotation", ps.Span)
					continue
				}
				varargAnn = &ann
				varargSpan = ps.Span
				continue
			}
			if !validNames[ann.Name] {
				report("malformed-annotation", "Malformed @param annotation: unknown parameter '"+ann.Name+"'", ps.Span)
				continue
			}
			if _, dup := paramAnns[ann.Name]; dup {
				report("malformed-annotation", "Malformed @param annotation: duplicate parameter '"+ann.Name+"'", ps.Span)
				continue
			}
			paramAnns[ann.Name] = ann
			paramSpans[ann.Name] = ps.Span
		}
		if doc.Vararg != nil {
			vspan := doc.Span
			if doc.VarargSpan.Start != 0 || doc.VarargSpan.End != 0 {
				vspan = doc.VarargSpan
			}
			if !hasVararg {
				report("malformed-annotation", "Malformed @vararg annotation: function has no vararg parameter", vspan)
			} else if varargAnn != nil {
				report("malformed-annotation", "Malformed @vararg annotation: vararg already annotated", vspan)
			} else {
				varargAnn = doc.Vararg
				varargSpan = vspan
			}
		}
	}
	// Map annotation types.
	resolveParamType := func(ann luacats.ParamAnnotation, span source.Span) *Type {
		if ann.Type == nil {
			return Any()
		}
		t, u := resolveTypeExprDiag(ann.Type, env, typeParams)
		for _, name := range u {
			report("malformed-annotation", "Unresolved type name '"+name+"' in function annotation", span)
		}
		return t
	}
	for _, p := range params {
		param := Param{Name: p.Name, Type: Any(), Vararg: p.Vararg, Span: p.Span}
		if p.Vararg {
			if varargAnn != nil {
				param.Type = resolveParamType(*varargAnn, varargSpan)
				param.Description = varargAnn.Description
			}
			sig.Params = append(sig.Params, param)
			sig.ParamSpans = append(sig.ParamSpans, p.Span)
			continue
		}
		if ann, ok := paramAnns[p.Name]; ok {
			param.Type = resolveParamType(ann, paramSpans[p.Name])
			param.Optional = ann.Optional
			param.Description = ann.Description
		}
		sig.Params = append(sig.Params, param)
		sig.ParamSpans = append(sig.ParamSpans, paramSpans[p.Name])
	}
	if doc != nil {
		variadicIdx := -1
		for _, rs := range doc.Returns {
			rt := Any()
			if rs.Ann.Type != nil {
				var u []string
				rt, u = resolveTypeExprDiag(rs.Ann.Type, env, typeParams)
				for _, name := range u {
					report("malformed-annotation", "Unresolved type name '"+name+"' in @return annotation", rs.Span)
				}
			}
			if rs.Ann.Variadic && variadicIdx < 0 {
				variadicIdx = len(sig.Returns)
			}
			sig.Returns = append(sig.Returns, rt)
			if rs.Ann.Variadic {
				sig.VarargReturns = true
			}
			sig.ReturnSpans = append(sig.ReturnSpans, rs.Span)
		}
		if variadicIdx >= 0 {
			sig.FixedReturnCount = variadicIdx
		}
		sig.ReturnAnnotated = len(doc.Returns) > 0
		for oi, ov := range doc.Overloads {
			var ovUnresolved []string
			osig := funcTypeToSignature(ov, env, typeParams, &ovUnresolved)
			if osig != nil {
				osig.Origin = origin
				osig.OriginURI = originURI
				osig.TypeParams = append([]*TypeParam(nil), sig.TypeParams...)
				span := doc.Span
				if oi < len(doc.OverloadSpans) {
					span = doc.OverloadSpans[oi]
				}
				seenOV := map[string]bool{}
				for _, name := range ovUnresolved {
					if seenOV[name] {
						continue
					}
					seenOV[name] = true
					report("malformed-annotation", "Unresolved type name '"+name+"' in annotation", span)
				}
				sig.Overloads = append(sig.Overloads, osig)
			}
		}
		seenUnresolved := map[string]bool{}
		for _, name := range unresolved {
			if seenUnresolved[name] {
				continue
			}
			seenUnresolved[name] = true
			report("malformed-annotation", "Unresolved type name '"+name+"' in annotation", doc.Span)
		}
		if doc.Deprecated {
			sig.Deprecated = true
			sig.DeprecatedText = doc.DeprecatedText
		}
		sig.Doc = doc.Doc.Summary()
	}
	return sig
}

// --- Meta file environment building ---

type metaTypeDecl struct {
	kind     string // class, alias, enum
	name     string
	class    luacats.ClassAnnotation
	alias    luacats.AliasAnnotation
	enum     luacats.EnumAnnotation
	fields   []FieldSpec
	generics []luacats.GenericParam
	span     source.Span
	uri      string
	doc      *luacats.DocBlock
	info     *DocInfo
}

type metaGlobalDecl struct {
	name    string
	doc     *DocInfo
	sig     *Signature
	span    source.Span
	uri     string
	typ     *luacats.TypeExpr
	typSpan source.Span
	class   string // resolved class name if @class on declaration
	isFn    bool
	params  []FnParam
}

// BuildEnvironment builds the catalog + configured meta definitions for a
// workspace folder and returns diagnostics anchored on the meta files.
func BuildEnvironment(cat *catalog.Catalog, metas []MetaSource) (*Env, []Diagnostic) {
	env := newCatalogEnv(cat)
	var diags []Diagnostic
	var decls []metaTypeDecl
	var ctxts []metaFileContext
	metaDirectives := map[string][]DirectiveSpec{}

	malformed := func(uri string, msg string, span source.Span) {
		diags = append(diags, Diagnostic{Code: "malformed-annotation", Message: msg, Span: span, URI: uri})
	}

	for _, ms := range metas {
		env.MetaSources[ms.URI] = append([]byte(nil), ms.Source...)
		tree := parser.Parse(ms.Source)
		for _, d := range tree.Diagnostics {
			if d.Code == "syntax-error" {
				diags = append(diags, Diagnostic{Code: "syntax-error", Message: d.Message, Span: d.Span, URI: ms.URI})
			}
		}
		attached, _, docInfos, allInfos := ScanDocBlocks(tree)
		ctxts = append(ctxts, metaFileContext{ms: ms, tree: tree, attached: attached, docInfos: docInfos, allInfos: allInfos})
		for _, info := range allInfos {
			for _, md := range info.Malformed {
				malformed(ms.URI, md.Message, md.Span)
			}
			for _, dir := range info.Directives {
				d := dir
				d.Line = tree.Lines.Line(d.Offset)
				metaDirectives[ms.URI] = append(metaDirectives[ms.URI], d)
			}
			for ci, c := range info.Classes {
				fields := info.Fields
				if ci < len(info.ClassFields) {
					fields = info.ClassFields[ci]
				}
				span := classTagSpan(info, c.Name)
				if ci < len(info.ClassSpans) {
					span = info.ClassSpans[ci]
				}
				decls = append(decls, metaTypeDecl{
					kind: "class", name: c.Name, class: c, span: span,
					uri: ms.URI, doc: info.Doc, info: info, fields: fields,
					generics: mergeClassGenerics(c, info.Generics),
				})
			}
			for ai, a := range info.Aliases {
				span := aliasTagSpan(info, a.Name)
				if ai < len(info.AliasSpans) {
					span = info.AliasSpans[ai]
				}
				decls = append(decls, metaTypeDecl{
					kind: "alias", name: a.Name, alias: a, span: span,
					uri: ms.URI, doc: info.Doc, info: info, generics: info.Generics,
				})
			}
			for ei, e := range info.Enums {
				fields := info.Fields
				if ei < len(info.EnumFields) {
					fields = info.EnumFields[ei]
				}
				span := enumTagSpan(info, e.Name)
				if ei < len(info.EnumSpans) {
					span = info.EnumSpans[ei]
				}
				decls = append(decls, metaTypeDecl{
					kind: "enum", name: e.Name, enum: e, span: span,
					uri: ms.URI, doc: info.Doc, info: info, fields: fields,
				})
			}
		}
	}

	// Create placeholders for every meta type declaration before resolving.
	for _, d := range decls {
		if _, exists := env.Classes[d.name]; d.kind == "class" && !exists {
			cd := &ClassDef{Name: d.name, Fields: map[string]*Field{}, Origin: d.span, OriginURI: d.uri, Layer: LayerMeta}
			if d.doc != nil {
				cd.Doc = d.doc.Summary()
				cd.DocBlock = d.doc
			}
			env.Classes[d.name] = cd
		}
		if _, exists := env.Aliases[d.name]; d.kind == "alias" && !exists {
			ad := &AliasDef{Name: d.name, Origin: d.span, OriginURI: d.uri, Layer: LayerMeta}
			if d.doc != nil {
				ad.Doc = d.doc.Summary()
			}
			env.Aliases[d.name] = ad
		}
		if _, exists := env.Enums[d.name]; d.kind == "enum" && !exists {
			ed := &EnumDef{Name: d.name, Values: map[string]*Type{}, ValueOrigins: map[string]source.Span{}, ValueOriginURIs: map[string]string{}, ValueDocs: map[string]string{}, Origin: d.span, OriginURI: d.uri, Layer: LayerMeta}
			if d.doc != nil {
				ed.Doc = d.doc.Summary()
			}
			env.Enums[d.name] = ed
		}
	}

	mergeTypeDecl := func(d metaTypeDecl) {
		var unresolved []string
		switch d.kind {
		case "class":
			cd := env.Classes[d.name]
			wasExisting := cd.OriginURI != "" || cd.Origin != (source.Span{})
			if !wasExisting {
				cd.Origin, cd.OriginURI, cd.Layer = d.span, d.uri, LayerMeta
			}
			params := reuseGenericParams(&cd.Generics, genericParams(d.generics, env, &unresolved))
			// Parent.
			if d.class.Parent != "" {
				parent, ok := env.Classes[d.class.Parent]
				if !ok && !isPrimitiveName(d.class.Parent) {
					unresolved = append(unresolved, d.class.Parent)
				}
				if cd.ParentName == "" {
					cd.ParentName = d.class.Parent
					cd.Parent = parent
				} else if cd.ParentName != d.class.Parent {
					diags = append(diags, Diagnostic{
						Code:    "type-declaration-conflict",
						Message: "Conflicting parent for class '" + d.name + "': '" + cd.ParentName + "' vs '" + d.class.Parent + "'",
						Span:    d.span, URI: d.uri,
						Related: []Related{{URI: cd.OriginURI, Span: cd.Origin, Message: "Previous class declaration"}},
					})
					// Later declaration wins on conflict.
					cd.ParentName = d.class.Parent
					cd.Parent = parent
				}
			}
			for _, fs := range d.fields {
				if fs.Ann.Indexer {
					key, u1 := resolveTypeExprDiag(fs.Ann.Key, env, paramMap(params))
					val, u2 := resolveTypeExprDiag(fs.Ann.Type, env, paramMap(params))
					for _, un := range append(u1, u2...) {
						malformed(d.uri, "Unresolved type name '"+un+"' in annotation", fs.Span)
					}
					if cd.Indexer != nil && (TypeKey(cd.Indexer.Key) != TypeKey(key) || TypeKey(cd.Indexer.Value) != TypeKey(val)) {
						diags = append(diags, Diagnostic{
							Code:    "type-declaration-conflict",
							Message: "Conflicting indexer type on class '" + d.name + "'", Span: fs.Span, URI: d.uri,
							Related: []Related{{URI: cd.OriginURI, Span: cd.Origin, Message: "Previous class declaration"}},
						})
					}
					cd.Indexer = &Indexer{Key: key, Value: val}
					continue
				}
				ft, u := resolveTypeExprDiag(fs.Ann.Type, env, paramMap(params))
				for _, un := range u {
					malformed(d.uri, "Unresolved type name '"+un+"' in annotation", fs.Span)
				}
				field := &Field{Name: fs.Ann.Name, Type: ft, Optional: fs.Ann.Optional, Origin: fs.Span, OriginURI: d.uri, Doc: fs.Ann.Description}
				if existing := cd.Fields[fs.Ann.Name]; existing != nil {
					if TypeKey(existing.Type) != TypeKey(field.Type) || existing.Optional != field.Optional {
						diags = append(diags, Diagnostic{
							Code:    "type-declaration-conflict",
							Message: "Conflicting type for field '" + fs.Ann.Name + "' on class '" + d.name + "': " + existing.Type.String() + " vs " + field.Type.String(),
							Span:    fs.Span, URI: d.uri,
							Related: []Related{{URI: existing.OriginURI, Span: existing.Origin, Message: "Previous field declaration"}},
						})
						// Later declaration wins on conflict.
						*existing = *field
					}
					continue
				}
				cd.Fields[field.Name] = field
				cd.FieldOrder = append(cd.FieldOrder, field.Name)
				if cd.Doc == "" && d.doc != nil {
					cd.Doc = d.doc.Summary()
				}
			}
		case "alias":
			ad := env.Aliases[d.name]
			params := reuseGenericParams(&ad.Generics, genericParams(d.generics, env, &unresolved))
			target, u := resolveTypeExprDiag(d.alias.Type, env, paramMap(params))
			unresolved = append(unresolved, u...)
			if ad.Target != nil && TypeKey(ad.Target) != TypeKey(target) {
				diags = append(diags, Diagnostic{
					Code:    "type-declaration-conflict",
					Message: "Conflicting redefinition of alias '" + d.name + "': " + ad.Target.String() + " vs " + target.String(),
					Span:    d.span, URI: d.uri,
					Related: []Related{{URI: ad.OriginURI, Span: ad.Origin, Message: "Previous alias declaration"}},
				})
			}
			ad.Target = target
			ad.TargetExpr = d.alias.Type
			if ad.OriginURI == "" && ad.Origin == (source.Span{}) {
				ad.Origin, ad.OriginURI, ad.Layer = d.span, d.uri, LayerMeta
			}
			if d.doc != nil && ad.Doc == "" {
				ad.Doc = d.doc.Summary()
			}
		case "enum":
			ed := env.Enums[d.name]
			if ed.Layer != LayerMeta || (ed.OriginURI == "" && ed.Origin == (source.Span{})) {
				ed.Origin, ed.OriginURI, ed.Layer = d.span, d.uri, LayerMeta
			}
			if d.enum.ValueType != nil {
				vt, u := resolveTypeExprDiag(d.enum.ValueType, env, nil)
				unresolved = append(unresolved, u...)
				if ed.Underlying == nil {
					ed.Underlying = vt
					ed.UnderlyingExplicit = true
				} else if TypeKey(ed.Underlying) != TypeKey(vt) {
					diags = append(diags, Diagnostic{
						Code:    "type-declaration-conflict",
						Message: "Conflicting value type for enum '" + d.name + "': " + ed.Underlying.String() + " vs " + vt.String(),
						Span:    d.span, URI: d.uri,
						Related: []Related{{URI: ed.OriginURI, Span: ed.Origin, Message: "Previous enum declaration"}},
					})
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
				ft, u := resolveTypeExprDiag(fs.Ann.Type, env, nil)
				for _, un := range u {
					malformed(d.uri, "Unresolved type name '"+un+"' in annotation", fs.Span)
				}
				if existing := ed.Values[fs.Ann.Name]; existing != nil {
					if TypeKey(existing) != TypeKey(ft) {
						diags = append(diags, Diagnostic{
							Code:    "type-declaration-conflict",
							Message: "Conflicting value for enum '" + d.name + "' member '" + fs.Ann.Name + "'",
							Span:    fs.Span, URI: d.uri,
							Related: []Related{{URI: ed.OriginURI, Span: ed.Origin, Message: "Previous enum declaration"}},
						})
						ed.Values[fs.Ann.Name] = ft
						ed.ValueOrigins[fs.Ann.Name] = fs.Span
						ed.ValueOriginURIs[fs.Ann.Name] = d.uri
					}
					if fs.Ann.Description != "" {
						ed.ValueDocs[fs.Ann.Name] = fs.Ann.Description
					}
					continue
				}
				ed.Values[fs.Ann.Name] = ft
				ed.ValueOrigins[fs.Ann.Name] = fs.Span
				ed.ValueOriginURIs[fs.Ann.Name] = d.uri
				if fs.Ann.Description != "" {
					ed.ValueDocs[fs.Ann.Name] = fs.Ann.Description
				}
				ed.ValueOrder = append(ed.ValueOrder, fs.Ann.Name)
			}
			if d.doc != nil && ed.Doc == "" {
				ed.Doc = d.doc.Summary()
			}
		}
		seenUnresolved := map[string]bool{}
		for _, name := range unresolved {
			if seenUnresolved[name] {
				continue
			}
			seenUnresolved[name] = true
			malformed(d.uri, "Unresolved type name '"+name+"' in annotation", d.span)
		}
	}
	for _, d := range decls {
		mergeTypeDecl(d)
	}
	// Build enum underlying literal unions from values if no explicit value type.
	for _, ed := range env.Enums {
		if ed.Layer == LayerMeta && ed.Underlying == nil && len(ed.Values) > 0 {
			var ms []*Type
			for _, name := range ed.ValueOrder {
				if t := ed.Values[name]; t != nil {
					ms = append(ms, t)
				}
			}
			if len(ms) > 0 {
				ed.Underlying = Union(ms...)
			}
		}
	}

	// Predeclare table namespace globals referenced by dotted function
	// declarations so meta file order does not drop methods (e.g. a file with
	// `function API.f()` sorted before a file with `API = {}`).
	namespacePlaceholders := map[string]bool{}
	for _, c := range ctxts {
		tree := c.tree
		if tree.Root == nil {
			continue
		}
		var block *parser.Node
		for _, ch := range tree.Root.Children() {
			if ch.Kind == parser.NodeBlock {
				block = ch
				break
			}
		}
		if block == nil {
			continue
		}
		for _, stmt := range block.Children() {
			if stmt.Kind != parser.NodeFunctionStmt {
				continue
			}
			names, _, _ := functionStmtHeaderWithSep(tree, stmt)
			if len(names) < 2 {
				continue
			}
			base := names[0]
			if base == "" || env.Classes[base] != nil || env.Globals[base] != nil {
				continue
			}
			nameSpan := stmtNameSpan(tree, stmt)
			env.Globals[base] = &GlobalDef{
				Name: base, Kind: "variable", Type: NewShape(true),
				Origin: nameSpan, OriginURI: c.ms.URI, Layer: LayerMeta,
			}
			namespacePlaceholders[base] = true
		}
	}

	// Meta globals/functions.
	for _, c := range ctxts {
		tree := c.tree
		if tree.Root == nil {
			continue
		}
		var block *parser.Node
		for _, ch := range tree.Root.Children() {
			if ch.Kind == parser.NodeBlock {
				block = ch
				break
			}
		}
		if block == nil {
			continue
		}
		for _, stmt := range block.Children() {
			docInfo := DocForNode(tree, c.attached, c.docInfos, stmt)
			switch stmt.Kind {
			case parser.NodeFunctionStmt:
				names, paramsNode, lastSep := functionStmtHeaderWithSep(tree, stmt)
				if len(names) == 0 {
					continue
				}
				if len(names) > 1 {
					baseName := names[0]
					fieldName := names[len(names)-1]
					fnParams := fnParamsFromNode(tree, paramsNode)
					sig := BuildSignature(docInfo, fnParams, env, stmt.Span, c.ms.URI, func(code, msg string, span source.Span) {
						malformed(c.ms.URI, msg, span)
					})
					if !sig.ReturnAnnotated {
						// Meta stub bodies are not checked/inferred; keep
						// unannotated return values permissive rather than nil.
						sig.ReturnsPending = true
					}
					sig.Deprecated = docInfo != nil && docInfo.Deprecated
					if docInfo != nil && docInfo.Deprecated {
						sig.DeprecatedText = docInfo.DeprecatedText
					}
					isMethod := lastSep == ":"
					var ownerType *Type
					if cd := env.Classes[baseName]; cd != nil {
						ownerType = NamedClass(cd)
					} else if gd := env.Globals[baseName]; gd != nil && gd.Type != nil {
						ownerType = gd.Type
					}
					if ownerType == nil || ownerType.IsAnyLike() || ownerType.Dynamic {
						continue
					}
					nameSpan := lastFuncNameSpan(tree, stmt)
					addField := func(container *Type, seg string, ftype *Type) bool {
						container = expandForOp(container)
						switch container.Kind {
						case KindClass:
							if container.Class == nil {
								return false
							}
							cd := container.Class
							if existing := cd.Fields[seg]; existing != nil {
								if existing.Type == nil || existing.Type.IsAnyLike() || existing.Type.Kind == KindUnknown {
									existing.Type = ftype
								}
								return true
							}
							cd.Fields[seg] = &Field{Name: seg, Type: ftype, Origin: nameSpan, OriginURI: c.ms.URI}
							cd.FieldOrder = append(cd.FieldOrder, seg)
							return true
						case KindTable:
							if container.Shape == nil {
								return false
							}
							if existing := container.Shape.Fields[seg]; existing != nil {
								if existing.Type == nil || existing.Type.IsAnyLike() || existing.Type.Kind == KindUnknown {
									existing.Type = ftype
								}
								return true
							}
							container.Shape.Fields[seg] = &Field{Name: seg, Type: ftype, Origin: nameSpan, OriginURI: c.ms.URI}
							container.Shape.FieldOrder = append(container.Shape.FieldOrder, seg)
							return true
						}
						return false
					}
					validChain := true
					for _, seg := range names[1 : len(names)-1] {
						container := expandForOp(ownerType)
						var child *Type
						switch container.Kind {
						case KindClass:
							if container.Class == nil {
								validChain = false
							} else if f := container.Class.Fields[seg]; f != nil {
								child = f.Type
							}
						case KindTable:
							if container.Shape == nil {
								validChain = false
							} else if f := container.Shape.Fields[seg]; f != nil {
								child = f.Type
							}
						default:
							validChain = false
						}
						if !validChain {
							break
						}
						if child == nil {
							child = NewShape(true)
							if !addField(ownerType, seg, child) {
								validChain = false
								break
							}
						}
						ownerType = child
					}
					if !validChain {
						continue
					}
					if isMethod {
						prependImplicitSelf(sig, ownerType)
					}
					fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigWithOverloads(sig)}}
					field := &Field{
						Name: fieldName, Type: fnType, Origin: nameSpan, OriginURI: c.ms.URI,
						Method: isMethod, Doc: docSummary(docInfo),
						Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
					}
					container := expandForOp(ownerType)
					var existing *Field
					ownerKind := "table"
					if container.Kind == KindClass && container.Class != nil {
						ownerKind = "class"
						existing = container.Class.Fields[fieldName]
						if existing == nil {
							container.Class.Fields[fieldName] = field
							container.Class.FieldOrder = append(container.Class.FieldOrder, fieldName)
						}
					} else if container.Kind == KindTable && container.Shape != nil {
						existing = container.Shape.Fields[fieldName]
						if existing == nil {
							container.Shape.Fields[fieldName] = field
							container.Shape.FieldOrder = append(container.Shape.FieldOrder, fieldName)
						}
					} else {
						continue
					}
					if existing != nil {
						if TypeKey(existing.Type) != TypeKey(field.Type) || existing.Method != field.Method {
							rel := []Related{}
							if existing.OriginURI != "" || existing.Origin.Start != existing.Origin.End {
								rel = append(rel, Related{URI: existing.OriginURI, Span: existing.Origin, Message: "Previous declaration"})
							}
							diags = append(diags, Diagnostic{
								Code:    "type-declaration-conflict",
								Message: "Conflicting declaration of member '" + fieldName + "' on " + ownerKind + " '" + strings.Join(names[:len(names)-1], ".") + "': " + existing.Type.String() + " vs " + field.Type.String(),
								Span:    nameSpan, URI: c.ms.URI, Related: rel,
							})
							*existing = *field
						} else if existing.Doc == "" {
							existing.Doc = field.Doc
						}
					}
					continue
				}
				fnParams := fnParamsFromNode(tree, paramsNode)
				sig := BuildSignature(docInfo, fnParams, env, stmt.Span, c.ms.URI, func(code, msg string, span source.Span) {
					malformed(c.ms.URI, msg, span)
				})
				if !sig.ReturnAnnotated {
					sig.ReturnsPending = true
				}
				sig.Deprecated = docInfo != nil && docInfo.Deprecated
				if docInfo != nil && docInfo.Deprecated {
					sig.DeprecatedText = docInfo.DeprecatedText
				}
				fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigWithOverloads(sig)}}
				nameSpan := stmtNameSpan(tree, stmt)
				gd := &GlobalDef{
					Name: names[0], Kind: "function", Type: fnType, Signature: sig,
					Origin: nameSpan, OriginURI: c.ms.URI, Layer: LayerMeta,
					Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
				}
				if docInfo != nil {
					gd.Doc = docInfo.Doc
					gd.DocInfo = docInfo
				}
				if existing := env.Globals[names[0]]; existing != nil && existing.Layer == LayerMeta {
					if TypeKey(existing.Type) != TypeKey(gd.Type) {
						diags = append(diags, Diagnostic{
							Code:    "type-declaration-conflict",
							Message: "Conflicting declaration of global '" + names[0] + "'",
							Span:    gd.Origin, URI: c.ms.URI,
							Related: []Related{{URI: existing.OriginURI, Span: existing.Origin, Message: "Previous declaration"}},
						})
						env.Globals[names[0]] = gd
					} else if existing.Doc == nil && gd.Doc != nil {
						existing.Doc = gd.Doc
						existing.DocInfo = gd.DocInfo
					}
					continue
				}
				env.Globals[names[0]] = gd
			case parser.NodeAssignStmt, parser.NodeLocalDeclStmt:
				if stmt.Kind == parser.NodeLocalDeclStmt && (docInfo == nil || len(docInfo.Enums) == 0) {
					continue
				}
				names, rhs := plainDeclTargets(tree, stmt)
				if len(names) == 0 {
					continue
				}
				for i, nameInfo := range names {
					if nameInfo.name == "" {
						continue
					}
					var typ *Type
					var unresolved []string
					var fnSig *Signature
					if docInfo != nil && docInfo.HasType {
						typ, unresolved = resolveTypeExprDiag(docInfo.TypeExpr, env, nil)
					} else if docInfo != nil && len(docInfo.Classes) > 0 {
						if cd := env.Classes[docInfo.Classes[0].Name]; cd != nil {
							typ = NamedClass(cd)
						}
					} else if docInfo != nil && len(docInfo.Enums) > 0 {
						if ed := env.Enums[docInfo.Enums[0].Name]; ed != nil {
							// Extract literal table values from RHS if present.
							if i < len(rhs) && rhs[i] != nil && rhs[i].Kind == parser.NodeTableExpr {
								values, order, origins := extractTableConstants(tree, rhs[i])
								if len(order) > 0 {
									if ed.ValueOrigins == nil {
										ed.ValueOrigins = map[string]source.Span{}
									}
									if ed.ValueOriginURIs == nil {
										ed.ValueOriginURIs = map[string]string{}
									}
									if len(ed.Values) > 0 && !enumMapsEqual(ed.Values, values) {
										diags = append(diags, Diagnostic{
											Code:    "type-declaration-conflict",
											Message: "Conflicting redefinition of enum '" + ed.Name + "'",
											Span:    nameInfo.span, URI: c.ms.URI,
										})
									}
									if len(ed.Values) == 0 {
										for _, k := range order {
											ed.Values[k] = values[k]
											ed.ValueOrder = append(ed.ValueOrder, k)
											if sp, ok := origins[k]; ok {
												ed.ValueOrigins[k] = sp
											}
											ed.ValueOriginURIs[k] = c.ms.URI
										}
									} else if !enumMapsEqual(ed.Values, values) {
										ed.Values = map[string]*Type{}
										ed.ValueOrder = nil
										for _, k := range order {
											ed.Values[k] = values[k]
											ed.ValueOrder = append(ed.ValueOrder, k)
											if sp, ok := origins[k]; ok {
												ed.ValueOrigins[k] = sp
											}
											ed.ValueOriginURIs[k] = c.ms.URI
										}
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
							typ = enumTableShape(ed)
						}
					} else if i < len(rhs) && rhs[i] != nil {
						if rhs[i].Kind == parser.NodeFunctionExpr {
							paramsNode := functionExprParamsNode(rhs[i])
							fnSig = BuildSignature(docInfo, fnParamsFromNode(tree, paramsNode), env, rhs[i].Span, c.ms.URI, func(code, msg string, span source.Span) {
								malformed(c.ms.URI, msg, span)
							})
							if !fnSig.ReturnAnnotated {
								fnSig.ReturnsPending = true
							}
							fnSig.Deprecated = docInfo != nil && docInfo.Deprecated
							if docInfo != nil && docInfo.Deprecated {
								fnSig.DeprecatedText = docInfo.DeprecatedText
							}
							typ = &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigWithOverloads(fnSig)}}
						} else {
							// Simple literal/table constant inference for meta stubs.
							typ = inferConstantExpr(tree, rhs[i], env)
						}
					}
					if typ == nil {
						if docInfo != nil && (docInfo.Doc != nil || (docInfo.Doc != nil && docInfo.Doc.Summary() != "")) {
							typ = Any()
						} else {
							continue
						}
					}
					for _, un := range unresolved {
						malformed(c.ms.URI, "Unresolved type name '"+un+"' in annotation", docInfo.Span)
					}
					gd := &GlobalDef{
						Name: nameInfo.name, Kind: "variable", Type: typ,
						Origin: nameInfo.span, OriginURI: c.ms.URI, Layer: LayerMeta,
					}
					if fnSig != nil {
						gd.Kind = "function"
						gd.Signature = fnSig
					}
					if docInfo != nil {
						gd.Doc = docInfo.Doc
						gd.DocInfo = docInfo
						gd.Deprecated = docInfo.Deprecated
						gd.DeprecatedText = docInfo.DeprecatedText
					}
					if existing := env.Globals[nameInfo.name]; existing != nil && existing.Layer == LayerMeta {
						if namespacePlaceholders[nameInfo.name] && mergeMetaNamespaceTable(existing.Type, gd.Type) {
							delete(namespacePlaceholders, nameInfo.name)
							existing.Origin = gd.Origin
							existing.OriginURI = gd.OriginURI
							if existing.Doc == nil && gd.Doc != nil {
								existing.Doc = gd.Doc
								existing.DocInfo = gd.DocInfo
							}
							continue
						}
						if TypeKey(existing.Type) != TypeKey(gd.Type) {
							diags = append(diags, Diagnostic{
								Code:    "type-declaration-conflict",
								Message: "Conflicting declaration of global '" + nameInfo.name + "'",
								Span:    gd.Origin, URI: c.ms.URI,
								Related: []Related{{URI: existing.OriginURI, Span: existing.Origin, Message: "Previous declaration"}},
							})
							env.Globals[nameInfo.name] = gd
						} else if existing.Doc == nil && gd.Doc != nil {
							existing.Doc = gd.Doc
							existing.DocInfo = gd.DocInfo
						}
						continue
					}
					env.Globals[nameInfo.name] = gd
				}
			}
		}
	}
	// Ensure meta class parents resolved after all classes exist.
	for _, cd := range env.Classes {
		if cd.Parent == nil && cd.ParentName != "" {
			if p := env.Classes[cd.ParentName]; p != nil {
				cd.Parent = p
			}
		}
	}
	// Apply meta-file ---@diagnostic directives to annotation diagnostics.
	if len(metaDirectives) > 0 {
		suppressors := map[string]*SuppressionIndex{}
		for _, c := range ctxts {
			if len(metaDirectives[c.ms.URI]) > 0 {
				suppressors[c.ms.URI] = NewSuppressionIndex(c.ms.Source, metaDirectives[c.ms.URI])
			}
		}
		filtered := diags[:0]
		for _, d := range diags {
			if sup := suppressors[d.URI]; sup != nil && sup.Suppressed(d.Code, d.Span.Start) {
				continue
			}
			filtered = append(filtered, d)
		}
		diags = filtered
	}
	deduped := diags[:0]
	seenDiag := map[string]bool{}
	for _, d := range diags {
		key := d.URI + "\x00" + d.Code + "\x00" + d.Message + "\x00" + fmt.Sprintf("%d:%d", d.Span.Start, d.Span.End)
		if seenDiag[key] {
			continue
		}
		seenDiag[key] = true
		deduped = append(deduped, d)
	}
	diags = deduped
	return env, diags
}

type metaFileContext struct {
	ms       MetaSource
	tree     *parser.Tree
	attached map[int]*luacats.DocBlock
	docInfos map[int]*DocInfo
	allInfos []*DocInfo
}

func paramMap(params []*TypeParam) map[string]*TypeParam {
	if len(params) == 0 {
		return nil
	}
	m := make(map[string]*TypeParam, len(params))
	for _, p := range params {
		m[p.Name] = p
	}
	return m
}

func reuseGenericParams(existing *[]*TypeParam, fresh []*TypeParam) []*TypeParam {
	if existing == nil {
		return fresh
	}
	if len(*existing) == 0 {
		*existing = fresh
		return fresh
	}
	if len(fresh) == 0 {
		return *existing
	}
	out := make([]*TypeParam, len(fresh))
	for i, fp := range fresh {
		var matched *TypeParam
		for _, ep := range *existing {
			if ep != nil && ep.Name == fp.Name {
				matched = ep
				break
			}
		}
		if matched == nil {
			*existing = append(*existing, fp)
			out[i] = fp
		} else {
			out[i] = matched
		}
	}
	return out
}

func genericParams(gps []luacats.GenericParam, env *Env, unresolved *[]string) []*TypeParam {
	if len(gps) == 0 {
		return nil
	}
	var out []*TypeParam
	scope := map[string]*TypeParam{}
	for _, gp := range gps {
		tp := &TypeParam{Name: gp.Name}
		scope[gp.Name] = tp
		out = append(out, tp)
	}
	for i, gp := range gps {
		if gp.Constraint != nil {
			ct, u := resolveTypeExprDiag(gp.Constraint, env, scope)
			*unresolved = append(*unresolved, u...)
			out[i].Constraint = ct
		}
	}
	return out
}

func isPrimitiveName(name string) bool {
	switch name {
	case "nil", "boolean", "number", "string", "table", "function", "thread", "any", "unknown":
		return true
	}
	return false
}

func classTagSpan(info *DocInfo, name string) source.Span {
	if info == nil || info.Doc == nil {
		return source.Span{}
	}
	for _, tag := range info.Doc.Tags {
		if tag.Name != "class" {
			continue
		}
		if ann, err := luacats.ParseClassTag(tag); err == nil && (name == "" || ann.Name == name) {
			return tagSpan(tag)
		}
	}
	return info.Span
}
func aliasTagSpan(info *DocInfo, name string) source.Span {
	if info == nil || info.Doc == nil {
		return source.Span{}
	}
	for _, tag := range info.Doc.Tags {
		if tag.Name != "alias" {
			continue
		}
		if ann, err := luacats.ParseAliasTag(tag); err == nil && (name == "" || ann.Name == name) {
			return tagSpan(tag)
		}
	}
	return info.Span
}
func enumTagSpan(info *DocInfo, name string) source.Span {
	if info == nil || info.Doc == nil {
		return source.Span{}
	}
	for _, tag := range info.Doc.Tags {
		if tag.Name != "enum" {
			continue
		}
		if ann, err := luacats.ParseEnumTag(tag); err == nil && (name == "" || ann.Name == name) {
			return tagSpan(tag)
		}
	}
	return info.Span
}

func sigWithOverloads(primary *Signature) []*Signature {
	if primary == nil {
		return nil
	}
	out := []*Signature{primary}
	out = append(out, primary.Overloads...)
	return out
}

func functionStmtHeader(tree *parser.Tree, stmt *parser.Node) ([]string, *parser.Node) {
	var names []string
	var paramsNode *parser.Node
	for _, part := range stmt.Parts {
		if part.Node == nil {
			continue
		}
		switch part.Node.Kind {
		case parser.NodeNameExpr:
			names = append(names, TokenText(tree, FirstTokenIdx(tree, part.Node)))
		case parser.NodeFunctionParams:
			paramsNode = part.Node
		}
	}
	return names, paramsNode
}

func fnParamsFromNode(tree *parser.Tree, paramsNode *parser.Node) []FnParam {
	if paramsNode == nil {
		return nil
	}
	var out []FnParam
	for _, ch := range paramsNode.Children() {
		if ch.Kind != parser.NodeParam {
			continue
		}
		toks := ch.Tokens()
		if len(toks) == 0 {
			continue
		}
		tok := tree.Tokens[toks[0]]
		if tok.Kind == lexer.TokenOperator && tok.Text == "..." {
			out = append(out, FnParam{Name: "...", Span: tok.Span, Vararg: true})
		} else if tok.Kind == lexer.TokenIdentifier {
			out = append(out, FnParam{Name: tok.Text, Span: tok.Span})
		}
	}
	return out
}

func stmtNameSpan(tree *parser.Tree, stmt *parser.Node) source.Span {
	for _, part := range stmt.Parts {
		if part.Node != nil && part.Node.Kind == parser.NodeNameExpr {
			if idx := FirstTokenIdx(tree, part.Node); idx >= 0 {
				return tree.Tokens[idx].Span
			}
		}
	}
	return stmt.Span
}

type plainName struct {
	name string
	span source.Span
}

func plainDeclTargets(tree *parser.Tree, stmt *parser.Node) ([]plainName, []*parser.Node) {
	var names []plainName
	var rhs []*parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if !seenEq && part.Node.Kind == parser.NodeNameExpr {
				idx := FirstTokenIdx(tree, part.Node)
				if idx >= 0 && tree.Tokens[idx].Kind == lexer.TokenIdentifier {
					names = append(names, plainName{name: tree.Tokens[idx].Text, span: tree.Tokens[idx].Span})
				} else {
					names = append(names, plainName{})
				}
				continue
			}
			if seenEq {
				rhs = append(rhs, part.Node)
			}
			continue
		}
		if part.Token >= 0 && tree.Tokens[part.Token].Kind == lexer.TokenOperator && tree.Tokens[part.Token].Text == "=" {
			seenEq = true
		}
	}
	return names, rhs
}

func mergeMetaNamespaceTable(dst, src *Type) bool {
	if dst == nil || src == nil {
		return false
	}
	dt := expandForOp(dst)
	st := expandForOp(src)
	if dt.Kind != KindTable || dt.Shape == nil || st.Kind != KindTable || st.Shape == nil {
		return false
	}
	if dt.Shape.Fields == nil {
		dt.Shape.Fields = map[string]*Field{}
	}
	for _, name := range orderedFieldNames(st.Shape.Fields, st.Shape.FieldOrder) {
		if _, exists := dt.Shape.Fields[name]; exists {
			continue
		}
		if f := st.Shape.Fields[name]; f != nil {
			cp := *f
			dt.Shape.Fields[name] = &cp
			dt.Shape.FieldOrder = append(dt.Shape.FieldOrder, name)
		}
	}
	return true
}

func enumTableShape(ed *EnumDef) *Type {
	shape := &Shape{Fields: map[string]*Field{}, Open: false}
	if ed == nil {
		return NewShapeType(shape)
	}
	for _, name := range ed.ValueOrder {
		if v := ed.Values[name]; v != nil {
			f := &Field{Name: name, Type: v}
			if ed.ValueOrigins != nil {
				f.Origin = ed.ValueOrigins[name]
			}
			if ed.ValueOriginURIs != nil {
				f.OriginURI = ed.ValueOriginURIs[name]
			}
			if ed.ValueDocs != nil {
				f.Doc = ed.ValueDocs[name]
			}
			shape.Fields[name] = f
			shape.FieldOrder = append(shape.FieldOrder, name)
		}
	}
	return NewShapeType(shape)
}

func enumMapsEqual(a, b map[string]*Type) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || TypeKey(av) != TypeKey(bv) {
			return false
		}
	}
	return true
}

func extractTableConstants(tree *parser.Tree, expr *parser.Node) (map[string]*Type, []string, map[string]source.Span) {
	values := map[string]*Type{}
	origins := map[string]source.Span{}
	var order []string
	if expr == nil || expr.Kind != parser.NodeTableExpr {
		return values, order, origins
	}
	for _, field := range expr.Children() {
		if field.Kind != parser.NodeTableField {
			continue
		}
		var key string
		var keySpan source.Span
		gotKey := false
		var valNode *parser.Node
		if len(field.Parts) >= 3 && field.Parts[0].Token >= 0 && field.Parts[1].Token >= 0 {
			t0 := tree.Tokens[field.Parts[0].Token]
			t1 := tree.Tokens[field.Parts[1].Token]
			if t0.Kind == lexer.TokenIdentifier && t1.Kind == lexer.TokenOperator && t1.Text == "=" {
				key = t0.Text
				keySpan = t0.Span
				gotKey = true
				for _, part := range field.Parts[2:] {
					if part.Node != nil {
						valNode = part.Node
						break
					}
				}
			}
		}
		if !gotKey {
			// [ "key" ] = value
			for _, part := range field.Parts {
				if part.Node == nil {
					continue
				}
				if !gotKey && (part.Node.Kind == parser.NodeStringExpr || part.Node.Kind == parser.NodeLongStringExpr) {
					if idx := FirstTokenIdx(tree, part.Node); idx >= 0 {
						if decoded, ok := DecodeStringLiteral(tree.Tokens[idx].Text); ok {
							key = decoded
							keySpan = tree.Tokens[idx].Span
							gotKey = true
							continue
						}
					}
				}
				if valNode == nil {
					valNode = part.Node
				}
			}
		}
		if !gotKey || valNode == nil {
			continue
		}
		if lit := literalNodeType(tree, valNode); lit != nil {
			if _, seen := values[key]; !seen {
				order = append(order, key)
			}
			values[key] = lit
			origins[key] = keySpan
		}
	}
	return values, order, origins
}

func literalNodeType(tree *parser.Tree, n *parser.Node) *Type {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case parser.NodeUnaryExpr:
		var op string
		var operand *parser.Node
		for _, part := range n.Parts {
			if part.Node != nil {
				operand = part.Node
			} else if part.Token >= 0 {
				op = tree.Tokens[part.Token].Text
			}
		}
		if op == "-" && operand != nil && operand.Kind == parser.NodeNumberExpr {
			toks := operand.Tokens()
			if len(toks) > 0 {
				raw := "-" + tree.Tokens[toks[0]].Text
				if norm, ok := ParseNumberNormalized(raw); ok {
					return LiteralNumber(raw, norm)
				}
			}
		}
		return nil
	}
	toks := n.Tokens()
	switch n.Kind {
	case parser.NodeNumberExpr:
		if len(toks) > 0 {
			raw := tree.Tokens[toks[0]].Text
			if norm, ok := ParseNumberNormalized(raw); ok {
				return LiteralNumber(raw, norm)
			}
		}
	case parser.NodeStringExpr, parser.NodeLongStringExpr:
		if len(toks) > 0 {
			raw := tree.Tokens[toks[0]].Text
			if s, ok := DecodeStringLiteral(raw); ok {
				return LiteralString(raw, s)
			}
			return LiteralString(raw, raw)
		}
	case parser.NodeTrueExpr:
		return LiteralBool(true)
	case parser.NodeFalseExpr:
		return LiteralBool(false)
	}
	return nil
}

func functionExprParamsNode(expr *parser.Node) *parser.Node {
	if expr == nil {
		return nil
	}
	for _, part := range expr.Parts {
		if part.Node != nil && part.Node.Kind == parser.NodeFunctionParams {
			return part.Node
		}
	}
	return nil
}

func inferConstantExpr(tree *parser.Tree, n *parser.Node, env *Env) *Type {
	if lit := literalNodeType(tree, n); lit != nil {
		return lit
	}
	if n == nil {
		return nil
	}
	switch n.Kind {
	case parser.NodeTableExpr:
		return NewShape(true)
	case parser.NodeFunctionExpr:
		return Function()
	case parser.NodeNilExpr:
		return Nil()
	}
	return nil
}

// GlobalSymbols returns stable sorted meta-defined global names for queries.
func (e *Env) GlobalSymbols() []*GlobalDef {
	if e == nil {
		return nil
	}
	var out []*GlobalDef
	for _, g := range e.Globals {
		if g.Layer == LayerMeta {
			out = append(out, g)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func functionStmtHeaderWithSep(tree *parser.Tree, stmt *parser.Node) ([]string, *parser.Node, string) {
	var names []string
	var paramsNode *parser.Node
	lastSep := ""
	pendingSep := ""
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				names = append(names, TokenText(tree, FirstTokenIdx(tree, part.Node)))
				if len(names) > 1 {
					lastSep = pendingSep
				}
				pendingSep = ""
			case parser.NodeFunctionParams:
				paramsNode = part.Node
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
	return names, paramsNode, lastSep
}

func lastFuncNameSpan(tree *parser.Tree, stmt *parser.Node) source.Span {
	var last source.Span
	for _, part := range stmt.Parts {
		if part.Node != nil && part.Node.Kind == parser.NodeNameExpr {
			if idx := FirstTokenIdx(tree, part.Node); idx >= 0 {
				last = tree.Tokens[idx].Span
			}
		}
	}
	return last
}
