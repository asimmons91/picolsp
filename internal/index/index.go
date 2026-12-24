// Package index builds workspace-wide immutable symbol occurrence tables from
// per-unit analysis outputs and provides reference, rename-occurrence, and
// workspace-symbol queries. It has no LSP or filesystem-walking dependencies.
package index

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// Role classifies a symbol occurrence.
type Role string

const (
	RoleDeclaration Role = "declaration"
	RoleReference   Role = "reference"
	RoleWrite       Role = "write"
)

// Location is a physical source location.
type Location struct {
	URI  string
	Span source.Span
}

// UnitContext pairs an analyzed unit with its owning workspace folder.
type UnitContext struct {
	Unit      *analysis.Unit
	FolderURI string
}

// MetaFile is one configured meta source belonging to a folder scope.
type MetaFile struct {
	URI       string
	FolderURI string
	Source    []byte
}

// Input is the immutable input to Build.
type Input struct {
	Units       []UnitContext
	MetaFiles   []MetaFile
	MetaEnvs    map[string]*types.Env
	FolderRoots map[string]string
}

// Occurrence is one physical symbol occurrence in origin coordinates.
type Occurrence struct {
	URI        string
	Span       source.Span
	Name       string
	Role       Role
	Kind       string // function, method, variable, field, class, type, enum, enum-member, builtin
	OwnerName  string
	IsType     bool
	Unit       *analysis.Unit
	FolderURI  string
	Binding    *analysis.Binding
	Builtin    *catalog.Entry
	MetaKey    string
	Unresolved bool
}

// ContextResolution is the cursor symbol resolved in one compilation context.
type ContextResolution struct {
	Unit       *analysis.Unit
	UnitRoot   string
	FolderURI  string
	Container  string
	Binding    *analysis.Binding
	Builtin    *catalog.Entry
	MetaKey    string
	Kind       string
	Name       string
	OwnerName  string
	IsType     bool
	IsBuiltin  bool
	Decls      []Location
	Key        string
	Missing    bool
	Unresolved bool
	Span       source.Span
	RawText    string
	TokenInfo  *types.TokenInfo
}

// Resolved is a symbol resolved at a document position.
type Resolved struct {
	URI           string
	Span          source.Span
	Name          string
	RawText       string
	Kind          string
	OwnerName     string
	IsType        bool
	IsBuiltin     bool
	BuiltinName   string
	MetaKey       string
	MetaFolder    string
	Unresolved    bool
	Contexts      []ContextResolution
	Conflicting   bool
	ConflictCarts []string
}

// WorkspaceSymbol is one workspace-symbol candidate.
type WorkspaceSymbol struct {
	Name          string
	ContainerName string
	Kind          string // function, method, variable, field, class, type, enum, enum-member
	URI           string
	Span          source.Span
	FullSpan      source.Span
	FolderURI     string
	RelativePath  string
	binding       *analysis.Binding
}

// Index is an immutable workspace-wide symbol occurrence index.
type Index struct {
	units       []UnitContext
	metaFiles   []MetaFile
	metaEnvs    map[string]*types.Env
	folderRoots map[string]string
	occurrences []Occurrence
	byUnit      map[*analysis.Unit][]int
	byDocument  map[string][]*analysis.Unit
	metaByURI   map[string][]int
	metaByKey   map[string][]int
	metaDecls   map[string][]int
	symbols     []WorkspaceSymbol
	texts       map[string][]byte
}

// Build constructs an immutable workspace index.
func Build(in Input) *Index {
	idx := &Index{
		units:       append([]UnitContext(nil), in.Units...),
		metaFiles:   append([]MetaFile(nil), in.MetaFiles...),
		metaEnvs:    in.MetaEnvs,
		folderRoots: in.FolderRoots,
		byUnit:      map[*analysis.Unit][]int{},
		byDocument:  map[string][]*analysis.Unit{},
		metaByURI:   map[string][]int{},
		metaByKey:   map[string][]int{},
		metaDecls:   map[string][]int{},
		texts:       map[string][]byte{},
	}
	if idx.folderRoots == nil {
		idx.folderRoots = map[string]string{}
	}
	if idx.metaEnvs == nil {
		idx.metaEnvs = map[string]*types.Env{}
	}
	sort.SliceStable(idx.units, func(i, j int) bool {
		return unitRoot(idx.units[i].Unit) < unitRoot(idx.units[j].Unit)
	})
	sort.SliceStable(idx.metaFiles, func(i, j int) bool {
		if idx.metaFiles[i].FolderURI != idx.metaFiles[j].FolderURI {
			return idx.metaFiles[i].FolderURI < idx.metaFiles[j].FolderURI
		}
		return idx.metaFiles[i].URI < idx.metaFiles[j].URI
	})
	for _, uc := range idx.units {
		if uc.Unit == nil {
			continue
		}
		for uri, data := range uc.Unit.OriginSources {
			if _, exists := idx.texts[uri]; !exists {
				idx.texts[uri] = data
			}
		}
	}
	for _, mf := range idx.metaFiles {
		if _, exists := idx.texts[mf.URI]; !exists {
			idx.texts[mf.URI] = mf.Source
		}
	}

	// Meta occurrences first so unit TypeInfo supplements can normalize
	// meta-origin declarations.
	for _, mf := range idx.metaFiles {
		idx.buildMetaFile(mf)
	}

	for _, uc := range idx.units {
		if uc.Unit == nil {
			continue
		}
		idx.buildUnitOccurrences(uc)
		for uri := range uc.Unit.OriginSources {
			if !unitMapsAnyCode(uc.Unit, uri) {
				continue
			}
			idx.byDocument[uri] = append(idx.byDocument[uri], uc.Unit)
		}
	}
	for uri := range idx.byDocument {
		sort.SliceStable(idx.byDocument[uri], func(i, j int) bool {
			return unitRoot(idx.byDocument[uri][i]) < unitRoot(idx.byDocument[uri][j])
		})
	}
	for i := range idx.occurrences {
		occ := &idx.occurrences[i]
		if occ.Unit != nil {
			if occ.FolderURI == "" {
				occ.FolderURI = idx.folderForUnit(occ.Unit)
			}
		}
	}
	idx.buildSymbols()
	return idx
}

func unitRoot(u *analysis.Unit) string {
	if u == nil {
		return ""
	}
	return u.RootURI
}

func unitMapsAnyCode(u *analysis.Unit, uri string) bool {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil || uri == "" {
		return false
	}
	return len(u.Assembled.Map.SegmentsForOrigin(uri)) > 0
}

func unitMapsOffset(u *analysis.Unit, uri string, offset int) bool {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil || uri == "" {
		return false
	}
	for _, seg := range u.Assembled.Map.SegmentsForOrigin(uri) {
		if offset >= seg.OriginStart && offset < seg.OriginEnd {
			return true
		}
	}
	return false
}

func (idx *Index) folderForUnit(u *analysis.Unit) string {
	for _, uc := range idx.units {
		if uc.Unit == u {
			return uc.FolderURI
		}
	}
	return ""
}

func (idx *Index) occurrenceIndicesForUnit(u *analysis.Unit) []int {
	var out []int
	for i := range idx.occurrences {
		if idx.occurrences[i].Unit == u {
			out = append(out, i)
		}
	}
	return out
}

// UnitContexts returns a copy of indexed unit contexts in stable root order.
func (idx *Index) UnitContexts() []UnitContext {
	if idx == nil {
		return nil
	}
	return append([]UnitContext(nil), idx.units...)
}

// MetaEnv returns the folder's meta type environment.
func (idx *Index) MetaEnv(folderURI string) *types.Env {
	if idx == nil {
		return nil
	}
	return idx.metaEnvs[folderURI]
}

// Occurrences exposes all indexed occurrences (used by tests and refactor
// conflict checks).
func (idx *Index) Occurrences() []Occurrence {
	if idx == nil {
		return nil
	}
	return append([]Occurrence(nil), idx.occurrences...)
}

func locKey(uri string, span source.Span) string {
	return uri + "\x00" + itoa(span.Start) + ":" + itoa(span.End)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (idx *Index) rawText(uri string, span source.Span) string {
	if idx == nil {
		return ""
	}
	data, ok := idx.texts[uri]
	if !ok || span.Start < 0 || span.End < span.Start || span.End > len(data) {
		return ""
	}
	return string(data[span.Start:span.End])
}

func containerName(uri string) string {
	if p, ok := source.URIToPath(uri); ok && p != "" {
		return filepath.Base(p)
	}
	if i := strings.LastIndexAny(uri, "/\\"); i >= 0 && i+1 < len(uri) {
		return uri[i+1:]
	}
	return uri
}

func symbolKindForBinding(b *analysis.Binding) string {
	if b == nil {
		return ""
	}
	if b.IsType {
		switch b.TypeTag {
		case "class":
			return "class"
		case "enum":
			return "enum"
		default:
			return "type"
		}
	}
	if b.Kind == analysis.BindTableMember && b.Owner != nil && b.Owner.IsType && b.Owner.TypeTag == "enum" {
		return "enum-member"
	}
	switch {
	case b.IsMethod || b.Kind == analysis.BindMethod:
		return "method"
	case b.IsFunction || b.Kind == analysis.BindFunction:
		if b.Kind == analysis.BindTableMember && !b.IsFunction {
			return "field"
		}
		return "function"
	case b.Kind == analysis.BindTableMember:
		return "field"
	default:
		return "variable"
	}
}

func kindCategoryForBinding(b *analysis.Binding) string {
	if b == nil {
		return ""
	}
	switch {
	case b.IsType:
		return "type:" + b.TypeTag
	case b.IsLocal || b.Kind == analysis.BindLocal || b.Kind == analysis.BindParameter ||
		b.Kind == analysis.BindLoopVariable || b.Kind == analysis.BindAnnotationParam:
		if b.Kind == analysis.BindAnnotationParam {
			return "generic"
		}
		switch b.Kind {
		case analysis.BindParameter:
			return "local:parameter"
		case analysis.BindLoopVariable:
			return "local:loop"
		default:
			return "local"
		}
	case b.Owner != nil || b.Kind == analysis.BindTableMember || b.Kind == analysis.BindMethod:
		return "member"
	case b.IsGlobal || b.Kind == analysis.BindGlobal || b.Kind == analysis.BindFunction:
		return "global"
	default:
		return string(b.Kind)
	}
}
