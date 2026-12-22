package refactor

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/index"
	"github.com/asimmons91/picolsp/internal/source"
)

// IncludeRename describes one old->new file URI pair for include rewriting.
type IncludeRename struct {
	OldURI string
	NewURI string
}

// IncludePlanOptions carries optional filesystem predicates supplied by the
// LSP layer (the pure planner itself does not touch the filesystem).
type IncludePlanOptions struct {
	IsDirectory func(uri string) bool
}

// IncludePlan is the result of planning include-path rewrites.
type IncludePlan struct {
	Edits    map[string][]Edit
	Warnings []string
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func splitIncludeFilename(raw string) (pathPart, suffix string) {
	lower := asciiLower(raw)
	if idx := strings.LastIndex(lower, ".p8:"); idx >= 0 {
		tail := raw[idx+4:]
		if !strings.ContainsAny(tail, "/\\") {
			return raw[:idx+3], raw[idx+3:]
		}
	}
	return raw, ""
}

// PlanIncludeRewrites rewrites only the filename portion of #include lines in
// indexed cart/standalone roots whose resolved target is renamed. Preserves
// directive spelling, surrounding whitespace, separator style, and .p8:N
// suffix.
func PlanIncludeRewrites(idx *index.Index, renames []IncludeRename, opts IncludePlanOptions) IncludePlan {
	plan := IncludePlan{Edits: map[string][]Edit{}}
	if idx == nil || len(renames) == 0 {
		return plan
	}
	type pathRename struct {
		oldURI  string
		oldPath string
		newURI  string
		newPath string
	}
	byOld := map[string]pathRename{}
	for _, rn := range renames {
		oldPath, okOld := source.URIToPath(rn.OldURI)
		newPath, okNew := source.URIToPath(rn.NewURI)
		if !okOld || !okNew || oldPath == "" || newPath == "" {
			plan.Warnings = append(plan.Warnings, "skipping file rename "+rn.OldURI+" -> "+rn.NewURI+": paths are not file URIs")
			continue
		}
		oldPath = filepath.Clean(oldPath)
		newPath = filepath.Clean(newPath)
		if _, exists := byOld[oldPath]; exists {
			plan.Warnings = append(plan.Warnings, "skipping duplicate file rename for "+rn.OldURI)
			continue
		}
		if opts.IsDirectory != nil && (opts.IsDirectory(rn.OldURI) || opts.IsDirectory(rn.NewURI)) {
			plan.Warnings = append(plan.Warnings, "skipping file rename "+rn.OldURI+" -> "+rn.NewURI+": target is a directory")
			continue
		}
		if strings.HasSuffix(rn.OldURI, "/") || strings.HasSuffix(rn.NewURI, "/") {
			plan.Warnings = append(plan.Warnings, "skipping file rename "+rn.OldURI+" -> "+rn.NewURI+": target is a directory")
			continue
		}
		byOld[oldPath] = pathRename{oldURI: rn.OldURI, oldPath: oldPath, newURI: rn.NewURI, newPath: newPath}
	}
	if len(byOld) == 0 {
		return plan
	}
	units := idx.UnitContexts()
	sort.SliceStable(units, func(i, j int) bool {
		if units[i].Unit == nil || units[j].Unit == nil {
			return units[i].Unit != nil
		}
		return units[i].Unit.RootURI < units[j].Unit.RootURI
	})
	for _, uc := range units {
		u := uc.Unit
		if u == nil || u.Assembled == nil || u.Kind == analysis.UnitUnsupported {
			continue
		}
		if u.Kind != analysis.UnitCart && u.Kind != analysis.UnitStandalone {
			continue
		}
		src := u.OriginSources[u.RootURI]
		if len(src) == 0 {
			continue
		}
		for _, inc := range u.Assembled.Includes {
			targetPath, ok := source.URIToPath(inc.TargetURI)
			if !ok || targetPath == "" {
				continue
			}
			rn, ok := byOld[filepath.Clean(targetPath)]
			if !ok {
				continue
			}
			if u.RootPath == "" {
				plan.Warnings = append(plan.Warnings, "skipping #include rewrite in "+u.RootURI+": root has no filesystem path")
				continue
			}
			if inc.FilenameSpan.Start < 0 || inc.FilenameSpan.End > len(src) ||
				inc.FilenameSpan.Start >= inc.FilenameSpan.End {
				plan.Warnings = append(plan.Warnings, "skipping #include rewrite in "+u.RootURI+": invalid filename span")
				continue
			}
			raw := string(src[inc.FilenameSpan.Start:inc.FilenameSpan.End])
			pathRaw, suffix := splitIncludeFilename(raw)
			if pathRaw == "" {
				continue
			}
			newRel, err := filepath.Rel(filepath.Dir(u.RootPath), rn.newPath)
			if err != nil {
				plan.Warnings = append(plan.Warnings, "skipping #include rewrite in "+u.RootURI+": cannot compute relative path")
				continue
			}
			newRel = filepath.Clean(newRel)
			if newRel == "." || newRel == "" {
				plan.Warnings = append(plan.Warnings, "skipping #include rewrite in "+u.RootURI+": invalid relative path")
				continue
			}
			newText := filepath.ToSlash(newRel)
			if strings.Contains(pathRaw, "\\") {
				newText = strings.ReplaceAll(newText, "/", "\\")
			}
			if newText == pathRaw {
				continue
			}
			editSpan := source.Span{
				Start: inc.FilenameSpan.Start,
				End:   inc.FilenameSpan.Start + len(pathRaw),
			}
			edits := plan.Edits[u.RootURI]
			edits = append(edits, Edit{URI: u.RootURI, Span: editSpan, Text: newText})
			plan.Edits[u.RootURI] = edits
			_ = suffix // suffix bytes are untouched by the filename-only edit span
		}
	}
	for uri, edits := range plan.Edits {
		sort.SliceStable(edits, func(i, j int) bool {
			if edits[i].Span.Start != edits[j].Span.Start {
				return edits[i].Span.Start > edits[j].Span.Start
			}
			return edits[i].Span.End > edits[j].Span.End
		})
		overlap := false
		for i := 1; i < len(edits); i++ {
			if edits[i].Span.End > edits[i-1].Span.Start {
				overlap = true
				break
			}
		}
		if overlap {
			delete(plan.Edits, uri)
			plan.Warnings = append(plan.Warnings, "skipping #include rewrites in "+uri+": overlapping edits")
			continue
		}
		plan.Edits[uri] = edits
	}
	return plan
}
