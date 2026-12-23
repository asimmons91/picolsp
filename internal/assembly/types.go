// Package assembly resolves #include directives and builds the virtual flat
// PICO-8 program with a bidirectional source map and contributor attribution.
// It has no LSP dependencies.
package assembly

import (
	"github.com/asimmons91/picolsp/internal/source"
)

// SegmentKind identifies how a flat-buffer segment maps to origins.
type SegmentKind string

const (
	SegmentRootCode     SegmentKind = "RootCode"
	SegmentIncludedCode SegmentKind = "IncludedCode"
	SegmentSynthetic    SegmentKind = "Synthetic"
)

// ContributorKey is the stable identity of a contributor.
type ContributorKey string

// Contributor describes a root tab or external included file.
type Contributor struct {
	Key         ContributorKey
	Kind        string // "cart-tab" or "file"
	URI         string
	Path        string // display/resolved path when applicable
	Tab         int    // 0-based ordinal for cart-tab, -1 for files
	Label       string
	AnchorURI   string
	AnchorSpan  source.Span
	Spans       []source.Span // flat ranges attributed to this contributor
	Occurrences int           // number of expansions attributed to this contributor
}

// Segment partitions the assembled flat buffer. Non-synthetic segments are
// verbatim byte maps (FlatEnd-FlatStart == OriginEnd-OriginStart).
type Segment struct {
	FlatStart   int
	FlatEnd     int
	Kind        SegmentKind
	OriginURI   string
	OriginStart int
	OriginEnd   int
	Contributor ContributorKey
}

// OriginPos identifies a byte offset in an origin document.
type OriginPos struct {
	URI    string
	Offset int
}

// FlatPos identifies a byte offset in the assembled flat buffer.
type FlatPos struct {
	Offset int
}

// OriginDiagnostic is an assembly/include diagnostic in origin coordinates.
type OriginDiagnostic struct {
	Code     string
	Severity source.Severity
	Message  string
	URI      string
	Span     source.Span
}

// IncludeInfo records a resolved top-level include directive for optional
// include-filename go-to-definition (Phase 3).
type IncludeInfo struct {
	DirectiveSpan source.Span // origin root span of the directive line content
	FilenameSpan  source.Span // origin root span of the filename portion
	TargetURI     string
	TargetSpan    source.Span // target origin anchor (start or selected .p8 tab)
	HasTarget     bool
}

// Assembled is the result of assembling a cart or standalone .lua root.
type Assembled struct {
	Text         []byte
	Map          *SourceMap
	Contributors []Contributor
	Diagnostics  []OriginDiagnostic
	Includes     []IncludeInfo
	Sources      map[string][]byte // origin URI -> raw origin bytes
	// SuppressedSyntaxSpans are flat spans whose syntax diagnostics should be
	// dropped (nested include lines left verbatim in the flat buffer).
	SuppressedSyntaxSpans []source.Span
}

// AssembledLenMismatch reports whether the source map does not partition Text.
func (a *Assembled) AssembledLenMismatch() bool {
	if a == nil || a.Map == nil {
		return true
	}
	pos := 0
	for _, seg := range a.Map.Segments {
		if seg.FlatStart != pos || seg.FlatEnd < seg.FlatStart {
			return true
		}
		pos = seg.FlatEnd
	}
	return pos != len(a.Text) || a.Map.FlatLen != len(a.Text)
}

// Resolver supplies file metadata/contents for include resolution and maps
// host paths to origin URIs. Implementations may overlay unsaved buffers.
type Resolver interface {
	Stat(path string) (FileInfo, error)
	ReadFile(path string) ([]byte, error)
	URI(path string) string
}

// MetaPathChecker is an optional Resolver capability that identifies
// configured meta files, which must never be assembled as cart code or counted
// toward cart budgets.
type MetaPathChecker interface {
	IsMetaPath(path string) bool
}

// FileInfo is the minimal stat information assembly needs.
type FileInfo struct {
	IsDir     bool
	IsRegular bool
}

// RootKind distinguishes cart and standalone .lua roots.
type RootKind string

const (
	RootCart       RootKind = "cart"
	RootStandalone RootKind = "standalone"
)

// Root is the top-level unit input.
type Root struct {
	Kind RootKind
	URI  string
	Path string // host path used to resolve relative includes; empty disables includes
	Data []byte
}
