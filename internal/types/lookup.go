package types

import "github.com/asimmons91/picolsp/internal/source"

// LookupStatus classifies field/index lookup outcomes.
type LookupStatus int

const (
	LookupFound LookupStatus = iota
	LookupMissing
	LookupUnknown
	LookupNotIndexable
)

// Member is a resolved field/method on a receiver type.
type Member struct {
	Name           string
	Type           *Type
	Optional       bool
	Method         bool
	Deprecated     bool
	DeprecatedText string
	Doc            string
	Origin         source.Span
	OriginURI      string
	Signature      *Signature
	Signatures     []*Signature
}

// LookupMember resolves a named field on t. Static/constant-string index
// lookups use the same path with allowIndexer true.
func LookupMember(t *Type, name string) (Member, LookupStatus) {
	return lookupMember(t, name, true, map[*Type]bool{})
}

// LookupIndex resolves indexing t[key] for a statically known string key.
func LookupIndex(t *Type, key *Type, keyName string, static bool) (Member, LookupStatus, *Type) {
	return lookupIndex(t, key, keyName, static, map[*Type]bool{})
}

func lookupMember(t *Type, name string, allowIndexer bool, seen map[*Type]bool) (Member, LookupStatus) {
	if t == nil {
		return Member{}, LookupUnknown
	}
	if seen[t] {
		return Member{}, LookupUnknown
	}
	seen[t] = true
	defer delete(seen, t)
	if t.IsAnyLike() || t.Dynamic {
		return Member{Type: Any()}, LookupUnknown
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		exp := expandType(t, map[*Type]bool{})
		if exp != t {
			return lookupMember(exp, name, true, seen)
		}
	}
	if t.Kind == KindUnion {
		var found []*Type
		var meta Member
		sawMissing := false
		knownAny := false
		for _, m := range t.Members {
			mem, st := lookupMember(m, name, true, seen)
			switch st {
			case LookupFound:
				found = append(found, mem.Type)
				if meta.Name == "" {
					meta = mem
				}
			case LookupMissing:
				sawMissing = true
			case LookupUnknown:
				if mem.Type != nil && !mem.Type.IsAnyLike() {
					found = append(found, mem.Type)
				} else {
					knownAny = true
				}
			}
		}
		if len(found) == 0 {
			if sawMissing && !knownAny {
				// Every closed arm lacks the field: report a missing named
				// field rather than treating the union as permissive.
				return Member{Name: name, Type: Optional(Any())}, LookupMissing
			}
			if knownAny {
				return Member{Name: name, Type: Any()}, LookupUnknown
			}
			return Member{}, LookupUnknown
		}
		if knownAny {
			found = append(found, Any())
		}
		mt := Union(found...)
		if sawMissing {
			mt = Optional(mt)
		}
		meta.Name = name
		meta.Type = mt
		return meta, LookupFound
	}
	switch t.Kind {
	case KindString:
		// PICO-8 0.2.7 strings have no metatable (API-001); byte indexing
		// works at runtime, field access yields nil rather than an error.
		return Member{Name: name, Type: Unknown()}, LookupUnknown
	case KindTable:
		if t.Shape == nil {
			return Member{Name: name, Type: Any()}, LookupUnknown
		}
		if f, ok := shapeField(t.Shape, name); ok {
			return memberFromField(f, name), LookupFound
		}
		if t.Shape.Indexer != nil && allowIndexer && indexerAcceptsNamedKey(t.Shape.Indexer) {
			return Member{Name: name, Type: t.Shape.Indexer.Value, Optional: true}, LookupFound
		}
		if mem, st := lookupMetaIndex(t, name, seen); st != LookupMissing {
			return mem, st
		}
		if t.Shape.Open {
			return Member{Name: name, Type: Any()}, LookupUnknown
		}
		return Member{Name: name, Type: Any()}, LookupMissing
	case KindClass:
		if t.Class != nil {
			if f, ok := classField(t.Class, name, map[*ClassDef]bool{}); ok {
				return memberFromField(classFieldWithSubs(t, f), name), LookupFound
			}
			if idx := indexerOf(t); idx != nil && allowIndexer && indexerAcceptsNamedKey(idx) {
				return Member{Name: name, Type: idx.Value, Optional: true}, LookupFound
			}
		}
		if mem, st := lookupMetaIndex(t, name, seen); st != LookupMissing {
			return mem, st
		}
		return Member{Name: name, Type: Any()}, LookupMissing
	case KindLiteral:
		if t.LitKind == LitString {
			return Member{Name: name, Type: Unknown()}, LookupUnknown
		}
		return Member{}, LookupNotIndexable
	case KindNil, KindBoolean, KindNumber, KindFunction, KindThread:
		return Member{}, LookupNotIndexable
	}
	return Member{}, LookupUnknown
}

func memberFromField(f *Field, fallbackName string) Member {
	name := f.Name
	if name == "" {
		name = fallbackName
	}
	ft := f.Type
	if f.Optional {
		ft = Optional(ft)
	}
	m := Member{
		Name: name, Type: ft, Optional: f.Optional, Method: f.Method,
		Deprecated: f.Deprecated, DeprecatedText: f.DeprecatedText,
		Doc: f.Doc, Origin: f.Origin, OriginURI: f.OriginURI,
	}
	if f.Type != nil && f.Type.Kind == KindFunction && f.Type.Func != nil && len(f.Type.Func.Sigs) > 0 {
		m.Signatures = f.Type.Func.Sigs
		m.Signature = f.Type.Func.Sigs[0]
		if !m.Method {
			m.Method = isMethodSignature(m.Signature)
		}
	}
	return m
}

func isMethodSignature(sig *Signature) bool {
	if sig == nil || len(sig.Params) == 0 {
		return false
	}
	p := sig.Params[0]
	return p.ImplicitSelf || p.Name == "self"
}

func lookupMetaIndex(t *Type, name string, seen map[*Type]bool) (Member, LookupStatus) {
	mt := t.Meta
	if mt == nil {
		return Member{}, LookupMissing
	}
	if mt.IsAnyLike() || mt.Dynamic {
		return Member{Name: name, Type: Any()}, LookupUnknown
	}
	idxMem, st := lookupMember(mt, "__index", false, map[*Type]bool{})
	if st != LookupFound || idxMem.Type == nil {
		// A known metatable without __index behaves like no __index; an
		// unknown/missing __index field on an open metatable is permissive.
		if st == LookupUnknown {
			return Member{Name: name, Type: Any()}, LookupUnknown
		}
		return Member{}, LookupMissing
	}
	indexType := idxMem.Type
	if indexType.IsAnyLike() {
		return Member{Name: name, Type: Any()}, LookupUnknown
	}
	expIndex := expandForOp(indexType)
	if expIndex.Kind == KindFunction && expIndex.Func != nil && len(expIndex.Func.Sigs) > 0 {
		sig := expIndex.Func.Sigs[0]
		if !sig.ReturnAnnotated {
			return Member{Name: name, Type: Any()}, LookupUnknown
		}
		ret := Any()
		if len(sig.Returns) > 0 {
			ret = sig.Returns[0]
		}
		return Member{Name: name, Type: ret}, LookupFound
	}
	// __index table/class contributes its fields to missing-field lookup.
	if mem, st := lookupMember(indexType, name, true, seen); st != LookupMissing {
		if st == LookupUnknown && mem.Type == nil {
			return Member{Name: name, Type: Any()}, LookupUnknown
		}
		return mem, st
	}
	return Member{Name: name, Type: Unknown()}, LookupUnknown
}

func shapeField(s *Shape, name string) (*Field, bool) {
	if s == nil {
		return nil, false
	}
	if f, ok := s.Fields[name]; ok {
		return f, true
	}
	if s.Class != nil {
		return classField(s.Class, name, map[*ClassDef]bool{})
	}
	return nil, false
}

func classFieldWithSubs(t *Type, f *Field) *Field {
	if f == nil || t == nil || t.Kind != KindClass || t.Class == nil || len(t.TypeArgs) == 0 || len(t.Class.Generics) == 0 {
		return f
	}
	cp := *f
	cp.Type = substituteTypeParams(f.Type, classGenericParamSubs(t.Class, t.TypeArgs), map[*Type]bool{})
	return &cp
}

func classGenericSubs(cd *ClassDef, args []*Type) map[string]*Type {
	if cd == nil || len(cd.Generics) == 0 {
		return nil
	}
	subs := map[string]*Type{}
	for i, gp := range cd.Generics {
		if i < len(args) && args[i] != nil {
			subs[gp.Name] = args[i]
		} else if gp.Constraint != nil {
			subs[gp.Name] = gp.Constraint
		} else {
			subs[gp.Name] = Any()
		}
	}
	return subs
}

func classField(cd *ClassDef, name string, seen map[*ClassDef]bool) (*Field, bool) {
	if cd == nil || seen[cd] {
		return nil, false
	}
	seen[cd] = true
	if f, ok := cd.Fields[name]; ok {
		return f, true
	}
	if cd.Parent != nil {
		return classField(cd.Parent, name, seen)
	}
	return nil, false
}

func lookupIndex(t *Type, key *Type, keyName string, static bool, seen map[*Type]bool) (Member, LookupStatus, *Type) {
	if t == nil {
		return Member{}, LookupUnknown, Any()
	}
	if seen[t] {
		return Member{}, LookupUnknown, Any()
	}
	seen[t] = true
	defer delete(seen, t)
	if t.IsAnyLike() || t.Dynamic {
		return Member{Type: Any()}, LookupUnknown, Any()
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		exp := expandType(t, map[*Type]bool{})
		if exp != t {
			return lookupIndex(exp, key, keyName, static, seen)
		}
	}
	if t.Kind == KindUnion {
		var vals []*Type
		known := false
		sawMissing := false
		for _, m := range t.Members {
			mem, st, vt := lookupIndex(m, key, keyName, static, seen)
			switch st {
			case LookupFound, LookupUnknown:
				known = true
				vals = append(vals, vt)
				_ = mem
			case LookupMissing:
				sawMissing = true
			}
		}
		if known {
			mt := Union(vals...)
			if sawMissing {
				mt = Optional(mt)
			}
			return Member{Name: keyName, Type: mt}, LookupFound, mt
		}
		if sawMissing && static {
			return Member{Name: keyName, Type: Any()}, LookupMissing, Any()
		}
		return Member{}, LookupUnknown, Any()
	}
	if t.Kind == KindString || (t.Kind == KindLiteral && t.LitKind == LitString) {
		return Member{Name: keyName, Type: String()}, LookupFound, String()
	}
	if t.Kind == KindTable && t.Shape == nil {
		return Member{Type: Any()}, LookupUnknown, Any()
	}
	if t.Kind != KindTable && t.Kind != KindClass {
		return Member{}, LookupNotIndexable, Error()
	}
	if static {
		if mem, st := lookupMember(t, keyName, true, map[*Type]bool{}); st == LookupFound {
			return mem, LookupFound, mem.Type
		} else if st == LookupUnknown {
			return Member{Name: keyName, Type: Any()}, LookupUnknown, Any()
		}
		// Missing static string field on a closed type is reported by caller.
	}
	idx := indexerOf(t)
	if idx != nil {
		if key == nil || key.IsAnyLike() || Assignable(key, idx.Key) || Assignable(idx.Key, key) {
			vt := idx.Value
			return Member{Name: keyName, Type: vt, Optional: false}, LookupFound, vt
		}
		// Key type mismatch: still return indexer value permissively.
		return Member{Name: keyName, Type: idx.Value}, LookupFound, idx.Value
	}
	if t.Kind == KindClass {
		if static {
			return Member{Name: keyName, Type: Any()}, LookupMissing, Any()
		}
		return Member{Name: keyName, Type: Any()}, LookupUnknown, Any()
	}
	if t.Kind == KindTable && t.Shape != nil {
		if t.Shape.Open {
			return Member{Name: keyName, Type: Any()}, LookupUnknown, Any()
		}
		if static {
			return Member{Name: keyName, Type: Any()}, LookupMissing, Any()
		}
		return Member{Name: keyName, Type: Any()}, LookupUnknown, Any()
	}
	return Member{}, LookupNotIndexable, Error()
}

// EnumerateMembers returns named members available on t for completion.
// known is false when t is any/unknown/dynamic or a primitive with no members.
func EnumerateMembers(t *Type, env *Env) (members []Member, known bool) {
	return enumerateMembersSeen(t, env, map[*Type]bool{})
}

func enumerateMembersSeen(t *Type, env *Env, visited map[*Type]bool) (members []Member, known bool) {
	if t == nil {
		return nil, false
	}
	if t.IsAnyLike() || t.Dynamic {
		return nil, false
	}
	if visited[t] {
		return nil, true
	}
	visited[t] = true
	defer delete(visited, t)
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		return enumerateMembersSeen(expandType(t, map[*Type]bool{}), env, visited)
	}
	if t.Kind == KindUnion {
		byName := map[string]*Member{}
		var names []string
		anyKnown := false
		for _, m := range t.Members {
			ms, k := enumerateMembersSeen(m, env, visited)
			if !k {
				continue
			}
			anyKnown = true
			for _, mem := range ms {
				if existing, ok := byName[mem.Name]; ok {
					existing.Type = Union(existing.Type, mem.Type)
				} else {
					cp := mem
					byName[mem.Name] = &cp
					names = append(names, mem.Name)
				}
			}
		}
		if !anyKnown {
			return nil, false
		}
		// Fields missing on some arm are nilable.
		for _, name := range names {
			mem := byName[name]
			presentAll := true
			for _, m := range t.Members {
				if _, st := LookupMember(m, mem.Name); st != LookupFound {
					presentAll = false
					break
				}
			}
			if !presentAll {
				mem.Type = Optional(mem.Type)
			}
		}
		for _, name := range names {
			members = append(members, *byName[name])
		}
		return members, true
	}
	switch t.Kind {
	case KindString, KindLiteral:
		if t.Kind == KindLiteral && t.LitKind != LitString {
			return nil, false
		}
		// No string methods in PICO-8 0.2.7 (API-001). Future catalogs may
		// supply them; known receiver with zero members.
		return nil, true
	case KindTable:
		if t.Shape == nil {
			return nil, false
		}
		fieldsSeen := map[string]bool{}
		collectShapeMembers(t.Shape, &members, fieldsSeen)
		if mems, _ := metaIndexMembers(t, env, visited); len(mems) > 0 {
			for _, m := range mems {
				if !fieldsSeen[m.Name] {
					fieldsSeen[m.Name] = true
					members = append(members, m)
				}
			}
		}
		return members, true
	case KindClass:
		if t.Class != nil {
			collectClassMembersForType(t, &members, map[string]bool{}, map[*ClassDef]bool{})
		}
		fieldsSeen := map[string]bool{}
		for _, m := range members {
			fieldsSeen[m.Name] = true
		}
		if mems, _ := metaIndexMembers(t, env, visited); len(mems) > 0 {
			for _, m := range mems {
				if !fieldsSeen[m.Name] {
					fieldsSeen[m.Name] = true
					members = append(members, m)
				}
			}
		}
		return members, true
	case KindNil, KindBoolean, KindNumber, KindFunction, KindThread:
		return nil, false
	}
	return nil, false
}

func indexerAcceptsNamedKey(idx *Indexer) bool {
	if idx == nil {
		return false
	}
	if idx.Key == nil || idx.Key.IsAnyLike() || idx.Key.Dynamic {
		return true
	}
	return Assignable(String(), idx.Key)
}

func setCollectedMember(out *[]Member, m Member) {
	for i := range *out {
		if (*out)[i].Name == m.Name {
			(*out)[i] = m
			return
		}
	}
	*out = append(*out, m)
}

func collectShapeMembers(s *Shape, out *[]Member, seen map[string]bool) {
	if s == nil {
		return
	}
	if s.Class != nil {
		collectClassMembers(s.Class, out, seen, map[*ClassDef]bool{})
	}
	for _, name := range orderedFieldNames(s.Fields, s.FieldOrder) {
		seen[name] = true
		if f := s.Fields[name]; f != nil {
			setCollectedMember(out, memberFromField(f, name))
		}
	}
}

func collectClassMembersForType(t *Type, out *[]Member, seen map[string]bool, seenClass map[*ClassDef]bool) {
	if t == nil || t.Kind != KindClass || t.Class == nil || seenClass[t.Class] {
		return
	}
	seenClass[t.Class] = true
	cd := t.Class
	if cd.Parent != nil {
		collectClassMembersForType(&Type{Kind: KindClass, Name: cd.Parent.Name, Class: cd.Parent}, out, seen, seenClass)
	}
	for _, name := range orderedFieldNames(cd.Fields, cd.FieldOrder) {
		seen[name] = true
		if f := cd.Fields[name]; f != nil {
			fs := classFieldWithSubs(t, f)
			if fs.Method {
				m := memberFromField(fs, name)
				m.Method = true
				setCollectedMember(out, m)
			} else {
				setCollectedMember(out, memberFromField(fs, name))
			}
		}
	}
}

func collectClassMembers(cd *ClassDef, out *[]Member, seen map[string]bool, seenClass map[*ClassDef]bool) {
	if cd == nil || seenClass[cd] {
		return
	}
	seenClass[cd] = true
	if cd.Parent != nil {
		collectClassMembers(cd.Parent, out, seen, seenClass)
	}
	for _, name := range orderedFieldNames(cd.Fields, cd.FieldOrder) {
		seen[name] = true
		if f := cd.Fields[name]; f != nil {
			if f.Method {
				m := memberFromField(f, name)
				m.Method = true
				setCollectedMember(out, m)
			} else {
				setCollectedMember(out, memberFromField(f, name))
			}
		}
	}
}

func metaIndexMembers(t *Type, env *Env, visited map[*Type]bool) ([]Member, bool) {
	if t == nil || t.Meta == nil {
		return nil, false
	}
	if t.Meta.IsAnyLike() || t.Meta.Dynamic {
		return nil, false
	}
	idxMem, st := lookupMember(t.Meta, "__index", false, map[*Type]bool{})
	if st != LookupFound || idxMem.Type == nil {
		return nil, false
	}
	expIdx := expandForOp(idxMem.Type)
	if expIdx.Kind == KindFunction {
		return nil, false
	}
	if visited[expIdx] {
		return nil, true
	}
	return enumerateMembersSeen(expIdx, env, visited)
}

func orderedFieldNames(fields map[string]*Field, order []string) []string {
	var out []string
	seen := map[string]bool{}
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
	// Stable alphabetical order for fields not in declaration order.
	for i := 0; i < len(rest); i++ {
		for j := i + 1; j < len(rest); j++ {
			if rest[j] < rest[i] {
				rest[i], rest[j] = rest[j], rest[i]
			}
		}
	}
	return append(out, rest...)
}
