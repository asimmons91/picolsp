// Package types implements the PICO-8 LuaCATS type model, assignability,
// inference, and type checking. It has no LSP, filesystem, or cart
// dependencies; analysis feeds it flattened parser trees and environment
// declarations.
package types

import (
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/asimmons91/picolsp/internal/source"
)

// Kind identifies a type kind.
type Kind int

const (
	KindInvalid Kind = iota
	KindNil
	KindBoolean
	KindNumber
	KindString
	KindTable
	KindFunction
	KindThread
	KindAny
	KindUnknown
	KindError
	KindLiteral
	KindUnion
	KindClass
	KindAlias
	KindEnum
	KindTypeParam
)

// LiteralKind distinguishes literal type values.
type LiteralKind int

const (
	LitNumber LiteralKind = iota
	LitString
	LitBoolean
)

// Type is an immutable-after-construction type value.
type Type struct {
	Kind      Kind
	LitKind   LiteralKind
	LitValue  string // normalized number, decoded string content, "true"/"false"
	Name      string // class/alias/enum/type parameter name
	Members   []*Type
	Shape     *Shape
	Func      *FunctionType
	Class     *ClassDef
	Alias     *AliasDef
	Enum      *EnumDef
	TypeParam *TypeParam
	TypeArgs  []*Type
	Meta      *Type // metatable type attached to a table/class value
	Dynamic   bool  // dynamic escape: suppress member/operator diagnostics

	// Literal original raw spelling for diagnostics/debugging.
	LitRaw string
}

// Shape is a structural table shape.
type Shape struct {
	Fields     map[string]*Field
	FieldOrder []string
	Indexer    *Indexer
	Open       bool // inferred table: unknown keys/fields are possible
	Array      bool
	Elem       *Type
	Class      *ClassDef // originating named class, if any
}

// Field is a named table/class field.
type Field struct {
	Name           string
	Type           *Type
	Optional       bool
	Origin         source.Span // flat in unit or origin in URI
	OriginURI      string
	Doc            string
	Deprecated     bool
	DeprecatedText string
	Method         bool
}

// Indexer describes a table indexer.
type Indexer struct {
	Key   *Type
	Value *Type
}

// Param is one function parameter.
type Param struct {
	Name         string
	Type         *Type
	Optional     bool
	Vararg       bool
	ImplicitSelf bool
	Description  string
	Span         source.Span
}

// Signature is one callable signature.
type Signature struct {
	Params           []Param
	Returns          []*Type
	Overloads        []*Signature
	VarargReturns    bool
	FixedReturnCount int
	TypeParams       []*TypeParam
	Doc              string
	Deprecated       bool
	DeprecatedText   string
	Origin           source.Span
	OriginURI        string
	Builtin          bool
	CatalogEntry     string
	ReturnAnnotated  bool
	ReturnsPending   bool
	ParamSpans       []source.Span
	ReturnSpans      []source.Span
}

// FunctionType holds one or more overload signatures.
type FunctionType struct {
	Sigs []*Signature
}

// TypeParam is a generic type parameter.
type TypeParam struct {
	Name       string
	Constraint *Type
}

// ClassDef is a named class declaration merged across layers.
type ClassDef struct {
	Name       string
	ParentName string
	Parent     *ClassDef
	Fields     map[string]*Field
	FieldOrder []string
	Indexer    *Indexer
	Generics   []*TypeParam
	Origin     source.Span
	OriginURI  string
	Doc        string
	DocBlock   any // *luacats.DocBlock, kept loosely to avoid import cycle for callers
	Layer      Layer
}

// Layer indicates declaration precedence/source.
type Layer int

const (
	LayerCatalog Layer = iota
	LayerMeta
	LayerInline
)

// AliasDef is a named type alias.
type AliasDef struct {
	Name       string
	Target     *Type
	TargetExpr any // *luacats.TypeExpr
	Generics   []*TypeParam
	Origin     source.Span
	OriginURI  string
	Doc        string
	Deprecated bool
	Layer      Layer
}

// EnumDef is a named enum table type.
type EnumDef struct {
	Name               string
	Values             map[string]*Type
	ValueOrder         []string
	ValueOrigins       map[string]source.Span
	ValueOriginURIs    map[string]string
	ValueDocs          map[string]string
	Underlying         *Type // literal union of enum values or explicit @enum Type
	UnderlyingExplicit bool
	Origin             source.Span
	OriginURI          string
	Doc                string
	Deprecated         bool
	Layer              Layer
}

// Singleton primitive constructors.
func Nil() *Type      { return &Type{Kind: KindNil} }
func Boolean() *Type  { return &Type{Kind: KindBoolean} }
func Number() *Type   { return &Type{Kind: KindNumber} }
func String() *Type   { return &Type{Kind: KindString} }
func Table() *Type    { return &Type{Kind: KindTable} }
func Function() *Type { return &Type{Kind: KindFunction} }
func Thread() *Type   { return &Type{Kind: KindThread} }
func Any() *Type      { return &Type{Kind: KindAny} }
func Unknown() *Type  { return &Type{Kind: KindUnknown} }
func Error() *Type    { return &Type{Kind: KindError} }
func LiteralBool(v bool) *Type {
	s := "false"
	if v {
		s = "true"
	}
	return &Type{Kind: KindLiteral, LitKind: LitBoolean, LitValue: s, LitRaw: s}
}
func LiteralNumber(raw, normalized string) *Type {
	return &Type{Kind: KindLiteral, LitKind: LitNumber, LitValue: normalized, LitRaw: raw}
}
func LiteralString(raw, decoded string) *Type {
	return &Type{Kind: KindLiteral, LitKind: LitString, LitValue: decoded, LitRaw: raw}
}
func NamedClass(def *ClassDef) *Type { return &Type{Kind: KindClass, Name: def.Name, Class: def} }
func NamedAlias(def *AliasDef) *Type { return &Type{Kind: KindAlias, Name: def.Name, Alias: def} }
func NamedEnum(def *EnumDef) *Type   { return &Type{Kind: KindEnum, Name: def.Name, Enum: def} }

// NewShape creates an open or closed structural table type.
func NewShape(open bool) *Type {
	return &Type{Kind: KindTable, Shape: &Shape{Fields: map[string]*Field{}, Open: open}}
}

// ArrayType returns T[].
func ArrayType(elem *Type) *Type {
	return &Type{Kind: KindTable, Shape: &Shape{
		Fields: map[string]*Field{}, Open: false, Array: true, Elem: elem,
	}}
}

// NewShapeType wraps an existing Shape.
func NewShapeType(s *Shape) *Type {
	if s == nil {
		return Table()
	}
	if s.Fields == nil {
		s.Fields = map[string]*Field{}
	}
	return &Type{Kind: KindTable, Shape: s}
}

// CloneShape deep-copies the shape (field types stay immutable pointers).
func (t *Type) CloneShape() *Type {
	if t == nil {
		return nil
	}
	if t.Kind == KindClass {
		cp := *t
		return &cp
	}
	if t.Kind != KindTable || t.Shape == nil {
		cp := *t
		return &cp
	}
	s := t.Shape
	ns := &Shape{
		Fields:     make(map[string]*Field, len(s.Fields)),
		FieldOrder: append([]string(nil), s.FieldOrder...),
		Open:       s.Open, Array: s.Array, Elem: s.Elem, Class: s.Class,
	}
	for k, v := range s.Fields {
		f := *v
		ns.Fields[k] = &f
	}
	if s.Indexer != nil {
		ns.Indexer = &Indexer{Key: s.Indexer.Key, Value: s.Indexer.Value}
	}
	cp := *t
	cp.Shape = ns
	return &cp
}

// CloneValueType clones a type enough to attach a metatable/dynamic flag
// without mutating shared class definitions.
func (t *Type) CloneValueType() *Type {
	if t == nil {
		return nil
	}
	if t.Kind == KindTable && t.Shape != nil {
		return t.CloneShape()
	}
	if t.Kind == KindClass {
		cp := *t
		return &cp
	}
	cp := *t
	return &cp
}

// Union flattens, deduplicates, and canonicalizes a union.
func Union(types ...*Type) *Type {
	var flat []*Type
	var add func(*Type)
	add = func(t *Type) {
		if t == nil || t.Kind == KindInvalid {
			return
		}
		if t.Kind == KindUnion {
			for _, m := range t.Members {
				add(m)
			}
			return
		}
		flat = append(flat, t)
	}
	for _, t := range types {
		add(t)
	}
	if len(flat) == 0 {
		return Nil()
	}
	if len(flat) == 1 {
		return flat[0]
	}
	sort.SliceStable(flat, func(i, j int) bool {
		ri, rj := kindRank(flat[i]), kindRank(flat[j])
		if ri != rj {
			return ri < rj
		}
		a, b := flat[i], flat[j]
		if a.Kind == KindLiteral && b.Kind == KindLiteral && a.LitKind == b.LitKind {
			switch a.LitKind {
			case LitNumber:
				ra, okA := parseRat(a.LitValue)
				rb, okB := parseRat(b.LitValue)
				if okA && okB {
					if c := ra.Cmp(rb); c != 0 {
						return c < 0
					}
					return a.LitRaw < b.LitRaw
				}
			case LitString, LitBoolean:
				return a.LitValue < b.LitValue
			}
		}
		return a.displayKey() < b.displayKey()
	})
	uniq := flat[:0]
	seen := map[string]bool{}
	for _, t := range flat {
		k := t.displayKey()
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, t)
	}
	if len(uniq) == 1 {
		return uniq[0]
	}
	return &Type{Kind: KindUnion, Members: append([]*Type(nil), uniq...)}
}

// Optional returns T | nil.
func Optional(t *Type) *Type {
	if t == nil {
		return Nil()
	}
	if t.Kind == KindAny || t.Kind == KindUnknown || t.Kind == KindError {
		return t
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if m.Kind == KindNil {
				return t
			}
		}
	}
	return Union(t, Nil())
}

// IsAnyLike reports whether t is any/unknown/error.
func (t *Type) IsAnyLike() bool {
	if t == nil {
		return false
	}
	return t.Kind == KindAny || t.Kind == KindUnknown || t.Kind == KindError
}

// ContainsAnyLike reports whether any union member is any/unknown/error.
func (t *Type) ContainsAnyLike() bool {
	if t == nil {
		return false
	}
	if t.IsAnyLike() {
		return true
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if m.ContainsAnyLike() {
				return true
			}
		}
	}
	return false
}

// ContainsNil reports whether t can be nil.
func (t *Type) ContainsNil() bool {
	if t == nil {
		return false
	}
	if t.Kind == KindNil {
		return true
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if m.ContainsNil() {
				return true
			}
		}
	}
	return false
}

// Widen literal types to their base type for mutable inference.
func Widen(t *Type) *Type {
	if t == nil {
		return Any()
	}
	switch t.Kind {
	case KindLiteral:
		switch t.LitKind {
		case LitNumber:
			return Number()
		case LitString:
			return String()
		case LitBoolean:
			return Boolean()
		}
	case KindUnion:
		var out []*Type
		for _, m := range t.Members {
			out = append(out, Widen(m))
		}
		return Union(out...)
	}
	return t
}

// BaseOfLiteral returns the base type of a literal, or nil.
func BaseOfLiteral(t *Type) *Type {
	if t == nil || t.Kind != KindLiteral {
		return nil
	}
	switch t.LitKind {
	case LitNumber:
		return Number()
	case LitString:
		return String()
	case LitBoolean:
		return Boolean()
	}
	return nil
}

func kindRank(t *Type) int {
	switch t.Kind {
	case KindNil:
		return 0
	case KindBoolean:
		return 1
	case KindNumber:
		return 2
	case KindString:
		return 3
	case KindTable:
		return 4
	case KindFunction:
		return 5
	case KindThread:
		return 6
	case KindLiteral:
		return 10 + int(t.LitKind)
	case KindClass:
		return 20
	case KindAlias:
		return 21
	case KindEnum:
		return 22
	case KindTypeParam:
		return 23
	case KindUnknown:
		return 30
	case KindAny:
		return 31
	case KindError:
		return 32
	default:
		return 40
	}
}

func (t *Type) displayKey() string {
	if t == nil {
		return "<nil>"
	}
	switch t.Kind {
	case KindLiteral:
		return "lit:" + strconv.Itoa(int(t.LitKind)) + ":" + t.LitValue
	case KindClass, KindAlias, KindEnum, KindTypeParam:
		key := strings.ToLower(t.Name) + ":" + t.Name
		if len(t.TypeArgs) > 0 {
			var args []string
			for _, a := range t.TypeArgs {
				if a == nil {
					args = append(args, "any")
				} else {
					args = append(args, a.displayKey())
				}
			}
			key += "<" + strings.Join(args, ",") + ">"
		}
		if t.Meta != nil {
			key += "|meta:" + t.Meta.displayKey()
		}
		return key
	case KindTable:
		key := t.String()
		if t.Meta != nil {
			key += "|meta:" + t.Meta.displayKey()
		}
		return key
	default:
		return t.String()
	}
}

// Format returns canonical type text.
func (t *Type) String() string {
	return formatType(t, map[*Type]bool{})
}

func formatType(t *Type, seen map[*Type]bool) string {
	if t == nil {
		return "any"
	}
	if seen[t] {
		if t.Name != "" {
			return t.Name
		}
		return "any"
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind {
	case KindNil:
		return "nil"
	case KindBoolean:
		return "boolean"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindTable:
		if t.Shape == nil {
			return "table"
		}
		if t.Shape.Array && t.Shape.Elem != nil {
			elem := formatType(t.Shape.Elem, seen)
			if t.Shape.Elem.Kind == KindUnion {
				elem = "(" + elem + ")"
			}
			return elem + "[]"
		}
		if len(t.Shape.Fields) == 0 && t.Shape.Indexer == nil {
			if t.Shape.Open {
				return "table"
			}
			return "{}"
		}
		var parts []string
		names := append([]string(nil), t.Shape.FieldOrder...)
		if len(names) == 0 {
			for k := range t.Shape.Fields {
				names = append(names, k)
			}
			sort.Strings(names)
		}
		for _, name := range names {
			f := t.Shape.Fields[name]
			if f == nil {
				continue
			}
			opt := ""
			if f.Optional {
				opt = "?"
			}
			parts = append(parts, name+opt+": "+formatType(f.Type, seen))
		}
		if t.Shape.Indexer != nil {
			parts = append(parts, "["+formatType(t.Shape.Indexer.Key, seen)+"]: "+formatType(t.Shape.Indexer.Value, seen))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case KindFunction:
		if t.Func == nil || len(t.Func.Sigs) == 0 {
			return "function"
		}
		sig := t.Func.Sigs[0]
		var params []string
		for _, p := range sig.Params {
			if p.ImplicitSelf && p.Name == "self" {
				continue
			}
			if p.Vararg {
				if p.Type != nil && !p.Type.IsAnyLike() {
					params = append(params, "...: "+formatType(p.Type, seen))
				} else {
					params = append(params, "...")
				}
				continue
			}
			name := p.Name
			if p.Optional {
				name += "?"
			}
			if p.Type != nil {
				params = append(params, name+": "+formatType(p.Type, seen))
			} else {
				params = append(params, name)
			}
		}
		out := "fun(" + strings.Join(params, ", ") + ")"
		if len(sig.Returns) > 0 {
			var rets []string
			for _, r := range sig.Returns {
				rets = append(rets, formatType(r, seen))
			}
			out += ": " + strings.Join(rets, ", ")
		}
		return out
	case KindThread:
		return "thread"
	case KindAny:
		return "any"
	case KindUnknown:
		return "unknown"
	case KindError:
		return "error"
	case KindLiteral:
		switch t.LitKind {
		case LitNumber:
			if t.LitValue != "" {
				return t.LitValue
			}
			return t.LitRaw
		case LitString:
			return strconv.Quote(t.LitValue)
		case LitBoolean:
			if t.LitValue != "" {
				return t.LitValue
			}
			return t.LitRaw
		}
		return t.LitRaw
	case KindUnion:
		var members []string
		hasNil := false
		var nonNil []*Type
		for _, m := range t.Members {
			if m.Kind == KindNil {
				hasNil = true
				continue
			}
			nonNil = append(nonNil, m)
		}
		if hasNil && len(nonNil) == 1 {
			inner := nonNil[0]
			s := formatType(inner, seen)
			if inner.Kind == KindUnion {
				s = "(" + s + ")"
			}
			return s + "?"
		}
		for _, m := range t.Members {
			members = append(members, formatType(m, seen))
		}
		return strings.Join(members, "|")
	case KindClass, KindAlias, KindEnum, KindTypeParam:
		if t.Name != "" {
			if len(t.TypeArgs) > 0 {
				var args []string
				for _, a := range t.TypeArgs {
					args = append(args, formatType(a, seen))
				}
				return t.Name + "<" + strings.Join(args, ", ") + ">"
			}
			return t.Name
		}
		if t.Kind == KindClass && t.Class != nil {
			return t.Class.Name
		}
		if t.Kind == KindAlias && t.Alias != nil {
			return t.Alias.Name
		}
		if t.Kind == KindEnum && t.Enum != nil {
			return t.Enum.Name
		}
		return "any"
	}
	return "any"
}

// TypeKey returns a stable structural equality key for declaration merging.
// Function parameter names and table-shape field order are ignored.
func TypeKey(t *Type) string {
	return typeKeySeen(t, map[*Type]bool{}, map[*Signature]bool{})
}

func signatureKeySeen(sig *Signature, seen map[*Type]bool, sigSeen map[*Signature]bool) string {
	if sig == nil {
		return "nil"
	}
	if sigSeen[sig] {
		return "rec"
	}
	sigSeen[sig] = true
	defer delete(sigSeen, sig)
	var b strings.Builder
	b.WriteString("fun(")
	for i, p := range sig.Params {
		if i > 0 {
			b.WriteByte(',')
		}
		if p.Optional {
			b.WriteByte('?')
		}
		if p.Vararg {
			b.WriteString("...")
		}
		if p.ImplicitSelf {
			b.WriteString("self:")
		}
		b.WriteString(typeKeySeen(p.Type, seen, sigSeen))
	}
	b.WriteString(")->(")
	for i, r := range sig.Returns {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(typeKeySeen(r, seen, sigSeen))
	}
	b.WriteByte(')')
	if sig.VarargReturns {
		b.WriteString("vararg:")
		b.WriteString(strconv.Itoa(sig.FixedReturnCount))
	}
	return b.String()
}

func typeKeySeen(t *Type, seen map[*Type]bool, sigSeen map[*Signature]bool) string {
	if t == nil {
		return "any"
	}
	if seen[t] {
		return "rec:" + strconv.Itoa(int(t.Kind)) + ":" + t.Name
	}
	seen[t] = true
	defer delete(seen, t)
	switch t.Kind {
	case KindFunction:
		if t.Func == nil || len(t.Func.Sigs) == 0 {
			return "fun"
		}
		keys := make([]string, 0, len(t.Func.Sigs))
		for _, sig := range t.Func.Sigs {
			keys = append(keys, signatureKeySeen(sig, seen, sigSeen))
		}
		sort.Strings(keys)
		return "function[" + strings.Join(keys, ";") + "]"
	case KindTable:
		if t.Shape == nil {
			return "table"
		}
		if t.Shape.Array && t.Shape.Elem != nil {
			key := "array(" + typeKeySeen(t.Shape.Elem, seen, sigSeen) + ")"
			if t.Shape.Open {
				key += "|open"
			}
			if t.Meta != nil {
				key += "|meta:" + typeKeySeen(t.Meta, seen, sigSeen)
			}
			return key
		}
		names := make([]string, 0, len(t.Shape.Fields))
		for name := range t.Shape.Fields {
			names = append(names, name)
		}
		sort.Strings(names)
		var b strings.Builder
		b.WriteString("table{")
		for _, name := range names {
			f := t.Shape.Fields[name]
			if f == nil {
				continue
			}
			if f.Optional {
				b.WriteByte('?')
			}
			b.WriteString(name)
			b.WriteByte(':')
			b.WriteString(typeKeySeen(f.Type, seen, sigSeen))
			b.WriteByte(';')
		}
		if t.Shape.Indexer != nil {
			b.WriteString("[")
			b.WriteString(typeKeySeen(t.Shape.Indexer.Key, seen, sigSeen))
			b.WriteString("]:")
			b.WriteString(typeKeySeen(t.Shape.Indexer.Value, seen, sigSeen))
		}
		if t.Shape.Class != nil {
			b.WriteString("|class:")
			b.WriteString(t.Shape.Class.Name)
		}
		if t.Shape.Open {
			b.WriteString("|open")
		}
		b.WriteByte('}')
		if t.Meta != nil {
			b.WriteString("|meta:")
			b.WriteString(typeKeySeen(t.Meta, seen, sigSeen))
		}
		return b.String()
	case KindUnion:
		keys := make([]string, 0, len(t.Members))
		for _, m := range t.Members {
			keys = append(keys, typeKeySeen(m, seen, sigSeen))
		}
		sort.Strings(keys)
		return "union(" + strings.Join(keys, "|") + ")"
	case KindLiteral:
		return "lit:" + strconv.Itoa(int(t.LitKind)) + ":" + t.LitValue
	case KindClass, KindAlias, KindEnum, KindTypeParam:
		name := t.Name
		if name == "" {
			switch {
			case t.Class != nil:
				name = t.Class.Name
			case t.Alias != nil:
				name = t.Alias.Name
			case t.Enum != nil:
				name = t.Enum.Name
			}
		}
		key := strconv.Itoa(int(t.Kind)) + ":" + name
		if len(t.TypeArgs) > 0 {
			key += "<"
			for i, a := range t.TypeArgs {
				if i > 0 {
					key += ","
				}
				key += typeKeySeen(a, seen, sigSeen)
			}
			key += ">"
		}
		if t.Meta != nil {
			key += "|meta:" + typeKeySeen(t.Meta, seen, sigSeen)
		}
		return key
	default:
		return strconv.Itoa(int(t.Kind))
	}
}

// SignatureDisplay formats a signature with an optional function name.
func SignatureDisplay(name string, sig *Signature) string {
	if sig == nil {
		return name + "()"
	}
	var params []string
	for _, p := range sig.Params {
		if p.ImplicitSelf && p.Name == "self" {
			continue
		}
		if p.Vararg {
			if p.Type != nil && p.Type.Kind != KindAny {
				params = append(params, "...: "+p.Type.String())
			} else {
				params = append(params, "...")
			}
			continue
		}
		label := p.Name
		if p.Optional {
			label += "?"
		}
		if p.Type != nil && p.Type.Kind != KindAny && p.Type.Kind != KindUnknown {
			label += ": " + p.Type.String()
		}
		params = append(params, label)
	}
	out := name + "(" + strings.Join(params, ", ") + ")"
	if len(sig.Returns) > 0 {
		var rets []string
		for _, r := range sig.Returns {
			rets = append(rets, r.String())
		}
		out += " -> " + strings.Join(rets, ", ")
	}
	return out
}

// TypeDisplaySignature formats a function type signature without a name.
func TypeDisplaySignature(sig *Signature) string {
	return SignatureDisplay("", sig)
}

func parseRat(s string) (*big.Rat, bool) {
	if s == "" {
		return nil, false
	}
	return new(big.Rat).SetString(s)
}
