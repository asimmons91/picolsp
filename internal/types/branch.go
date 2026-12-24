package types

import "github.com/asimmons91/picolsp/internal/source"

// branchGuard records in-place mutations to shared type/environment state made
// while analyzing a control-flow branch. Branch-local structural types are
// cloned (and fresh types created inside the branch are marked owned), so only
// shared catalog/meta definitions and shapes need rollback. The branch's final
// states are remapped before restore runs, preserving mutations in the branch
// result without leaking them to sibling/outer code.
type branchGuard struct {
	ownedShapes map[*Shape]bool
	shapes      map[*Shape]shapeSnapshot
	classes     map[*ClassDef]classSnapshot
	enums       map[*EnumDef]enumSnapshot
}

type shapeSnapshot struct {
	shape Shape
}

type classSnapshot struct {
	parent     *ClassDef
	parentName string
	fields     map[string]*Field
	fieldOrder []string
	indexer    *Indexer
}

type enumSnapshot struct {
	values             map[string]*Type
	valueOrder         []string
	valueOrigins       map[string]source.Span
	valueOriginURIs    map[string]string
	valueDocs          map[string]string
	underlying         *Type
	underlyingExplicit bool
	origin             source.Span
	originURI          string
	layer              Layer
}

func newBranchGuard() *branchGuard {
	return &branchGuard{}
}

func (g *branchGuard) ownShape(s *Shape) {
	if g == nil || s == nil {
		return
	}
	if g.ownedShapes == nil {
		g.ownedShapes = map[*Shape]bool{}
	}
	g.ownedShapes[s] = true
}

func cloneFieldMap(in map[string]*Field) map[string]*Field {
	if in == nil {
		return nil
	}
	out := make(map[string]*Field, len(in))
	for k, f := range in {
		if f == nil {
			out[k] = nil
			continue
		}
		cp := *f
		out[k] = &cp
	}
	return out
}

func snapshotShape(s *Shape) Shape {
	cp := *s
	cp.Fields = cloneFieldMap(s.Fields)
	if s.FieldOrder != nil {
		cp.FieldOrder = append([]string(nil), s.FieldOrder...)
	}
	if s.Indexer != nil {
		idx := *s.Indexer
		cp.Indexer = &idx
	}
	return cp
}

func snapshotClass(cd *ClassDef) classSnapshot {
	return classSnapshot{
		parent:     cd.Parent,
		parentName: cd.ParentName,
		fields:     cloneFieldMap(cd.Fields),
		fieldOrder: append([]string(nil), cd.FieldOrder...),
		indexer:    cd.Indexer,
	}
}

func copySpanMap(in map[string]source.Span) map[string]source.Span {
	if in == nil {
		return nil
	}
	out := make(map[string]source.Span, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func snapshotEnum(ed *EnumDef) enumSnapshot {
	return enumSnapshot{
		values:             copyTypeMap(ed.Values),
		valueOrder:         append([]string(nil), ed.ValueOrder...),
		valueOrigins:       copySpanMap(ed.ValueOrigins),
		valueOriginURIs:    copyStringMap(ed.ValueOriginURIs),
		valueDocs:          copyStringMap(ed.ValueDocs),
		underlying:         ed.Underlying,
		underlyingExplicit: ed.UnderlyingExplicit,
		origin:             ed.Origin,
		originURI:          ed.OriginURI,
		layer:              ed.Layer,
	}
}

func copyTypeMap(in map[string]*Type) map[string]*Type {
	if in == nil {
		return nil
	}
	out := make(map[string]*Type, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (g *branchGuard) guardShape(s *Shape) {
	if g == nil || s == nil || g.ownedShapes[s] {
		return
	}
	if g.shapes == nil {
		g.shapes = map[*Shape]shapeSnapshot{}
	}
	if _, ok := g.shapes[s]; ok {
		return
	}
	g.shapes[s] = shapeSnapshot{shape: snapshotShape(s)}
}

func (g *branchGuard) guardClass(cd *ClassDef) {
	if g == nil || cd == nil {
		return
	}
	if g.classes == nil {
		g.classes = map[*ClassDef]classSnapshot{}
	}
	if _, ok := g.classes[cd]; ok {
		return
	}
	g.classes[cd] = snapshotClass(cd)
}

func (g *branchGuard) guardEnum(ed *EnumDef) {
	if g == nil || ed == nil {
		return
	}
	if g.enums == nil {
		g.enums = map[*EnumDef]enumSnapshot{}
	}
	if _, ok := g.enums[ed]; ok {
		return
	}
	g.enums[ed] = snapshotEnum(ed)
}

func (g *branchGuard) restore() {
	if g == nil {
		return
	}
	for s, snap := range g.shapes {
		*s = snap.shape
	}
	for cd, snap := range g.classes {
		cd.Parent = snap.parent
		cd.ParentName = snap.parentName
		cd.Fields = snap.fields
		cd.FieldOrder = snap.fieldOrder
		cd.Indexer = snap.indexer
	}
	for ed, snap := range g.enums {
		ed.Values = snap.values
		ed.ValueOrder = snap.valueOrder
		ed.ValueOrigins = snap.valueOrigins
		ed.ValueOriginURIs = snap.valueOriginURIs
		ed.ValueDocs = snap.valueDocs
		ed.Underlying = snap.underlying
		ed.UnderlyingExplicit = snap.underlyingExplicit
		ed.Origin = snap.origin
		ed.OriginURI = snap.originURI
		ed.Layer = snap.layer
	}
}

func (c *checker) guardShape(s *Shape) {
	if c != nil && c.branch != nil {
		c.branch.guardShape(s)
	}
}

func (c *checker) guardClass(cd *ClassDef) {
	if c != nil && c.branch != nil {
		c.branch.guardClass(cd)
	}
}

func (c *checker) guardEnum(ed *EnumDef) {
	if c != nil && c.branch != nil {
		c.branch.guardEnum(ed)
	}
}

func (c *checker) ownShape(s *Shape) {
	if c != nil && c.branch != nil {
		c.branch.ownShape(s)
	}
}

func (c *checker) ownTypeShape(t *Type) {
	if c == nil || c.branch == nil || t == nil {
		return
	}
	if t.Kind == KindTable && t.Shape != nil {
		c.branch.ownShape(t.Shape)
	}
}

// ownTypeShapes marks freshly resolved annotation/structural types as
// branch-owned. Shared named class/alias/enum definitions are not traversed.
func (c *checker) ownTypeShapes(t *Type) {
	if c == nil || c.branch == nil || t == nil {
		return
	}
	c.branch.ownTypeShapes(t, map[*Type]bool{})
}

func (g *branchGuard) ownTypeShapes(t *Type, seen map[*Type]bool) {
	if g == nil || t == nil || seen[t] {
		return
	}
	seen[t] = true
	switch t.Kind {
	case KindTable:
		if t.Shape != nil {
			g.ownShape(t.Shape)
			for _, f := range t.Shape.Fields {
				if f != nil {
					g.ownTypeShapes(f.Type, seen)
				}
			}
			if t.Shape.Indexer != nil {
				g.ownTypeShapes(t.Shape.Indexer.Key, seen)
				g.ownTypeShapes(t.Shape.Indexer.Value, seen)
			}
			g.ownTypeShapes(t.Shape.Elem, seen)
		}
	case KindUnion:
		for _, m := range t.Members {
			g.ownTypeShapes(m, seen)
		}
	case KindFunction:
		if t.Func != nil {
			for _, sig := range t.Func.Sigs {
				g.ownSignatureTypes(sig, seen)
			}
		}
	case KindClass, KindAlias, KindEnum, KindTypeParam:
		// Do not traverse shared definitions.
	}
	for _, a := range t.TypeArgs {
		g.ownTypeShapes(a, seen)
	}
	if t.Meta != nil {
		g.ownTypeShapes(t.Meta, seen)
	}
}

func (c *checker) ownSignatureTypes(sig *Signature) {
	if c == nil || c.branch == nil || sig == nil {
		return
	}
	c.branch.ownSignatureTypes(sig, map[*Type]bool{})
}

func (g *branchGuard) ownSignatureTypes(sig *Signature, seen map[*Type]bool) {
	if g == nil || sig == nil {
		return
	}
	for _, p := range sig.Params {
		g.ownTypeShapes(p.Type, seen)
	}
	for _, r := range sig.Returns {
		g.ownTypeShapes(r, seen)
	}
	for _, ov := range sig.Overloads {
		g.ownSignatureTypes(ov, seen)
	}
	for _, tp := range sig.TypeParams {
		if tp != nil && tp.Constraint != nil {
			g.ownTypeShapes(tp.Constraint, seen)
		}
	}
}
