package workspace

import (
	"bytes"
	"runtime"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

// BudgetProjection reports hypothetical character counts for one workspace
// unit after replacing one origin document's bytes.
type BudgetProjection struct {
	RootURI      string
	BeforeChars  int
	AfterChars   int
	Limit        int
	BeforeTokens int
	AfterTokens  int
	TokenLimit   int
}

type snapshotRootResolver struct {
	files   map[string][]byte
	uris    map[string]string
	meta    map[string]bool
	aliases map[string]string
	docURI  string
}

func (r *snapshotRootResolver) lookup(path string) (string, []byte, bool) {
	return r.lookupFold(path, runtime.GOOS == "darwin" || runtime.GOOS == "windows")
}

func (r *snapshotRootResolver) lookupFold(path string, foldCase bool) (string, []byte, bool) {
	if path == "" {
		return "", nil, false
	}
	p := canonicalFolderPath(path)
	if b, ok := r.files[p]; ok {
		return p, b, true
	}
	candidates := []string{p}
	if r.aliases != nil {
		if target, ok := r.aliases[p]; ok && target != p {
			candidates = append(candidates, target)
		} else if foldCase {
			var matched string
			for alias := range r.aliases {
				if strings.EqualFold(alias, p) {
					matched = alias
					break
				}
			}
			if matched != "" {
				if target := r.aliases[matched]; target != "" && target != p {
					candidates = append(candidates, target)
				}
			}
		}
	}
	for _, cand := range candidates[1:] {
		if b, ok := r.files[cand]; ok {
			return cand, b, true
		}
	}
	if foldCase {
		for _, cand := range candidates {
			for k, b := range r.files {
				if strings.EqualFold(k, cand) {
					return k, b, true
				}
			}
		}
	}
	return "", nil, false
}

func (r *snapshotRootResolver) Stat(path string) (assembly.FileInfo, error) {
	if _, _, ok := r.lookup(path); ok {
		return assembly.FileInfo{IsRegular: true}, nil
	}
	// Reassembly for budget projections must use snapshot bytes only; a file
	// created on disk after the snapshot must not appear in the projection.
	return assembly.FileInfo{}, assembly.ErrNotFound
}

func (r *snapshotRootResolver) ReadFile(path string) ([]byte, error) {
	if _, b, ok := r.lookup(path); ok {
		return append([]byte(nil), b...), nil
	}
	return nil, assembly.ErrNotFound
}

func (r *snapshotRootResolver) IsMetaPath(path string) bool {
	if r == nil || len(r.meta) == 0 || path == "" {
		return false
	}
	p := canonicalFolderPath(path)
	return r.meta[p]
}

func (r *snapshotRootResolver) URI(path string) string {
	if p, _, ok := r.lookup(path); ok {
		if u := r.uris[p]; u != "" {
			return u
		}
		return source.FileURI(p)
	}
	return source.FileURI(path)
}

// HypotheticalCharCounts reassembles every unit contributing docURI with
// formattedDoc replacing that origin document and returns before/after character
// totals for budget safety checks.
func (s *Snapshot) HypotheticalCharCounts(docURI string, formattedDoc []byte) []BudgetProjection {
	if s == nil {
		return nil
	}
	var units []*analysis.Unit
	seen := map[*analysis.Unit]bool{}
	add := func(u *analysis.Unit) {
		if u == nil || u.Kind == analysis.UnitUnsupported || seen[u] || len(u.OriginSources) == 0 {
			return
		}
		if _, ok := u.OriginSources[docURI]; !ok && u.RootURI != docURI {
			return
		}
		seen[u] = true
		units = append(units, u)
	}
	if u := s.RootUnits[docURI]; u != nil {
		add(u)
	}
	for _, parent := range s.IncludedParents[docURI] {
		add(parent)
	}
	if len(units) == 0 {
		return nil
	}
	out := make([]BudgetProjection, 0, len(units))
	for _, u := range units {
		files := make(map[string][]byte, len(u.OriginSources))
		uris := make(map[string]string, len(u.OriginSources))
		for uri, data := range u.OriginSources {
			if p, ok := source.URIToPath(uri); ok {
				cp := canonicalFolderPath(p)
				if uri == docURI {
					files[cp] = append([]byte(nil), formattedDoc...)
				} else {
					files[cp] = append([]byte(nil), data...)
				}
				uris[cp] = uri
			}
		}
		if p, ok := source.URIToPath(docURI); ok {
			cp := canonicalFolderPath(p)
			if _, exists := files[cp]; !exists {
				files[cp] = append([]byte(nil), formattedDoc...)
				uris[cp] = docURI
			} else {
				files[cp] = append([]byte(nil), formattedDoc...)
			}
		}
		meta := make(map[string]bool, len(s.MetaFiles))
		for uri := range s.MetaFiles {
			if p, ok := source.URIToPath(uri); ok {
				meta[canonicalFolderPath(p)] = true
			}
		}
		res := &snapshotRootResolver{files: files, uris: uris, meta: meta, aliases: s.symlinkAliases, docURI: docURI}
		rootData := u.OriginSources[u.RootURI]
		if u.RootURI == docURI {
			rootData = formattedDoc
		}
		kind := assembly.RootStandalone
		if u.Kind == analysis.UnitCart {
			kind = assembly.RootCart
		}
		asm := assembly.Assemble(assembly.Root{
			Kind: kind, URI: u.RootURI, Path: u.RootPath, Data: rootData,
		}, res)
		afterTokens := assembledTokenCount(asm)
		out = append(out, BudgetProjection{
			RootURI: u.RootURI, BeforeChars: u.Chars,
			AfterChars: counting.CountChars(asm.Text), Limit: counting.CharLimit,
			BeforeTokens: u.Tokens.Total, AfterTokens: afterTokens, TokenLimit: counting.TokenLimit,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].RootURI < out[j].RootURI })
	return out
}

// assembledTokenCount counts tokens in assembled text while blanking a leading
// UTF-8 BOM at each origin segment start, matching analysis.
func assembledTokenCount(asm *assembly.Assembled) int {
	if asm == nil {
		return 0
	}
	text := asm.Text
	bom := []byte{0xEF, 0xBB, 0xBF}
	if asm.Map != nil {
		copied := false
		for _, seg := range asm.Map.Segments {
			if seg.Kind == assembly.SegmentSynthetic || seg.OriginStart != 0 {
				continue
			}
			src := asm.Sources[seg.OriginURI]
			if len(src) < len(bom) || !bytes.Equal(src[:len(bom)], bom) {
				continue
			}
			if !copied {
				text = append([]byte(nil), asm.Text...)
				copied = true
			}
			for i := 0; i < len(bom); i++ {
				flat := seg.FlatStart + i
				if flat < seg.FlatEnd && flat < len(text) {
					text[flat] = ' '
				}
			}
		}
	}
	return counting.CountTokens(lexer.Lex(text).Tokens).Total
}
