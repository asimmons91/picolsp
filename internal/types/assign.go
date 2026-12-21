package types

import "strings"

// Assignable reports whether a value of type src can be used where dst is
// expected. any/unknown/error suppress mismatches and are treated as
// compatible.
func Assignable(src, dst *Type) bool {
	return assignable(src, dst, map[typePair]bool{})
}

type typePair struct {
	a, b *Type
}

func assignable(src, dst *Type, seen map[typePair]bool) bool {
	if src == nil || dst == nil {
		return true
	}
	if src.IsAnyLike() || dst.IsAnyLike() {
		return true
	}
	// Dynamic values are permissive escapes.
	if src.Dynamic {
		return true
	}
	if src.Kind == KindAlias || src.Kind == KindEnum || src.Kind == KindTypeParam {
		exp := expandType(src, map[*Type]bool{})
		if exp != src {
			return assignable(exp, dst, seen)
		}
	}
	if dst.Kind == KindAlias || dst.Kind == KindEnum || dst.Kind == KindTypeParam {
		exp := expandType(dst, map[*Type]bool{})
		if exp != dst {
			return assignable(src, exp, seen)
		}
	}
	pair := typePair{src, dst}
	if seen[pair] {
		return true
	}
	seen[pair] = true
	defer delete(seen, pair)

	if src.Kind == KindUnion {
		for _, m := range src.Members {
			if !assignable(m, dst, seen) {
				return false
			}
		}
		return true
	}
	if dst.Kind == KindUnion {
		for _, m := range dst.Members {
			if assignable(src, m, seen) {
				return true
			}
		}
		return false
	}
	if src.Kind == KindLiteral {
		if dst.Kind == KindLiteral {
			return src.LitKind == dst.LitKind && src.LitValue == dst.LitValue
		}
		base := BaseOfLiteral(src)
		if base != nil {
			return assignable(base, dst, seen)
		}
		return false
	}
	if dst.Kind == KindLiteral {
		return false
	}
	switch dst.Kind {
	case KindNil:
		return src.Kind == KindNil
	case KindBoolean, KindNumber, KindString, KindThread:
		return src.Kind == dst.Kind
	case KindTable:
		if dst.Shape == nil {
			return src.Kind == KindTable || src.Kind == KindClass
		}
		if src.Kind != KindTable && src.Kind != KindClass {
			return false
		}
		return assignStruct(src, dst, seen)
	case KindClass:
		if src.Kind != KindTable && src.Kind != KindClass {
			return false
		}
		return assignStruct(src, dst, seen)
	case KindFunction:
		if dst.Func == nil {
			return src.Kind == KindFunction
		}
		if src.Kind != KindFunction || src.Func == nil {
			return false
		}
		for _, ds := range dst.Func.Sigs {
			matched := false
			for _, ss := range src.Func.Sigs {
				if signatureAssignable(ss, ds, seen) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	case KindAny, KindUnknown, KindError:
		return true
	}
	return false
}

func signatureAssignable(src, dst *Signature, seen map[typePair]bool) bool {
	if src == nil || dst == nil {
		return true
	}
	srcMin, srcMax, srcVar := signatureArity(src)
	dstMin, dstMax, dstVar := signatureArity(dst)
	if srcMin > dstMin {
		return false
	}
	if !srcVar {
		if dstVar {
			return false
		}
		if srcMax < dstMax {
			return false
		}
	}
	maxCompare := srcMax
	if dstMax < maxCompare {
		maxCompare = dstMax
	}
	for i := 0; i < maxCompare && i < len(dst.Params) && i < len(src.Params); i++ {
		if !assignable(dst.Params[i].Type, src.Params[i].Type, seen) {
			return false
		}
	}
	// Return covariance position-wise.
	for i, dr := range dst.Returns {
		var sr *Type
		if i < len(src.Returns) {
			sr = src.Returns[i]
		} else {
			sr = Nil()
		}
		if !assignable(sr, dr, seen) {
			return false
		}
	}
	return true
}

func signatureArity(sig *Signature) (min, max int, vararg bool) {
	for i, p := range sig.Params {
		if p.Vararg {
			vararg = true
			continue
		}
		if paramRequired(p) {
			min = i + 1
		}
	}
	max = len(sig.Params)
	return min, max, vararg
}

func assignStruct(src, dst *Type, seen map[typePair]bool) bool {
	if src.Dynamic {
		return true
	}
	dstFields := allFields(dst)
	srcFields := allFields(src)
	for name, df := range dstFields {
		sf, ok := srcFields[name]
		if !ok {
			if df.Optional || fieldIsMethod(df) {
				continue
			}
			return false
		}
		srcType := sf.Type
		if sf.Optional {
			srcType = Optional(sf.Type)
		}
		dstType := df.Type
		if df.Optional {
			dstType = Optional(dstType)
		}
		if !assignable(srcType, dstType, seen) {
			return false
		}
	}
	di := indexerOf(dst)
	if di != nil {
		si := indexerOf(src)
		if si != nil {
			if !assignable(di.Key, si.Key, seen) || !assignable(si.Value, di.Value, seen) {
				return false
			}
		} else {
			// Plain field tables can satisfy an indexer when all fields have
			// compatible values and the indexer key accepts strings.
			if src.Kind == KindTable && src.Shape != nil && len(src.Shape.Fields) > 0 {
				if !assignable(String(), di.Key, seen) && !di.Key.IsAnyLike() {
					// A plain record can satisfy a literal-keyed indexer when
					// every static field key matches the literal key type.
					for name := range src.Shape.Fields {
						keyLit := LiteralString(name, name)
						if !assignable(keyLit, di.Key, seen) {
							return false
						}
					}
				}
				for _, sf := range src.Shape.Fields {
					if !assignable(sf.Type, di.Value, seen) {
						return false
					}
				}
			} else if src.Kind == KindTable && src.Shape != nil && src.Shape.Open {
				return true
			} else if src.Kind == KindClass {
				// Classes with no declared indexer cannot be indexed for
				// arbitrary keys; fields were already checked above.
				if len(srcFields) == 0 {
					if !assignable(String(), di.Key, seen) && !di.Key.IsAnyLike() {
						return false
					}
				} else {
					if !assignable(String(), di.Key, seen) && !di.Key.IsAnyLike() {
						return false
					}
					for _, sf := range srcFields {
						if !assignable(sf.Type, di.Value, seen) {
							return false
						}
					}
				}
			} else if !src.IsAnyLike() {
				return false
			}
		}
	}
	return true
}

func allFields(t *Type) map[string]*Field {
	out := map[string]*Field{}
	if t == nil {
		return out
	}
	switch t.Kind {
	case KindTable:
		if t.Shape == nil {
			return out
		}
		// Parent/class fields if shape wraps a class.
		if t.Shape.Class != nil {
			mergeClassFields(t.Shape.Class, out, map[*ClassDef]bool{})
		}
		for k, f := range t.Shape.Fields {
			out[k] = f
		}
	case KindClass:
		if t.Class != nil {
			var subs map[*TypeParam]*Type
			if len(t.TypeArgs) > 0 {
				subs = classGenericParamSubs(t.Class, t.TypeArgs)
			}
			mergeClassFieldsSubs(t.Class, out, map[*ClassDef]bool{}, subs)
		}
	}
	return out
}

func mergeClassFieldsSubs(cd *ClassDef, out map[string]*Field, seen map[*ClassDef]bool, subs map[*TypeParam]*Type) {
	if cd == nil || seen[cd] {
		return
	}
	seen[cd] = true
	if cd.Parent != nil {
		mergeClassFieldsSubs(cd.Parent, out, seen, subs)
	}
	for k, f := range cd.Fields {
		if len(subs) > 0 && f.Type != nil {
			nf := *f
			nf.Type = substituteTypeParams(f.Type, subs, map[*Type]bool{})
			out[k] = &nf
		} else {
			out[k] = f
		}
	}
}

func mergeClassFields(cd *ClassDef, out map[string]*Field, seen map[*ClassDef]bool) {
	if cd == nil || seen[cd] {
		return
	}
	seen[cd] = true
	if cd.Parent != nil {
		mergeClassFields(cd.Parent, out, seen)
	}
	for k, f := range cd.Fields {
		out[k] = f
	}
}

func indexerOf(t *Type) *Indexer {
	return indexerOfSeen(t, map[*ClassDef]bool{})
}

func indexerOfSeen(t *Type, seen map[*ClassDef]bool) *Indexer {
	if t == nil {
		return nil
	}
	if t.Kind == KindTable && t.Shape != nil {
		if t.Shape.Indexer != nil {
			return t.Shape.Indexer
		}
		if t.Shape.Array && t.Shape.Elem != nil {
			return &Indexer{Key: Number(), Value: t.Shape.Elem}
		}
		return nil
	}
	if t.Kind == KindClass && t.Class != nil {
		cd := t.Class
		if seen[cd] {
			return nil
		}
		seen[cd] = true
		if cd.Indexer != nil {
			if len(t.TypeArgs) > 0 && len(cd.Generics) > 0 {
				subs := classGenericParamSubs(cd, t.TypeArgs)
				return &Indexer{
					Key:   substituteTypeParams(cd.Indexer.Key, subs, map[*Type]bool{}),
					Value: substituteTypeParams(cd.Indexer.Value, subs, map[*Type]bool{}),
				}
			}
			return cd.Indexer
		}
		if cd.Parent != nil {
			return indexerOfSeen(NamedClass(cd.Parent), seen)
		}
	}
	return nil
}

// expandType expands top-level aliases, enums, and type parameters. It keeps
// original type pointers for display; assignability/operations call it.
func expandType(t *Type, seen map[*Type]bool) *Type {
	return expandTypeSeen(t, seen, map[*AliasDef]bool{})
}

func expandTypeSeen(t *Type, seen map[*Type]bool, aliasSeen map[*AliasDef]bool) *Type {
	if t == nil || seen[t] {
		return Any()
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind {
	case KindAlias:
		if t.Alias == nil || t.Alias.Target == nil {
			return Any()
		}
		if aliasSeen[t.Alias] {
			return Any()
		}
		aliasSeen[t.Alias] = true
		defer delete(aliasSeen, t.Alias)
		target := t.Alias.Target
		if t.Alias.Generics != nil && len(t.TypeArgs) > 0 {
			subs := map[string]*Type{}
			for i, gp := range t.Alias.Generics {
				if i < len(t.TypeArgs) {
					subs[gp.Name] = t.TypeArgs[i]
				} else if gp.Constraint != nil {
					subs[gp.Name] = gp.Constraint
				} else {
					subs[gp.Name] = Any()
				}
			}
			target = substituteType(target, subs, map[*Type]bool{})
		}
		return expandTypeSeen(target, seen, aliasSeen)
	case KindEnum:
		if t.Enum == nil {
			return Any()
		}
		if t.Enum.Underlying != nil {
			return expandTypeSeen(t.Enum.Underlying, seen, aliasSeen)
		}
		var ms []*Type
		for _, name := range t.Enum.ValueOrder {
			if v := t.Enum.Values[name]; v != nil {
				ms = append(ms, v)
			}
		}
		if len(ms) == 0 {
			return Any()
		}
		return Union(ms...)
	case KindTypeParam:
		if t.TypeParam != nil && t.TypeParam.Constraint != nil {
			return expandTypeSeen(t.TypeParam.Constraint, seen, aliasSeen)
		}
		return Any()
	}
	return t
}

// substituteTypeParams substitutes only the specific class type-parameter
// objects in subs, preserving method-level generics that shadow a class name.
func substituteTypeParams(t *Type, subs map[*TypeParam]*Type, seen map[*Type]bool) *Type {
	if t == nil || len(subs) == 0 {
		return t
	}
	if seen[t] {
		return t
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind {
	case KindTypeParam:
		if t.TypeParam != nil {
			if rep, ok := subs[t.TypeParam]; ok && len(t.TypeArgs) == 0 {
				return rep
			}
		}
		return t
	case KindClass, KindAlias, KindEnum:
		if len(t.TypeArgs) > 0 {
			cp := *t
			cp.TypeArgs = nil
			for _, a := range t.TypeArgs {
				cp.TypeArgs = append(cp.TypeArgs, substituteTypeParams(a, subs, seen))
			}
			cp.Meta = substituteTypeParams(t.Meta, subs, seen)
			return &cp
		}
		if t.Meta != nil {
			cp := *t
			cp.Meta = substituteTypeParams(t.Meta, subs, seen)
			return &cp
		}
		return t
	case KindUnion:
		ms := make([]*Type, 0, len(t.Members))
		for _, m := range t.Members {
			ms = append(ms, substituteTypeParams(m, subs, seen))
		}
		return Union(ms...)
	case KindTable:
		if t.Shape == nil {
			return t
		}
		cp := *t
		sh := *t.Shape
		sh.Fields = make(map[string]*Field, len(t.Shape.Fields))
		for k, f := range t.Shape.Fields {
			if f == nil {
				continue
			}
			nf := *f
			nf.Type = substituteTypeParams(f.Type, subs, seen)
			sh.Fields[k] = &nf
		}
		if t.Shape.Indexer != nil {
			sh.Indexer = &Indexer{
				Key:   substituteTypeParams(t.Shape.Indexer.Key, subs, seen),
				Value: substituteTypeParams(t.Shape.Indexer.Value, subs, seen),
			}
		}
		sh.Elem = substituteTypeParams(t.Shape.Elem, subs, seen)
		cp.Shape = &sh
		cp.Meta = substituteTypeParams(t.Meta, subs, seen)
		return &cp
	case KindFunction:
		if t.Func == nil {
			return t
		}
		cp := *t
		nf := &FunctionType{}
		for _, sig := range t.Func.Sigs {
			ns := *sig
			ns.Params = make([]Param, len(sig.Params))
			for i, p := range sig.Params {
				np := p
				np.Type = substituteTypeParams(p.Type, subs, seen)
				ns.Params[i] = np
			}
			ns.Returns = nil
			for _, r := range sig.Returns {
				ns.Returns = append(ns.Returns, substituteTypeParams(r, subs, seen))
			}
			nf.Sigs = append(nf.Sigs, &ns)
		}
		cp.Func = nf
		cp.Meta = substituteTypeParams(t.Meta, subs, seen)
		return &cp
	}
	return t
}

func classGenericParamSubs(cd *ClassDef, args []*Type) map[*TypeParam]*Type {
	if cd == nil || len(cd.Generics) == 0 {
		return nil
	}
	subs := make(map[*TypeParam]*Type, len(cd.Generics))
	for i, gp := range cd.Generics {
		if i < len(args) && args[i] != nil {
			subs[gp] = args[i]
		} else if gp.Constraint != nil {
			subs[gp] = gp.Constraint
		} else {
			subs[gp] = Any()
		}
	}
	return subs
}

func substituteType(t *Type, subs map[string]*Type, seen map[*Type]bool) *Type {
	if t == nil || len(subs) == 0 {
		return t
	}
	if seen[t] {
		return t
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind {
	case KindTypeParam, KindClass, KindAlias, KindEnum:
		if rep, ok := subs[t.Name]; ok && len(t.TypeArgs) == 0 {
			return rep
		}
		if len(t.TypeArgs) > 0 {
			cp := *t
			cp.TypeArgs = nil
			for _, a := range t.TypeArgs {
				cp.TypeArgs = append(cp.TypeArgs, substituteType(a, subs, seen))
			}
			return &cp
		}
		return t
	case KindUnion:
		var ms []*Type
		for _, m := range t.Members {
			ms = append(ms, substituteType(m, subs, seen))
		}
		return Union(ms...)
	case KindTable:
		if t.Shape == nil {
			return t
		}
		cp := *t
		s := *t.Shape
		s.Fields = make(map[string]*Field, len(t.Shape.Fields))
		for k, f := range t.Shape.Fields {
			nf := *f
			nf.Type = substituteType(f.Type, subs, seen)
			s.Fields[k] = &nf
		}
		if t.Shape.Indexer != nil {
			s.Indexer = &Indexer{
				Key:   substituteType(t.Shape.Indexer.Key, subs, seen),
				Value: substituteType(t.Shape.Indexer.Value, subs, seen),
			}
		}
		if t.Shape.Elem != nil {
			s.Elem = substituteType(t.Shape.Elem, subs, seen)
		}
		cp.Shape = &s
		return &cp
	case KindFunction:
		if t.Func == nil {
			return t
		}
		nf := &FunctionType{}
		for _, sig := range t.Func.Sigs {
			ns := *sig
			ns.Params = nil
			for _, p := range sig.Params {
				np := p
				np.Type = substituteType(p.Type, subs, seen)
				ns.Params = append(ns.Params, np)
			}
			ns.Returns = nil
			for _, r := range sig.Returns {
				ns.Returns = append(ns.Returns, substituteType(r, subs, seen))
			}
			nf.Sigs = append(nf.Sigs, &ns)
		}
		cp := *t
		cp.Func = nf
		return &cp
	}
	return t
}

// DefiniteMismatch reports whether a diagnostic should be emitted for using
// actual where expected applies per the "definite mismatch" rule.
func DefiniteMismatch(actual, expected *Type) bool {
	if actual == nil || expected == nil {
		return false
	}
	if actual.ContainsAnyLike() || expected.ContainsAnyLike() {
		return false
	}
	if containsAnyExpanded(actual, map[*Type]bool{}) || containsAnyExpanded(expected, map[*Type]bool{}) {
		return false
	}
	return !Assignable(actual, expected)
}

func containsAnyExpanded(t *Type, seen map[*Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if t.IsAnyLike() || t.Dynamic {
		return true
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if containsAnyExpanded(m, seen) {
				return true
			}
		}
	}
	if t.Kind == KindAlias && t.Alias != nil && t.Alias.Target != nil {
		return containsAnyExpanded(t.Alias.Target, seen)
	}
	if t.Kind == KindEnum && t.Enum != nil && t.Enum.Underlying != nil {
		return containsAnyExpanded(t.Enum.Underlying, seen)
	}
	if t.Kind == KindTypeParam {
		if t.TypeParam == nil || t.TypeParam.Constraint == nil {
			return true
		}
		return containsAnyExpanded(t.TypeParam.Constraint, seen)
	}
	return false
}

// TypesEqual reports structural equality via canonical display keys with
// alias/enum expansion, used for declaration merge conflicts.
func TypesEqual(a, b *Type) bool {
	return TypeKey(a) == TypeKey(b) || TypeKey(expandType(a, map[*Type]bool{})) == TypeKey(expandType(b, map[*Type]bool{}))
}

// SplitOptional returns the non-nil type and whether nil was included.
func SplitOptional(t *Type) (*Type, bool) {
	if t == nil {
		return Any(), false
	}
	if t.Kind == KindUnion {
		var ms []*Type
		hasNil := false
		for _, m := range t.Members {
			if m.Kind == KindNil {
				hasNil = true
				continue
			}
			ms = append(ms, m)
		}
		if hasNil {
			if len(ms) == 0 {
				return Nil(), true
			}
			return Union(ms...), true
		}
	}
	if t.Kind == KindNil {
		return Nil(), true
	}
	return t, false
}

// TruthyPart removes nil and false from a type; FalsyPart keeps them.
func TruthyPart(t *Type) *Type {
	if t == nil {
		return Any()
	}
	if t.Kind == KindUnion {
		var ms []*Type
		for _, m := range t.Members {
			if m.Kind == KindNil || (m.Kind == KindLiteral && m.LitKind == LitBoolean && m.LitValue == "false") || m.Kind == KindBoolean {
				if m.Kind == KindBoolean {
					// boolean may be true or false; truthy part is literal true.
					ms = append(ms, LiteralBool(true))
				}
				continue
			}
			ms = append(ms, m)
		}
		if len(ms) == 0 {
			return Any()
		}
		return Union(ms...)
	}
	if t.Kind == KindNil {
		return Any()
	}
	if t.Kind == KindBoolean {
		return LiteralBool(true)
	}
	if t.Kind == KindLiteral && t.LitKind == LitBoolean && t.LitValue == "false" {
		return Any()
	}
	return t
}

// FalsyPart keeps only nil/false-capable members.
func FalsyPart(t *Type) *Type {
	if t == nil {
		return Any()
	}
	if t.Kind == KindUnion {
		var ms []*Type
		for _, m := range t.Members {
			fp := FalsyPart(m)
			if fp.Kind != KindAny || m.Kind == KindAny {
				ms = append(ms, fp)
			}
		}
		if len(ms) == 0 {
			return Any()
		}
		return Union(ms...)
	}
	switch t.Kind {
	case KindNil:
		return Nil()
	case KindBoolean:
		return LiteralBool(false)
	case KindLiteral:
		if t.LitKind == LitBoolean && t.LitValue == "false" {
			return t
		}
		return Any()
	case KindAny, KindUnknown, KindError:
		return t
	}
	return Any()
}

// IsBooleanFalse checks a literal false type.
func IsBooleanFalse(t *Type) bool {
	return t != nil && t.Kind == KindLiteral && t.LitKind == LitBoolean && t.LitValue == "false"
}

func normalizeKey(s string) string { return strings.TrimSpace(s) }

// typeAcceptsNil reports whether t is permissive about nil (nilable union,
// alias to nilable, or any/unknown/error).
func typeAcceptsNil(t *Type) bool {
	return typeAcceptsNilSeen(t, map[*Type]bool{})
}

func typeAcceptsNilSeen(t *Type, seen map[*Type]bool) bool {
	if t == nil || seen[t] {
		return true
	}
	seen[t] = true
	if t.IsAnyLike() || t.Kind == KindNil {
		return true
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if typeAcceptsNilSeen(m, seen) {
				return true
			}
		}
		return false
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		return typeAcceptsNilSeen(expandType(t, map[*Type]bool{}), seen)
	}
	return false
}

func paramRequired(p Param) bool {
	if p.Vararg {
		return false
	}
	if p.Optional {
		return false
	}
	if p.Type == nil || typeAcceptsNil(p.Type) {
		return false
	}
	return true
}

func fieldIsMethod(f *Field) bool {
	if f == nil {
		return false
	}
	if f.Method {
		return true
	}
	if f.Type != nil && f.Type.Kind == KindFunction && f.Type.Func != nil && len(f.Type.Func.Sigs) > 0 {
		return isMethodSignature(f.Type.Func.Sigs[0])
	}
	return false
}

func definitelyTruthy(t *Type) bool {
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return false
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if !definitelyTruthy(m) {
				return false
			}
		}
		return true
	}
	switch exp.Kind {
	case KindNil, KindBoolean:
		return false
	case KindLiteral:
		if exp.LitKind == LitBoolean && exp.LitValue == "false" {
			return false
		}
		return true
	case KindAny, KindUnknown, KindError, KindInvalid:
		return false
	}
	return true
}

func definitelyFalsy(t *Type) bool {
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return false
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if !definitelyFalsy(m) {
				return false
			}
		}
		return true
	}
	switch exp.Kind {
	case KindNil:
		return true
	case KindLiteral:
		return exp.LitKind == LitBoolean && exp.LitValue == "false"
	}
	return false
}
