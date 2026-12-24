package types

import "github.com/asimmons91/picolsp/internal/source"

// envCloneState deep-copies an Env while preserving internal type identity and
// cycles. It is used to isolate inline cart declarations and checker mutations
// from the shared workspace-folder meta environment.
type envCloneState struct {
	env        *Env
	classes    map[*ClassDef]*ClassDef
	aliases    map[*AliasDef]*AliasDef
	enums      map[*EnumDef]*EnumDef
	types      map[*Type]*Type
	sigs       map[*Signature]*Signature
	typeParams map[*TypeParam]*TypeParam
	branch     bool
	guard      *branchGuard
}

// newBranchCloneState builds a lightweight clone state for one control-flow
// branch. Structural types that can be mutated are cloned, while immutable
// catalog/meta class, alias, enum, and global definitions stay shared and are
// protected on mutation by the branch guard.
func newBranchCloneState(e *Env, guard *branchGuard) *envCloneState {
	return &envCloneState{
		env:    e,
		branch: true,
		guard:  guard,
	}
}

func (e *Env) cloneState() *envCloneState {
	ec := &envCloneState{
		env: &Env{
			Catalog:     nil,
			Classes:     make(map[string]*ClassDef, len(e.Classes)),
			Aliases:     make(map[string]*AliasDef, len(e.Aliases)),
			Enums:       make(map[string]*EnumDef, len(e.Enums)),
			Globals:     make(map[string]*GlobalDef, len(e.Globals)),
			MetaSources: make(map[string][]byte, len(e.MetaSources)),
		},
		classes:    make(map[*ClassDef]*ClassDef, len(e.Classes)),
		aliases:    make(map[*AliasDef]*AliasDef, len(e.Aliases)),
		enums:      make(map[*EnumDef]*EnumDef, len(e.Enums)),
		types:      make(map[*Type]*Type),
		sigs:       make(map[*Signature]*Signature),
		typeParams: make(map[*TypeParam]*TypeParam),
	}
	ec.env.Catalog = e.Catalog
	for uri, src := range e.MetaSources {
		ec.env.MetaSources[uri] = append([]byte(nil), src...)
	}
	// Create shells first so cyclic references resolve to cloned objects.
	for name, c := range e.Classes {
		cp := &ClassDef{
			Name: c.Name, ParentName: c.ParentName, Fields: map[string]*Field{},
			FieldOrder: append([]string(nil), c.FieldOrder...), Origin: c.Origin,
			OriginURI: c.OriginURI, Doc: c.Doc, DocBlock: c.DocBlock, Layer: c.Layer,
		}
		ec.classes[c] = cp
		ec.env.Classes[name] = cp
	}
	for name, a := range e.Aliases {
		cp := &AliasDef{
			Name: a.Name, TargetExpr: a.TargetExpr, Origin: a.Origin,
			OriginURI: a.OriginURI, Doc: a.Doc, Deprecated: a.Deprecated, Layer: a.Layer,
		}
		ec.aliases[a] = cp
		ec.env.Aliases[name] = cp
	}
	for name, en := range e.Enums {
		cp := &EnumDef{
			Name: en.Name, Values: map[string]*Type{},
			ValueOrder:   append([]string(nil), en.ValueOrder...),
			ValueOrigins: map[string]source.Span{}, ValueOriginURIs: map[string]string{}, ValueDocs: map[string]string{},
			UnderlyingExplicit: en.UnderlyingExplicit,
			Origin:             en.Origin, OriginURI: en.OriginURI, Doc: en.Doc, Deprecated: en.Deprecated, Layer: en.Layer,
		}
		for k, v := range en.ValueOrigins {
			cp.ValueOrigins[k] = v
		}
		for k, v := range en.ValueOriginURIs {
			cp.ValueOriginURIs[k] = v
		}
		for k, v := range en.ValueDocs {
			cp.ValueDocs[k] = v
		}
		ec.enums[en] = cp
		ec.env.Enums[name] = cp
	}
	for name, g := range e.Globals {
		cp := &GlobalDef{
			Name: g.Name, Kind: g.Kind, Doc: g.Doc, DocInfo: g.DocInfo,
			Deprecated: g.Deprecated, DeprecatedText: g.DeprecatedText,
			Origin: g.Origin, OriginURI: g.OriginURI, Layer: g.Layer, Builtin: g.Builtin,
		}
		ec.env.Globals[name] = cp
	}
	// Fill class definitions.
	for orig, cp := range ec.classes {
		if orig.Parent != nil {
			if p, ok := ec.classes[orig.Parent]; ok {
				cp.Parent = p
			} else {
				cp.Parent = ec.cloneClassDef(orig.Parent)
			}
		}
		for _, name := range orderedFieldNames(orig.Fields, orig.FieldOrder) {
			f := orig.Fields[name]
			if f == nil {
				continue
			}
			cp.Fields[name] = ec.cloneField(f)
			cp.FieldOrder = appendUnique(cp.FieldOrder, name)
		}
		if orig.Indexer != nil {
			cp.Indexer = &Indexer{Key: ec.cloneType(orig.Indexer.Key), Value: ec.cloneType(orig.Indexer.Value)}
		}
		for _, gp := range orig.Generics {
			cp.Generics = append(cp.Generics, ec.cloneTypeParam(gp))
		}
	}
	// Fill aliases/enums.
	for orig, cp := range ec.aliases {
		cp.Target = ec.cloneType(orig.Target)
		for _, gp := range orig.Generics {
			cp.Generics = append(cp.Generics, ec.cloneTypeParam(gp))
		}
	}
	for orig, cp := range ec.enums {
		for k, v := range orig.Values {
			cp.Values[k] = ec.cloneType(v)
		}
		cp.Underlying = ec.cloneType(orig.Underlying)
	}
	// Fill globals.
	for name, orig := range e.Globals {
		cp := ec.env.Globals[name]
		cp.Type = ec.cloneType(orig.Type)
		if orig.Signature != nil {
			cp.Signature = ec.cloneSignature(orig.Signature)
		}
	}
	return ec
}

func appendUnique(in []string, s string) []string {
	for _, v := range in {
		if v == s {
			return in
		}
	}
	return append(in, s)
}

func (ec *envCloneState) cloneClassDef(orig *ClassDef) *ClassDef {
	if orig == nil {
		return nil
	}
	if cp, ok := ec.classes[orig]; ok {
		return cp
	}
	cp := &ClassDef{
		Name: orig.Name, ParentName: orig.ParentName, Fields: map[string]*Field{},
		FieldOrder: append([]string(nil), orig.FieldOrder...), Origin: orig.Origin,
		OriginURI: orig.OriginURI, Doc: orig.Doc, DocBlock: orig.DocBlock, Layer: orig.Layer,
	}
	ec.classes[orig] = cp
	if orig.Parent != nil {
		cp.Parent = ec.cloneClassDef(orig.Parent)
	}
	for _, name := range orderedFieldNames(orig.Fields, orig.FieldOrder) {
		if f := orig.Fields[name]; f != nil {
			cp.Fields[name] = ec.cloneField(f)
		}
	}
	if orig.Indexer != nil {
		cp.Indexer = &Indexer{Key: ec.cloneType(orig.Indexer.Key), Value: ec.cloneType(orig.Indexer.Value)}
	}
	for _, gp := range orig.Generics {
		cp.Generics = append(cp.Generics, ec.cloneTypeParam(gp))
	}
	return cp
}

func (ec *envCloneState) cloneField(f *Field) *Field {
	if f == nil {
		return nil
	}
	cp := *f
	cp.Type = ec.cloneType(f.Type)
	return &cp
}

func (ec *envCloneState) cloneTypeParam(tp *TypeParam) *TypeParam {
	if tp == nil {
		return nil
	}
	if cp, ok := ec.typeParams[tp]; ok {
		return cp
	}
	cp := &TypeParam{Name: tp.Name}
	if ec.typeParams == nil {
		ec.typeParams = map[*TypeParam]*TypeParam{}
	}
	ec.typeParams[tp] = cp
	cp.Constraint = ec.cloneType(tp.Constraint)
	return cp
}

func (ec *envCloneState) cloneType(t *Type) *Type {
	if t == nil {
		return nil
	}
	if ec.branch {
		switch t.Kind {
		case KindNil, KindBoolean, KindNumber, KindString, KindThread, KindAny, KindUnknown, KindError, KindLiteral, KindInvalid:
			// Immutable scalar types can be shared safely; checker mutations
			// clone or replace them before changing any fields.
			return t
		}
	}
	if ec.types == nil {
		ec.types = map[*Type]*Type{}
	}
	if cp, ok := ec.types[t]; ok {
		return cp
	}
	cp := &Type{
		Kind: t.Kind, LitKind: t.LitKind, LitValue: t.LitValue, LitRaw: t.LitRaw,
		Name: t.Name, Dynamic: t.Dynamic,
	}
	ec.types[t] = cp
	switch t.Kind {
	case KindClass:
		if t.Class != nil {
			if ec.branch {
				cp.Class = t.Class
			} else {
				cp.Class = ec.cloneClassDef(t.Class)
			}
		}
		cp.TypeArgs = ec.cloneTypes(t.TypeArgs)
	case KindAlias:
		if ec.branch {
			cp.Alias = t.Alias
		} else {
			cp.Alias = ec.cloneAlias(t.Alias)
		}
		cp.TypeArgs = ec.cloneTypes(t.TypeArgs)
	case KindEnum:
		if ec.branch {
			cp.Enum = t.Enum
		} else {
			cp.Enum = ec.cloneEnum(t.Enum)
		}
		cp.TypeArgs = ec.cloneTypes(t.TypeArgs)
	case KindTypeParam:
		cp.TypeParam = ec.cloneTypeParam(t.TypeParam)
	case KindUnion:
		cp.Members = ec.cloneTypes(t.Members)
	case KindTable:
		if t.Shape != nil {
			s := &Shape{
				Fields:     make(map[string]*Field, len(t.Shape.Fields)),
				FieldOrder: append([]string(nil), t.Shape.FieldOrder...),
				Open:       t.Shape.Open, Array: t.Shape.Array,
			}
			if t.Shape.Class != nil {
				if ec.branch {
					s.Class = t.Shape.Class
				} else {
					s.Class = ec.cloneClassDef(t.Shape.Class)
				}
			}
			for k, f := range t.Shape.Fields {
				s.Fields[k] = ec.cloneField(f)
			}
			if t.Shape.Indexer != nil {
				s.Indexer = &Indexer{Key: ec.cloneType(t.Shape.Indexer.Key), Value: ec.cloneType(t.Shape.Indexer.Value)}
			}
			s.Elem = ec.cloneType(t.Shape.Elem)
			cp.Shape = s
			if ec.branch && ec.guard != nil {
				ec.guard.ownShape(s)
			}
		}
	case KindFunction:
		if t.Func != nil {
			nf := &FunctionType{}
			for _, sig := range t.Func.Sigs {
				nf.Sigs = append(nf.Sigs, ec.cloneSignature(sig))
			}
			cp.Func = nf
		}
	}
	cp.Meta = ec.cloneType(t.Meta)
	return cp
}

func (ec *envCloneState) cloneSignatures(in []*Signature) []*Signature {
	if len(in) == 0 {
		return nil
	}
	out := make([]*Signature, len(in))
	for i, sig := range in {
		out[i] = ec.cloneSignature(sig)
	}
	return out
}

func (ec *envCloneState) cloneTypes(in []*Type) []*Type {
	if len(in) == 0 {
		return nil
	}
	out := make([]*Type, len(in))
	for i, t := range in {
		out[i] = ec.cloneType(t)
	}
	return out
}

func (ec *envCloneState) cloneAlias(a *AliasDef) *AliasDef {
	if a == nil {
		return nil
	}
	if cp, ok := ec.aliases[a]; ok {
		return cp
	}
	cp := &AliasDef{
		Name: a.Name, TargetExpr: a.TargetExpr, Origin: a.Origin,
		OriginURI: a.OriginURI, Doc: a.Doc, Deprecated: a.Deprecated, Layer: a.Layer,
	}
	ec.aliases[a] = cp
	cp.Target = ec.cloneType(a.Target)
	for _, gp := range a.Generics {
		cp.Generics = append(cp.Generics, ec.cloneTypeParam(gp))
	}
	return cp
}

func (ec *envCloneState) cloneEnum(en *EnumDef) *EnumDef {
	if en == nil {
		return nil
	}
	if cp, ok := ec.enums[en]; ok {
		return cp
	}
	cp := &EnumDef{
		Name: en.Name, Values: map[string]*Type{},
		ValueOrder:   append([]string(nil), en.ValueOrder...),
		ValueOrigins: map[string]source.Span{}, ValueOriginURIs: map[string]string{}, ValueDocs: map[string]string{},
		UnderlyingExplicit: en.UnderlyingExplicit,
		Origin:             en.Origin, OriginURI: en.OriginURI, Doc: en.Doc, Deprecated: en.Deprecated, Layer: en.Layer,
	}
	for k, v := range en.ValueOrigins {
		cp.ValueOrigins[k] = v
	}
	for k, v := range en.ValueOriginURIs {
		cp.ValueOriginURIs[k] = v
	}
	for k, v := range en.ValueDocs {
		cp.ValueDocs[k] = v
	}
	ec.enums[en] = cp
	for k, v := range en.Values {
		cp.Values[k] = ec.cloneType(v)
	}
	cp.Underlying = ec.cloneType(en.Underlying)
	return cp
}

func (ec *envCloneState) cloneSignature(sig *Signature) *Signature {
	if sig == nil {
		return nil
	}
	if cp, ok := ec.sigs[sig]; ok {
		return cp
	}
	cp := *sig
	if ec.sigs == nil {
		ec.sigs = map[*Signature]*Signature{}
	}
	ec.sigs[sig] = &cp
	cp.Params = nil
	for _, p := range sig.Params {
		np := p
		np.Type = ec.cloneType(p.Type)
		cp.Params = append(cp.Params, np)
	}
	cp.Returns = ec.cloneTypes(sig.Returns)
	cp.ParamSpans = append([]source.Span(nil), sig.ParamSpans...)
	cp.ReturnSpans = append([]source.Span(nil), sig.ReturnSpans...)
	cp.Overloads = nil
	for _, ov := range sig.Overloads {
		cp.Overloads = append(cp.Overloads, ec.cloneSignature(ov))
	}
	cp.TypeParams = nil
	for _, tp := range sig.TypeParams {
		cp.TypeParams = append(cp.TypeParams, ec.cloneTypeParam(tp))
	}
	return &cp
}
