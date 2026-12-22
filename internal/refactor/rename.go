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
	if e := catalog.Default().Lookup(newName); e != nil && (e.Kind == catalog.KindFunction || e.Kind == catalog.KindCallback) {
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
			if other == nil || other == bind || other.Name != newName || other.ImplicitSelf {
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

func checkTypeConflicts(idx *index.Index, r *index.Resolved, oldName, newName string) error {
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
			if _, _, _, _, ok := u.TypeEnv.LookupUserTypeDecl(newName); ok {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
		}
	}
	if r.MetaFolder != "" {
		if env := idx.MetaEnv(r.MetaFolder); env != nil {
			if cd := env.Classes[newName]; cd != nil && cd.Layer != types.LayerCatalog {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
			if ad := env.Aliases[newName]; ad != nil && ad.Layer != types.LayerCatalog {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
			}
			if ed := env.Enums[newName]; ed != nil && ed.Layer != types.LayerCatalog {
				return &RenameError{Kind: ErrKindConflict, Message: typeCollisionMessage(oldName, newName)}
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
	case "local":
		if err := checkLocalConflicts(r, oldName, newName, false); err != nil {
			return nil, err
		}
	case "generic":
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
