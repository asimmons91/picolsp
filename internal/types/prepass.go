package types

import (
	"sort"

	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func (c *checker) runIsolatedInferencePrepass() {
	savedEnv := c.env
	savedGlobals := c.globals
	savedStmtSigs := c.stmtSignatures
	var names []string
	for name, sym := range savedGlobals {
		if sym != nil && sym.IsFunction && signatureMayNeedReturnInference(sym.Signature) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	inferred := map[string][]*Type{}
	seeded := map[string]bool{}
	maxIter := len(names) + 1
	if maxIter < 2 {
		maxIter = 2
	}
	for iter := 0; iter < maxIter; iter++ {
		ec := savedEnv.cloneState()
		preGlobals := make(map[string]*VarSymbol, len(savedGlobals))
		for name, sym := range savedGlobals {
			if sym == nil {
				continue
			}
			cp := *sym
			if sym.Type != nil {
				if sym.IsFunction && sym.Type.Kind == KindFunction && sym.Type.Func != nil {
					sigs := make([]*Signature, len(sym.Type.Func.Sigs))
					for i, sg := range sym.Type.Func.Sigs {
						sigs[i] = ec.cloneSignature(sg)
					}
					cp.Type = &Type{
						Kind: KindFunction, Func: &FunctionType{Sigs: sigs},
						Name: sym.Type.Name, Dynamic: sym.Type.Dynamic, Meta: ec.cloneType(sym.Type.Meta),
					}
				} else {
					cp.Type = ec.cloneType(sym.Type)
				}
			}
			if sym.Signature != nil {
				cp.Signature = ec.cloneSignature(sym.Signature)
			}
			if len(sym.Signatures) > 0 {
				sigs := make([]*Signature, len(sym.Signatures))
				for i, sg := range sym.Signatures {
					sigs[i] = ec.cloneSignature(sg)
				}
				cp.Signatures = sigs
			}
			if cp.IsFunction && cp.Signature != nil && !cp.Signature.ReturnAnnotated {
				var seedTypes []*Type
				seed := seeded[name]
				if seed {
					for _, t := range inferred[name] {
						if t != nil {
							seedTypes = append(seedTypes, ec.cloneType(t))
						}
					}
				}
				setPending := func(sig *Signature) {
					if sig == nil || sig.ReturnAnnotated {
						return
					}
					sig.Returns = append([]*Type(nil), seedTypes...)
					sig.ReturnsPending = !seed
				}
				setPending(cp.Signature)
				if cp.Type != nil && cp.Type.Kind == KindFunction && cp.Type.Func != nil {
					for _, sg := range cp.Type.Func.Sigs {
						if sg == cp.Signature {
							continue
						}
						setPending(sg)
					}
				}
			}
			preGlobals[name] = &cp
		}
		preStmtSigs := make(map[*parser.Node]*Signature, len(savedStmtSigs))
		for node, sg := range savedStmtSigs {
			preStmtSigs[node] = ec.cloneSignature(sg)
		}
		c.env = ec.env
		c.globals = preGlobals
		c.stmtSignatures = preStmtSigs
		savedEmit := c.emit
		c.emit = false
		c.resetTransient()
		c.resetPassState()
		c.runPass(false)
		c.emit = savedEmit

		rev := newPrepassRemap(ec)
		next := make(map[string][]*Type, len(names))
		for _, name := range names {
			pre := preGlobals[name]
			if pre == nil || pre.Signature == nil {
				next[name] = nil
				continue
			}
			state := newPrepassRemapState(rev, savedEnv)
			var out []*Type
			for _, t := range pre.Signature.Returns {
				if rt := state.remapType(t); rt != nil {
					out = append(out, rt)
				}
			}
			next[name] = out
		}
		changed := false
		for _, name := range names {
			if !seeded[name] || !samePrepassTypes(inferred[name], next[name]) {
				changed = true
				break
			}
		}
		inferred = next
		seeded = map[string]bool{}
		for _, name := range names {
			seeded[name] = true
		}
		if !changed {
			break
		}
	}
	// Carry inferred returns back to the real global signatures; the prepass
	// clone environment is discarded so none of its type mutations leak.
	for _, name := range names {
		orig := savedGlobals[name]
		if orig == nil || orig.Signature == nil {
			continue
		}
		out := append([]*Type(nil), inferred[name]...)
		orig.Signature.Returns = out
		orig.Signature.ReturnsPending = false
		if orig.Type != nil && orig.Type.Kind == KindFunction && orig.Type.Func != nil {
			for _, sg := range orig.Type.Func.Sigs {
				if sg != nil && !sg.ReturnAnnotated && sg != orig.Signature {
					sg.Returns = append([]*Type(nil), out...)
					sg.ReturnsPending = false
				}
			}
		}
		for _, sg := range orig.Signatures {
			if sg != nil && !sg.ReturnAnnotated && sg != orig.Signature {
				sg.Returns = append([]*Type(nil), out...)
				sg.ReturnsPending = false
			}
		}
	}
	c.env = savedEnv
	c.globals = savedGlobals
	c.stmtSignatures = savedStmtSigs
}

func samePrepassTypes(a, b []*Type) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if TypeKey(a[i]) != TypeKey(b[i]) {
			return false
		}
	}
	return true
}

type prepassRemap struct {
	classes    map[*ClassDef]*ClassDef
	aliases    map[*AliasDef]*AliasDef
	enums      map[*EnumDef]*EnumDef
	typeParams map[*TypeParam]*TypeParam
	typeOrig   map[*Type]*Type
	sigOrig    map[*Signature]*Signature
}

func newPrepassRemap(ec *envCloneState) *prepassRemap {
	r := &prepassRemap{
		classes:    make(map[*ClassDef]*ClassDef, len(ec.classes)),
		aliases:    make(map[*AliasDef]*AliasDef, len(ec.aliases)),
		enums:      make(map[*EnumDef]*EnumDef, len(ec.enums)),
		typeParams: make(map[*TypeParam]*TypeParam, len(ec.typeParams)),
		typeOrig:   make(map[*Type]*Type, len(ec.types)),
		sigOrig:    make(map[*Signature]*Signature, len(ec.sigs)),
	}
	for orig, clone := range ec.classes {
		r.classes[clone] = orig
	}
	for orig, clone := range ec.aliases {
		r.aliases[clone] = orig
	}
	for orig, clone := range ec.enums {
		r.enums[clone] = orig
	}
	for orig, clone := range ec.typeParams {
		r.typeParams[clone] = orig
	}
	for orig, clone := range ec.types {
		r.typeOrig[clone] = orig
	}
	for orig, clone := range ec.sigs {
		r.sigOrig[clone] = orig
	}
	return r
}

func sameSignatureClone(a, b *Signature) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.VarargReturns != b.VarargReturns || a.FixedReturnCount != b.FixedReturnCount ||
		len(a.Params) != len(b.Params) || len(a.Returns) != len(b.Returns) ||
		len(a.Overloads) != len(b.Overloads) || len(a.TypeParams) != len(b.TypeParams) {
		return false
	}
	for i := range a.Params {
		ap, bp := a.Params[i], b.Params[i]
		if ap.Optional != bp.Optional || ap.Vararg != bp.Vararg || ap.ImplicitSelf != bp.ImplicitSelf ||
			TypeKey(ap.Type) != TypeKey(bp.Type) {
			return false
		}
	}
	for i := range a.Returns {
		if TypeKey(a.Returns[i]) != TypeKey(b.Returns[i]) {
			return false
		}
	}
	for i := range a.Overloads {
		if !sameSignatureClone(a.Overloads[i], b.Overloads[i]) {
			return false
		}
	}
	for i := range a.TypeParams {
		atp, btp := a.TypeParams[i], b.TypeParams[i]
		if atp.Name != btp.Name || TypeKey(atp.Constraint) != TypeKey(btp.Constraint) {
			return false
		}
	}
	return true
}

type prepassRemapState struct {
	rev      *prepassRemap
	savedEnv *Env
	types    map[*Type]*Type
	sigs     map[*Signature]*Signature
	tps      map[*TypeParam]*TypeParam
}

func newPrepassRemapState(rev *prepassRemap, savedEnv *Env) *prepassRemapState {
	return &prepassRemapState{
		rev: rev, savedEnv: savedEnv,
		types: make(map[*Type]*Type), sigs: make(map[*Signature]*Signature),
		tps: make(map[*TypeParam]*TypeParam),
	}
}

func (s *prepassRemapState) remapType(t *Type) *Type {
	if t == nil {
		return nil
	}
	if orig := s.rev.typeOrig[t]; orig != nil && orig.Kind == KindTable && t.Kind == KindTable &&
		orig.Dynamic == t.Dynamic && orig.Shape != nil && t.Shape != nil &&
		orig.Shape.Class == nil && t.Shape.Class == nil &&
		TypeKey(orig) == TypeKey(t) {
		return orig
	}
	if cp, ok := s.types[t]; ok {
		return cp
	}
	cp := &Type{
		Kind: t.Kind, LitKind: t.LitKind, LitValue: t.LitValue, LitRaw: t.LitRaw,
		Name: t.Name, Dynamic: t.Dynamic,
	}
	s.types[t] = cp
	switch t.Kind {
	case KindClass:
		def := s.rev.classes[t.Class]
		if def == nil && s.savedEnv != nil {
			def = s.savedEnv.Classes[t.Name]
		}
		if def == nil && t.Class != nil {
			def = t.Class
		}
		cp.Class = def
		if def != nil && cp.Name == "" {
			cp.Name = def.Name
		}
		for _, a := range t.TypeArgs {
			cp.TypeArgs = append(cp.TypeArgs, s.remapType(a))
		}
	case KindAlias:
		def := s.rev.aliases[t.Alias]
		if def == nil && s.savedEnv != nil {
			def = s.savedEnv.Aliases[t.Name]
		}
		if def == nil {
			def = t.Alias
		}
		cp.Alias = def
		if def != nil && cp.Name == "" {
			cp.Name = def.Name
		}
		for _, a := range t.TypeArgs {
			cp.TypeArgs = append(cp.TypeArgs, s.remapType(a))
		}
	case KindEnum:
		def := s.rev.enums[t.Enum]
		if def == nil && s.savedEnv != nil {
			def = s.savedEnv.Enums[t.Name]
		}
		if def == nil {
			def = t.Enum
		}
		cp.Enum = def
		if def != nil && cp.Name == "" {
			cp.Name = def.Name
		}
		for _, a := range t.TypeArgs {
			cp.TypeArgs = append(cp.TypeArgs, s.remapType(a))
		}
	case KindTypeParam:
		cp.TypeParam = s.remapTypeParam(t.TypeParam)
	case KindUnion:
		for _, m := range t.Members {
			cp.Members = append(cp.Members, s.remapType(m))
		}
	case KindTable:
		if t.Shape != nil {
			sh := &Shape{
				Fields:     make(map[string]*Field, len(t.Shape.Fields)),
				FieldOrder: append([]string(nil), t.Shape.FieldOrder...),
				Open:       t.Shape.Open, Array: t.Shape.Array,
			}
			if t.Shape.Class != nil {
				if def := s.rev.classes[t.Shape.Class]; def != nil {
					sh.Class = def
				} else if s.savedEnv != nil {
					sh.Class = s.savedEnv.Classes[t.Shape.Class.Name]
				}
				if sh.Class == nil {
					sh.Class = t.Shape.Class
				}
			}
			for k, f := range t.Shape.Fields {
				if f == nil {
					continue
				}
				nf := *f
				nf.Type = s.remapType(f.Type)
				sh.Fields[k] = &nf
			}
			if t.Shape.Indexer != nil {
				sh.Indexer = &Indexer{
					Key: s.remapType(t.Shape.Indexer.Key), Value: s.remapType(t.Shape.Indexer.Value),
				}
			}
			sh.Elem = s.remapType(t.Shape.Elem)
			cp.Shape = sh
		}
	case KindFunction:
		if t.Func != nil {
			nf := &FunctionType{}
			for _, sg := range t.Func.Sigs {
				nf.Sigs = append(nf.Sigs, s.remapSignature(sg))
			}
			cp.Func = nf
		}
	}
	cp.Meta = s.remapType(t.Meta)
	return cp
}

func (s *prepassRemapState) remapTypeParam(tp *TypeParam) *TypeParam {
	if tp == nil {
		return nil
	}
	if orig, ok := s.rev.typeParams[tp]; ok && orig != nil {
		return orig
	}
	if cp, ok := s.tps[tp]; ok {
		return cp
	}
	cp := &TypeParam{Name: tp.Name}
	s.tps[tp] = cp
	cp.Constraint = s.remapType(tp.Constraint)
	return cp
}

func (s *prepassRemapState) remapSignature(sig *Signature) *Signature {
	if sig == nil {
		return nil
	}
	if orig := s.rev.sigOrig[sig]; orig != nil && sameSignatureClone(sig, orig) {
		return orig
	}
	if cp, ok := s.sigs[sig]; ok {
		return cp
	}
	cp := *sig
	s.sigs[sig] = &cp
	cp.Params = make([]Param, len(sig.Params))
	for i, p := range sig.Params {
		np := p
		np.Type = s.remapType(p.Type)
		cp.Params[i] = np
	}
	cp.Returns = nil
	for _, r := range sig.Returns {
		cp.Returns = append(cp.Returns, s.remapType(r))
	}
	cp.ParamSpans = append([]source.Span(nil), sig.ParamSpans...)
	cp.ReturnSpans = append([]source.Span(nil), sig.ReturnSpans...)
	cp.Overloads = nil
	for _, ov := range sig.Overloads {
		cp.Overloads = append(cp.Overloads, s.remapSignature(ov))
	}
	cp.TypeParams = nil
	for _, tp := range sig.TypeParams {
		cp.TypeParams = append(cp.TypeParams, s.remapTypeParam(tp))
	}
	return &cp
}

func (s *prepassRemapState) remapSignatures(sigs []*Signature) []*Signature {
	if len(sigs) == 0 {
		return nil
	}
	out := make([]*Signature, len(sigs))
	for i, sig := range sigs {
		out[i] = s.remapSignature(sig)
	}
	return out
}
