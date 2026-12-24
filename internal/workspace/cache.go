package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

type unitCache struct {
	mu      sync.Mutex
	entries map[string]*cachedUnit
}

type cachedUnit struct {
	unit         *analysis.Unit
	rootHash     string
	configHash   string
	metaHash     string
	originHashes map[string]string
	originMeta   map[string]bool
}

func newUnitCache() *unitCache {
	return &unitCache{entries: map[string]*cachedUnit{}}
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func configHash(cfg config.Config) string {
	var b strings.Builder
	b.WriteString("standalone=")
	b.WriteString(strings.Join(cfg.Files.StandaloneLuaGlobs, "\x1f"))
	b.WriteString("|exclude=")
	b.WriteString(strings.Join(cfg.Workspace.Exclude, "\x1f"))
	fmt.Fprintf(&b, "|budget=%d/%t/%t|meta=%s|exp=%t|lint=%s/%t/%t/%s/%s/%s/%t/%s/%d/%s|fmt=%d/%s/%s/%s/%s/%s/%s/%t|sev=",
		cfg.Budget.WarningThreshold, cfg.Budget.Warnings, cfg.Budget.CodeLens,
		strings.Join(cfg.MetaFiles, "\x1f"), cfg.Experimental.BudgetNotifications,
		cfg.Lint.Preset, cfg.Lint.EmptyIfCommentsCount, cfg.Lint.EmptyLoopCommentsCount,
		cfg.Lint.ShadowedLocalIgnorePattern, cfg.Lint.UnusedLocalIgnorePattern,
		cfg.Lint.UnusedParameterIgnorePattern, cfg.Lint.UnusedParameterAllowUnusedSelf,
		cfg.Lint.UnscopedGlobalWriteIgnorePattern, cfg.Lint.CyclomaticMaximumComplexity,
		cfg.Lint.MultipleStatementsOneLineIf,
		cfg.Formatter.ColumnWidth, cfg.Formatter.LineEndings, cfg.Formatter.QuoteStyle,
		cfg.Formatter.CallParentheses, cfg.Formatter.SpaceAfterFunctionNames,
		cfg.Formatter.BlockNewlineGaps, cfg.Formatter.CollapseSimpleStatement, cfg.Formatter.SortRequires)
	keys := make([]string, 0, len(cfg.Diagnostics.Severities))
	for k := range cfg.Diagnostics.Severities {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(cfg.Diagnostics.Severities[k])
		b.WriteByte('\x1e')
	}
	return hashBytes([]byte(b.String()))
}

func metaScopeHash(folder FolderState, sources map[string][]byte) string {
	if len(folder.MetaFiles) == 0 {
		return hashBytes(nil)
	}
	var b strings.Builder
	files := append([]string(nil), folder.MetaFiles...)
	sort.Strings(files)
	for _, uri := range files {
		b.WriteString(uri)
		b.WriteByte(0)
		b.WriteString(hashBytes(sources[uri]))
		b.WriteByte('\n')
	}
	return hashBytes([]byte(b.String()))
}

func (c *unitCache) lookup(rootURI, rootHash, cfgHash, metaHash string, res *workspaceResolver) *analysis.Unit {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	entry := c.entries[rootURI]
	c.mu.Unlock()
	if entry == nil || entry.unit == nil || entry.rootHash != rootHash ||
		entry.configHash != cfgHash || entry.metaHash != metaHash {
		return nil
	}
	for uri, want := range entry.originHashes {
		p, ok := source.URIToPath(uri)
		if !ok || p == "" {
			return nil
		}
		data, err := res.ReadFile(p)
		if err != nil || hashBytes(data) != want {
			return nil
		}
		if res.IsMetaPath(p) != entry.originMeta[uri] {
			return nil
		}
	}
	return entry.unit
}

// unitHasIncludeErrors reports whether a unit recorded a failed/invalid include
// attempt. Such units are not cached: the missing/invalid target (or its meta
// classification) can change without changing any successfully read origin.
func unitHasIncludeErrors(unit *analysis.Unit) bool {
	if unit == nil {
		return false
	}
	for _, d := range unit.Diagnostics {
		if strings.HasPrefix(d.Code, "include-") {
			return true
		}
	}
	return false
}

func (c *unitCache) delete(rootURI string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, rootURI)
	c.mu.Unlock()
}

func (c *unitCache) store(rootURI string, unit *analysis.Unit, rootHash, cfgHash, metaHash string, res *workspaceResolver) {
	if c == nil || unit == nil {
		return
	}
	if unitHasIncludeErrors(unit) {
		c.delete(rootURI)
		return
	}
	hashes := make(map[string]string, len(unit.ContentHashes))
	meta := make(map[string]bool, len(unit.ContentHashes))
	for k, v := range unit.ContentHashes {
		hashes[k] = v
		if p, ok := source.URIToPath(k); ok && res != nil {
			meta[k] = res.IsMetaPath(p)
		}
	}
	c.mu.Lock()
	c.entries[rootURI] = &cachedUnit{
		unit: unit, rootHash: rootHash, configHash: cfgHash,
		metaHash: metaHash, originHashes: hashes, originMeta: meta,
	}
	c.mu.Unlock()
}

func (c *unitCache) evict(active map[string]bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if !active[k] {
			delete(c.entries, k)
		}
	}
}

func analyzeCached(c *unitCache, root assembly.Root, res *workspaceResolver, cfg config.Config, opts analysis.Options, metaHash string) *analysis.Unit {
	cfgHash := configHash(cfg)
	rootHash := hashBytes(root.Data)
	if c != nil {
		if u := c.lookup(root.URI, rootHash, cfgHash, metaHash, res); u != nil {
			return u
		}
	}
	u := analysis.AnalyzeWithOptions(root, res, cfg, opts)
	if c != nil {
		c.store(root.URI, u, rootHash, cfgHash, metaHash, res)
	}
	return u
}
