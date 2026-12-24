// Package refactor implements pure rename planning, validation, and include
// path rewrite planning. It has no LSP dependencies.
package refactor

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/index"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// Edit is one pure text replacement in origin coordinates.
type Edit struct {
	URI  string
	Span source.Span
	Text string
}

// PrepareResult is the LSP-neutral prepareRename result.
type PrepareResult struct {
	Range       source.Span
	Placeholder string
}

// RenameError is a fixed-wording rename refusal.
type RenameError struct {
	Kind    string
	Message string
}

func (e *RenameError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

const (
	ErrKindInvalidName = "invalid-name"
	ErrKindBuiltin     = "builtin"
	ErrKindUnresolved  = "unresolved"
	ErrKindConflict    = "conflict"
	ErrKindNoEditable  = "no-editable"
	ErrKindNoSymbol    = "no-symbol"
	ErrKindOverlap     = "overlap"
)

func builtinMessage(name string) string {
	return fmt.Sprintf("cannot rename built-in PICO-8 API symbol '%s'", name)
}

func conflictMessage(name string, carts []string) string {
	if len(carts) == 0 {
		carts = []string{"unknown"}
	}
	return fmt.Sprintf("cannot rename '%s': it resolves differently across including carts: %s", name, strings.Join(carts, ", "))
}

func unresolvedMessage(name string) string {
	if name == "" {
		return "cannot rename: symbol is unresolved or dynamically accessed"
	}
	return fmt.Sprintf("cannot rename '%s': symbol is unresolved or dynamically accessed", name)
}

func noEditableMessage(name string) string {
	return fmt.Sprintf("cannot rename '%s': symbol has no editable source location", name)
}

func invalidNameMessage(newName, reason string) string {
	if reason == "empty" {
		return "invalid new name '': name must not be empty"
	}
	if reason == "keyword" {
		return fmt.Sprintf("invalid new name '%s': PICO-8 keywords cannot be used as identifiers", newName)
	}
	return fmt.Sprintf("invalid new name '%s': not a valid PICO-8 identifier", newName)
}

func globalBuiltinMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': built-in PICO-8 API name '%s' is reserved", oldName, newName, newName)
}

func globalCollisionMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': global '%s' already exists", oldName, newName, newName)
}

func localCollisionMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': binding '%s' already exists in the same scope", oldName, newName, newName)
}

func memberCollisionMessage(oldName, newName, owner string) string {
	if owner == "" {
		owner = "table"
	}
	return fmt.Sprintf("cannot rename '%s' to '%s': member '%s' already exists on '%s'", oldName, newName, newName, owner)
}

func typeCollisionMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': type '%s' already exists in this type scope", oldName, newName, newName)
}

func genericCollisionMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': generic parameter '%s' already exists", oldName, newName, newName)
}

func shadowConflictMessage(oldName, newName string) string {
	return fmt.Sprintf("cannot rename '%s' to '%s': it would shadow or capture another binding", oldName, newName)
}

// ValidateIdentifier checks PICO-8 identifier grammar (probed ID-001..004):
// bytes >= 0x80 and ASCII letters/underscore start identifiers; digits may
// continue; only lowercase keywords are reserved.
func ValidateIdentifier(name string) error {
	if name == "" {
		return &RenameError{Kind: ErrKindInvalidName, Message: invalidNameMessage(name, "empty")}
	}
	if lexer.IsKeyword(name) {
		return &RenameError{Kind: ErrKindInvalidName, Message: invalidNameMessage(name, "keyword")}
	}
	validStart := func(c byte) bool {
		return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
	}
	if !validStart(name[0]) {
		return &RenameError{Kind: ErrKindInvalidName, Message: invalidNameMessage(name, "invalid")}
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if !(validStart(c) || (c >= '0' && c <= '9')) {
			return &RenameError{Kind: ErrKindInvalidName, Message: invalidNameMessage(name, "invalid")}
		}
	}
	return nil
}

// PrepareRename validates that the symbol at uri/offset is renameable and
// returns its current range and placeholder. Nil result with nil error means
// the cursor is not on a symbol occurrence.
func PrepareRename(idx *index.Index, uri string, offset int) (*PrepareResult, error) {
	r := idx.ResolveAt(uri, offset)
	if r == nil {
		return nil, nil
	}
	if r.Unresolved {
		return nil, &RenameError{Kind: ErrKindUnresolved, Message: unresolvedMessage(r.Name)}
	}
	name := r.Name
	if name == "" {
		name = r.RawText
	}
	if r.Conflicting {
		return nil, &RenameError{Kind: ErrKindConflict, Message: conflictMessage(name, r.ConflictCarts)}
	}
	if r.IsBuiltin {
		return nil, &RenameError{Kind: ErrKindBuiltin, Message: builtinMessage(name)}
	}
	if len(idx.RenameOccurrences(r)) == 0 {
		return nil, &RenameError{Kind: ErrKindNoEditable, Message: noEditableMessage(name)}
	}
	placeholder := r.RawText
	if placeholder == "" {
		placeholder = r.Name
	}
	return &PrepareResult{Range: r.Span, Placeholder: placeholder}, nil
}

func bindingCategory(bind *analysis.Binding) string {
	if bind == nil {
		return ""
	}
	switch {
	case bind.IsType:
		return "type"
	case bind.Kind == analysis.BindAnnotationParam || (bind.IsLocal && bind.Kind == analysis.BindAnnotationParam):
		return "generic"
	case bind.IsLocal || bind.Kind == analysis.BindLocal:
		return "local"
	case bind.Kind == analysis.BindParameter:
		return "local"
	case bind.Kind == analysis.BindLoopVariable:
		return "local"
	case bind.Owner != nil || bind.Kind == analysis.BindTableMember || bind.Kind == analysis.BindMethod:
		return "member"
	case bind.IsGlobal || bind.Kind == analysis.BindGlobal || bind.Kind == analysis.BindFunction:
		return "global"
	default:
		return string(bind.Kind)
	}
}

func targetCategory(r *index.Resolved) string {
	if r == nil {
		return ""
	}
	switch {
	case strings.HasPrefix(r.MetaKey, "meta-generic:"):
		return "generic"
	case strings.HasPrefix(r.MetaKey, "meta-type:"):
		return "type"
	case strings.HasPrefix(r.MetaKey, "meta-member:"):
		return "member"
	case strings.HasPrefix(r.MetaKey, "meta-global:"):
		return "global"
	}
	for _, cr := range r.Contexts {
		if cr.Binding != nil {
			return bindingCategory(cr.Binding)
		}
	}
	switch r.Kind {
	case "class", "type", "enum":
		return "type"
	case "field", "method", "enum-member":
		return "member"
	case "function", "variable":
		return "global"
	}
	return ""
}

func affectedUnitContexts(idx *index.Index, r *index.Resolved) []index.UnitContext {
	if idx == nil || r == nil {
		return nil
	}
	seen := map[*analysis.Unit]bool{}
	var out []index.UnitContext
	add := func(uc index.UnitContext) {
		if uc.Unit == nil || seen[uc.Unit] {
			return
		}
		seen[uc.Unit] = true
		out = append(out, uc)
	}
	if r.MetaFolder != "" {
		for _, uc := range idx.UnitContexts() {
			if uc.FolderURI == r.MetaFolder {
				add(uc)
			}
		}
		return out
	}
	for _, uc := range idx.UnitContexts() {
		_ = uc
	}
	// Resolve to actual unit contexts from the index using root URIs.
	byRoot := map[string]index.UnitContext{}
	for _, uc := range idx.UnitContexts() {
		if uc.Unit != nil {
			byRoot[uc.Unit.RootURI] = uc
		}
	}
	for _, cr := range r.Contexts {
		if cr.Missing || cr.Unit == nil {
			continue
		}
		if uc, ok := byRoot[cr.Unit.RootURI]; ok {
			add(uc)
		} else {
			add(index.UnitContext{Unit: cr.Unit, FolderURI: cr.FolderURI})
		}
	}
	return out
}

func checkGlobalConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
	if e := catalog.Default().Lookup(newName); e != nil {
		return &RenameError{Kind: ErrKindConflict, Message: globalBuiltinMessage(oldName, newName)}
	}
	if luacats.IsPrimitiveType(newName) {
		return &RenameError{Kind: ErrKindConflict, Message: globalBuiltinMessage(oldName, newName)}
	}
	for _, uc := range affectedUnitContexts(idx, r) {
		u := uc.Unit
		if u == nil {
			continue
		}
		if u.Symbols != nil {
			if g := u.Symbols.Globals[newName]; g != nil {
				return &RenameError{Kind: ErrKindConflict, Message: globalCollisionMessage(oldName, newName)}
			}
		}
		if u.TypeEnv != nil {
			if gd := u.TypeEnv.LookupUserGlobal(newName); gd != nil {
				return &RenameError{Kind: ErrKindConflict, Message: globalCollisionMessage(oldName, newName)}
			}
		}
	}
	if r.MetaFolder != "" {
		if env := idx.MetaEnv(r.MetaFolder); env != nil {
			if gd := env.LookupUserGlobal(newName); gd != nil {
				return &RenameError{Kind: ErrKindConflict, Message: globalCollisionMessage(oldName, newName)}
			}
			if env.Globals[newName] != nil && env.Globals[newName].Layer == types.LayerMeta {
				return &RenameError{Kind: ErrKindConflict, Message: globalCollisionMessage(oldName, newName)}
			}
		}
	}
	return nil
}

func checkLocalConflicts(r *index.Resolved, oldName, newName string, generic bool) error {
	for _, cr := range r.Contexts {
		bind := cr.Binding
		if bind == nil || bind.Scope == nil {
			continue
		}
		for _, other := range bind.Scope.Bindings {
			if other == nil || other == bind || other.Name != newName {
				continue
			}
			if generic {
				return &RenameError{Kind: ErrKindConflict, Message: genericCollisionMessage(oldName, newName)}
			}
			return &RenameError{Kind: ErrKindConflict, Message: localCollisionMessage(oldName, newName)}
		}
	}
	return nil
}

func isLexicalValueBinding(b *analysis.Binding) bool {
	if b == nil || b.IsType || b.Kind == analysis.BindTypeName || b.Kind == analysis.BindAnnotationParam || b.Owner != nil {
		return false
	}
	return b.IsLocal || b.Kind == analysis.BindLocal || b.Kind == analysis.BindParameter ||
		b.Kind == analysis.BindLoopVariable || b.ImplicitSelf
}

func scopeContainsOffset(scope *analysis.Scope, offset int) bool {
	if scope == nil || scope.Span.End < scope.Span.Start {
		return false
	}
	if scope.Span.Start == scope.Span.End {
		return offset == scope.Span.Start
	}
	return offset >= scope.Span.Start && offset < scope.Span.End
}

func innermostScopeAt(scope *analysis.Scope, offset int) *analysis.Scope {
	if scope == nil || !scopeContainsOffset(scope, offset) {
		return nil
	}
	cur := scope
	for cur != nil {
		var next *analysis.Scope
		for _, ch := range cur.Children {
			if !scopeContainsOffset(ch, offset) {
				continue
			}
			if next == nil || ch.Depth > next.Depth || (ch.Depth == next.Depth && ch.Span.Len() < next.Span.Len()) {
				next = ch
			}
		}
		if next == nil {
			return cur
		}
		cur = next
	}
	return cur
}

func scopeDepth(s *analysis.Scope) int {
	if s == nil {
		return -1
	}
	return s.Depth
}

func visibleValueBindingAt(u *analysis.Unit, offset int, name string, skip *analysis.Binding) *analysis.Binding {
	if u == nil || u.Symbols == nil || u.Symbols.RootScope == nil || name == "" {
		return nil
	}
	scope := innermostScopeAt(u.Symbols.RootScope, offset)
	for s := scope; s != nil; s = s.Parent {
		var best *analysis.Binding
		for _, b := range s.Bindings {
			if b == nil || b == skip || b.Name != name || !isLexicalValueBinding(b) {
				continue
			}
			if b.VisibleFrom >= 0 && b.VisibleFrom > offset {
				continue
			}
			if best == nil || b.Order > best.Order {
				best = b
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

func bindingVisibleAt(bind *analysis.Binding, offset int) bool {
	if bind == nil || bind.Scope == nil {
		return false
	}
	if bind.VisibleFrom >= 0 && bind.VisibleFrom > offset {
		return false
	}
	return scopeContainsOffset(bind.Scope, offset)
}

func bindingShadowedByAncestor(bind *analysis.Binding, newName string) bool {
	if bind == nil || bind.Scope == nil {
		return false
	}
	declOff := bind.NameSpan.Start
	for s := bind.Scope; s != nil; s = s.Parent {
		for _, other := range s.Bindings {
			if other == nil || other == bind || other.Name != newName || !isLexicalValueBinding(other) {
				continue
			}
			if s == bind.Scope {
				return true
			}
			if other.VisibleFrom < 0 || other.VisibleFrom <= declOff {
				return true
			}
		}
	}
	return false
}

func checkLocalCaptureConflicts(u *analysis.Unit, bind *analysis.Binding, oldName, newName string) error {
	if u == nil || u.Symbols == nil || bind == nil {
		return nil
	}
	targetDepth := scopeDepth(bind.Scope)
	// 1. Existing references named newName that the renamed binding would
	// capture (shadow).
	for i := range u.Symbols.Refs {
		r := u.Symbols.Refs[i]
		if r.InDoc || r.Kind != analysis.RefName || r.Name != newName || r.Binding == bind {
			continue
		}
		// A declaration of another local/parameter named newName is not a
		// reference to an outer binding and is not captured by the rename.
		if r.Binding != nil && !r.Write && r.FlatSpan == r.Binding.NameSpan {
			continue
		}
		if r.Binding != nil && !isLexicalValueBinding(r.Binding) && !r.Binding.IsGlobal {
			// Member/type/annotation bindings are not lexical value names and
			// must not make a local rename look like a capture conflict.
			continue
		}
		off := r.FlatSpan.Start
		if !bindingVisibleAt(bind, off) {
			continue
		}
		shadow := visibleValueBindingAt(u, off, newName, bind)
		if shadow != nil && scopeDepth(shadow.Scope) > targetDepth {
			continue
		}
		return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
	}
	// Meta-declared globals are not represented in SymbolIndex refs; check
	// type-checker token facts for references to a meta global named newName.
	if u.Tree != nil && u.TypeInfo != nil {
		for _, tok := range u.Tree.Tokens {
			if tok.Kind != lexer.TokenIdentifier || tok.Text != newName {
				continue
			}
			info := u.TypeInfo.TypeAt(tok.Span.Start)
			if info == nil || info.GlobalDef == nil || info.GlobalDef.Layer != types.LayerMeta {
				continue
			}
			off := tok.Span.Start
			if !bindingVisibleAt(bind, off) {
				continue
			}
			shadow := visibleValueBindingAt(u, off, newName, bind)
			if shadow != nil && scopeDepth(shadow.Scope) > targetDepth {
				continue
			}
			return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
		}
	}
	// 2. References of the renamed binding that would resolve to a different
	// binding named newName (descendant/sibling shadowing).
	for i := range u.Symbols.Refs {
		r := u.Symbols.Refs[i]
		if r.Binding != bind || r.InDoc {
			continue
		}
		off := r.FlatSpan.Start
		if shadow := visibleValueBindingAt(u, off, newName, bind); shadow != nil {
			return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
		}
	}
	return nil
}

func checkLocalLexicalConflicts(r *index.Resolved, oldName, newName string) error {
	seen := map[string]bool{}
	for _, cr := range r.Contexts {
		bind := cr.Binding
		if cr.Unit == nil || bind == nil {
			continue
		}
		key := cr.Unit.RootURI + ":" + itoa(bind.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		if bindingShadowedByAncestor(bind, newName) {
			return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
		}
		u := cr.Unit
		if u.Symbols != nil && u.Symbols.Globals[newName] != nil {
			return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
		}
		if u.TypeEnv != nil && u.TypeEnv.LookupUserGlobal(newName) != nil {
			return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
		}
		if err := checkLocalCaptureConflicts(u, bind, oldName, newName); err != nil {
			return err
		}
	}
	return nil
}

func checkGlobalCaptureConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
	seen := map[string]bool{}
	for _, cr := range r.Contexts {
		u := cr.Unit
		bind := cr.Binding
		if u == nil || bind == nil || u.Symbols == nil {
			continue
		}
		key := u.RootURI + ":" + itoa(bind.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		foundRef := false
		for i := range u.Symbols.Refs {
			ref := u.Symbols.Refs[i]
			if ref.Binding != bind || ref.InDoc {
				continue
			}
			foundRef = true
			if local := visibleValueBindingAt(u, ref.FlatSpan.Start, newName, nil); local != nil {
				return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
			}
		}
		if !foundRef {
			if local := visibleValueBindingAt(u, bind.NameSpan.Start, newName, nil); local != nil {
				return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
			}
		}
	}
	// Meta-declared global references are tracked as meta-key occurrences
	// rather than Binding refs; validate those against local scopes too.
	if idx != nil && strings.HasPrefix(r.MetaKey, "meta-global:") {
		for _, occ := range idx.Occurrences() {
			if occ.Unit == nil || occ.MetaKey != r.MetaKey || occ.URI == "" {
				continue
			}
			u := occ.Unit
			if u.Assembled == nil || u.Assembled.Map == nil {
				continue
			}
			for _, fp := range u.Assembled.Map.OriginToFlat(occ.URI, occ.Span.Start) {
				if local := visibleValueBindingAt(u, fp.Offset, newName, nil); local != nil {
					return &RenameError{Kind: ErrKindConflict, Message: shadowConflictMessage(oldName, newName)}
				}
			}
		}
	}
	return nil
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func classHasField(cd *types.ClassDef, name string) bool {
	seen := map[*types.ClassDef]bool{}
	for c := cd; c != nil; c = c.Parent {
		if seen[c] {
			break
		}
		seen[c] = true
		if c.Fields != nil {
			if _, ok := c.Fields[name]; ok {
				return true
			}
		}
	}
	return false
}

func tableTypeHasField(t *types.Type, name string) bool {
	if t == nil {
		return false
	}
	if t.Kind == types.KindTable && t.Shape != nil && t.Shape.Fields != nil {
		if _, ok := t.Shape.Fields[name]; ok {
			return true
		}
	}
	if t.Kind == types.KindClass && t.Class != nil {
		return classHasField(t.Class, name)
	}
	return false
}

func checkMetaGenericConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
	prefix := strings.TrimSuffix(r.MetaKey, ":"+oldName)
	for _, occ := range idx.Occurrences() {
		if occ.Unit != nil || occ.Role != index.RoleDeclaration {
			continue
		}
		if occ.FolderURI != r.MetaFolder || occ.Kind != "generic" || occ.Name != newName {
			continue
		}
		if strings.HasPrefix(occ.MetaKey, prefix+":") {
			return &RenameError{Kind: ErrKindConflict, Message: genericCollisionMessage(oldName, newName)}
		}
	}
	return nil
}

func checkMemberConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
	ownerName := r.OwnerName
	for _, cr := range r.Contexts {
		bind := cr.Binding
		if bind == nil || bind.Owner == nil {
			continue
		}
		owner := bind.Owner
		if ownerName == "" {
			ownerName = owner.Name
		}
		if owner.MemberSet != nil && owner.MemberSet.Members != nil {
			if _, ok := owner.MemberSet.Members[newName]; ok {
				return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
			}
		}
		u := cr.Unit
		if u != nil && u.TypeEnv != nil && owner.IsType {
			if owner.TypeTag == "class" {
				if cd := u.TypeEnv.Classes[owner.Name]; cd != nil && classHasField(cd, newName) {
					return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
				}
			}
			if owner.TypeTag == "enum" {
				if ed := u.TypeEnv.Enums[owner.Name]; ed != nil {
					if _, ok := ed.Values[newName]; ok {
						return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
					}
				}
			}
		}
	}
	if strings.HasPrefix(r.MetaKey, "meta-member:") && r.MetaFolder != "" {
		env := idx.MetaEnv(r.MetaFolder)
		if env != nil {
			if ownerName == "" {
				parts := strings.Split(r.MetaKey, ":")
				if len(parts) >= 4 {
					ownerName = parts[2]
				}
			}
			if cd := env.Classes[ownerName]; cd != nil && classHasField(cd, newName) {
				return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
			}
			if ed := env.Enums[ownerName]; ed != nil {
				if _, ok := ed.Values[newName]; ok {
					return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
				}
			}
			if gd := env.Globals[ownerName]; gd != nil && tableTypeHasField(gd.Type, newName) {
				return &RenameError{Kind: ErrKindConflict, Message: memberCollisionMessage(oldName, newName, ownerName)}
			}
		}
	}
	return nil
}

func unitDeclaresGenericName(u *analysis.Unit, name string) bool {
	if u == nil || u.Tree == nil {
		return false
	}
	_, _, _, infos := types.ScanDocBlocks(u.Tree)
	for _, info := range infos {
		if info == nil {
			continue
		}
		for _, gp := range info.Generics {
			if gp.Name == name {
				return true
			}
		}
		for _, cl := range info.Classes {
			for _, gp := range cl.GenericDefs {
				if gp.Name == name {
					return true
				}
			}
		}
	}
	return false
}

func checkTypeConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
	return checkTypeNameConflicts(idx, r, oldName, newName, true)
}

func checkTypeNameConflicts(idx *index.Index, r *index.Resolved, oldName, newName string, checkGenerics bool) error {
	if luacats.IsPrimitiveType(newName) {
		return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
	}
	if e := catalog.Default().Lookup(newName); e != nil &&
		(e.Kind == catalog.KindAlias || e.Kind == catalog.KindClass || e.Kind == catalog.KindEnum) {
		return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
	}
	for _, uc := range affectedUnitContexts(idx, r) {
		u := uc.Unit
		if u == nil {
			continue
		}
		if u.Symbols != nil {
			if t := u.Symbols.Types[newName]; t != nil {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
		}
		if u.TypeEnv != nil {
			if _, _, _, _, ok := u.TypeEnv.LookupTypeDecl(newName); ok {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
		}
		if checkGenerics && unitDeclaresGenericName(u, newName) {
			return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
		}
	}
	if r.MetaFolder != "" {
		if env := idx.MetaEnv(r.MetaFolder); env != nil {
			if cd := env.Classes[newName]; cd != nil {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
			if ad := env.Aliases[newName]; ad != nil {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
			if ed := env.Enums[newName]; ed != nil {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
		}
		if checkGenerics {
			for _, occ := range idx.Occurrences() {
				if occ.FolderURI == r.MetaFolder && occ.Kind == "generic" && occ.Name == newName {
					return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
				}
			}
		}
	}
	return nil
}

// PlanRename validates a rename and returns edits keyed by origin URI, sorted
// in descending byte order per document and guaranteed non-overlapping.
func PlanRename(idx *index.Index, uri string, offset int, newName string) (map[string][]Edit, error) {
	r := idx.ResolveAt(uri, offset)
	if r == nil {
		return nil, &RenameError{Kind: ErrKindNoSymbol, Message: "cannot rename: no renameable symbol at position"}
	}
	if r.Unresolved {
		return nil, &RenameError{Kind: ErrKindUnresolved, Message: unresolvedMessage(r.Name)}
	}
	oldName := r.Name
	if oldName == "" {
		oldName = r.RawText
	}
	if r.Conflicting {
		return nil, &RenameError{Kind: ErrKindConflict, Message: conflictMessage(oldName, r.ConflictCarts)}
	}
	if r.IsBuiltin {
		return nil, &RenameError{Kind: ErrKindBuiltin, Message: builtinMessage(oldName)}
	}
	if err := ValidateIdentifier(newName); err != nil {
		return nil, err
	}
	if newName == r.Name {
		return nil, nil
	}
	occs := idx.RenameOccurrences(r)
	if len(occs) == 0 {
		return nil, &RenameError{Kind: ErrKindNoEditable, Message: noEditableMessage(oldName)}
	}
	cat := targetCategory(r)
	switch cat {
	case "global":
		if err := checkGlobalConflicts(idx, r, oldName, newName); err != nil {
			return nil, err
		}
		if err := checkGlobalCaptureConflicts(idx, r, oldName, newName); err != nil {
			return nil, err
		}
	case "local":
		if e := catalog.Default().Lookup(newName); e != nil {
			return nil, &RenameError{Kind: ErrKindConflict, Message: globalBuiltinMessage(oldName, newName)}
		}
		if luacats.IsPrimitiveType(newName) {
			return nil, &RenameError{Kind: ErrKindConflict, Message: globalBuiltinMessage(oldName, newName)}
		}
		if err := checkLocalConflicts(r, oldName, newName, false); err != nil {
			return nil, err
		}
		if err := checkLocalLexicalConflicts(r, oldName, newName); err != nil {
			return nil, err
		}
	case "generic":
		if err := checkTypeNameConflicts(idx, r, oldName, newName, false); err != nil {
			return nil, err
		}
		if err := checkLocalConflicts(r, oldName, newName, true); err != nil {
			return nil, err
		}
		if strings.HasPrefix(r.MetaKey, "meta-generic:") {
			if err := checkMetaGenericConflicts(idx, r, oldName, newName); err != nil {
				return nil, err
			}
		}
	case "member":
		if err := checkMemberConflicts(idx, r, oldName, newName); err != nil {
			return nil, err
		}
	case "type":
		if err := checkTypeConflicts(idx, r, oldName, newName); err != nil {
			return nil, err
		}
	}
	edits := map[string][]Edit{}
	for _, occ := range occs {
		if occ.URI == "" || occ.Span.Start == occ.Span.End {
			continue
		}
		edits[occ.URI] = append(edits[occ.URI], Edit{URI: occ.URI, Span: occ.Span, Text: newName})
	}
	if len(edits) == 0 {
		return nil, &RenameError{Kind: ErrKindNoEditable, Message: noEditableMessage(oldName)}
	}
	for uri := range edits {
		list := edits[uri]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Span.Start != list[j].Span.Start {
				return list[i].Span.Start > list[j].Span.Start
			}
			return list[i].Span.End > list[j].Span.End
		})
		for i := 1; i < len(list); i++ {
			if list[i].Span.End > list[i-1].Span.Start {
				return nil, &RenameError{Kind: ErrKindOverlap, Message: fmt.Sprintf("cannot rename '%s': overlapping rename edits", oldName)}
			}
		}
		edits[uri] = list
	}
	return edits, nil
}
