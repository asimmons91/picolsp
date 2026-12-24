// Package workspace manages workspace folders, open-document overlays, cart
// discovery, include graphs, configuration state, and immutable snapshots.
// It has no LSP types.
package workspace

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/index"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// Folder describes a workspace folder.
type Folder struct {
	URI  string
	Path string
}

// Document is an open-document overlay.
type Document struct {
	URI        string
	Path       string
	Text       []byte
	Version    int
	LanguageID string
}

// FolderState is a folder with its effective configuration.
type FolderState struct {
	URI       string
	Path      string
	Config    config.Config
	TypeEnv   *types.Env
	MetaFiles []string
}

// ConfigWarning is a non-fatal configuration warning surfaced to clients.
type ConfigWarning struct {
	URI     string
	Message string
}

// PublishTarget is one origin document's diagnostics for publication.
type PublishTarget struct {
	URI         string
	Diagnostics []analysis.Diagnostic
	Version     int
	HasVersion  bool
}

// Snapshot is an immutable workspace view.
type Snapshot struct {
	Folders         []FolderState
	Documents       map[string]Document // canonical URI -> open document overlay
	RootUnits       map[string]*analysis.Unit
	IncludedParents map[string][]*analysis.Unit // included file URI -> parent units
	ConfigWarnings  []ConfigWarning
	MetaFiles       map[string]bool
	MetaSources     map[string][]byte
	MetaDiagnostics map[string][]analysis.Diagnostic
	Index           *index.Index
	global          config.Config
	folderByPath    []FolderState // sorted deepest path first

	symlinkAliases map[string]string

	publishOnce  sync.Once
	publishCache []PublishTarget
}

// Manager holds mutable workspace state and builds immutable snapshots.
type Manager struct {
	mu             sync.Mutex
	folders        []Folder
	globalLayer    config.Layer
	folderSettings map[string]config.Layer // keyed canonical folder URI
	docs           map[string]Document     // canonical URI -> open doc
	cache          *unitCache
}

// NewManager creates an empty workspace manager.
func NewManager() *Manager {
	return &Manager{folderSettings: make(map[string]config.Layer), docs: make(map[string]Document), cache: newUnitCache()}
}

// NormalizeURI canonicalizes file URIs; non-file URIs are returned unchanged.
func NormalizeURI(raw string) string {
	if p, ok := source.URIToPath(raw); ok {
		return source.FileURI(canonicalExistingPath(p))
	}
	return raw
}

func canonicalFolderPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" && len(path) >= 2 && path[1] == ':' && path[0] >= 'a' && path[0] <= 'z' {
		path = string(path[0]-('a'-'A')) + path[1:]
	}
	return path
}

func canonicalExistingPath(path string) string {
	p := canonicalFolderPath(path)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if resolved, ok := resolveCaseInsensitivePath(p, true); ok {
			return resolved
		}
	}
	return p
}

// SetFolders replaces workspace folders.
func (m *Manager) SetFolders(folders []Folder) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	out := make([]Folder, 0, len(folders))
	for _, f := range folders {
		// Always canonicalize a file URI, even when Path was also pre-populated
		// by the caller; folder-settings keys and config lookup must agree.
		if f.URI != "" {
			if p, ok := source.URIToPath(f.URI); ok {
				f.Path = canonicalExistingPath(p)
				f.URI = source.FileURI(f.Path)
			} else if f.Path == "" {
				continue
			}
		} else if f.Path != "" {
			f.Path = canonicalExistingPath(f.Path)
			f.URI = source.FileURI(f.Path)
		}
		if f.URI == "" || f.Path == "" || seen[f.URI] {
			continue
		}
		seen[f.URI] = true
		out = append(out, Folder{URI: f.URI, Path: f.Path})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].URI < out[j].URI })
	m.folders = out
	if m.folderSettings != nil {
		active := make(map[string]bool, len(out))
		for _, f := range out {
			active[NormalizeURI(f.URI)] = true
		}
		for uri := range m.folderSettings {
			if !active[uri] {
				delete(m.folderSettings, uri)
			}
		}
	}
}

// Folders returns a copy of the configured workspace folders.
func (m *Manager) Folders() []Folder {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Folder(nil), m.folders...)
}

// SetGlobalSettings sets the global LSP settings layer.
func (m *Manager) SetGlobalSettings(layer config.Layer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.globalLayer = layer
}

// SetFolderSettings sets the LSP settings layer for one workspace folder URI.
func (m *Manager) SetFolderSettings(folderURI string, layer config.Layer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := NormalizeURI(folderURI)
	m.folderSettings[key] = layer
}

// DidOpen records an open document overlay and returns its canonical URI.
func (m *Manager) DidOpen(uri string, text []byte, version int, languageID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	curi := NormalizeURI(uri)
	path := ""
	if p, ok := source.URIToPath(uri); ok {
		path = canonicalExistingPath(p)
		curi = source.FileURI(path)
	}
	m.docs[curi] = Document{
		URI: curi, Path: path, Text: append([]byte(nil), text...),
		Version: version, LanguageID: languageID,
	}
	return curi
}

// DidChange replaces an open document's full text.
func (m *Manager) DidChange(uri string, text []byte, version int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	curi := NormalizeURI(uri)
	doc, ok := m.docs[curi]
	if !ok {
		return
	}
	doc.Text = append([]byte(nil), text...)
	doc.Version = version
	m.docs[curi] = doc
}

// DidClose removes an open document overlay.
func (m *Manager) DidClose(uri string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.docs, NormalizeURI(uri))
}

// IsOpen reports whether canonical URI is currently open.
func (m *Manager) IsOpen(uri string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.docs[NormalizeURI(uri)]
	return ok
}

// DidRenameFile updates an open overlay when a file is renamed via editor file
// operations, making the change idempotent with later watcher events.
func (m *Manager) DidRenameFile(oldURI, newURI string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	oldCuri := NormalizeURI(oldURI)
	doc, ok := m.docs[oldCuri]
	if !ok {
		return
	}
	delete(m.docs, oldCuri)
	newCuri := NormalizeURI(newURI)
	if p, ok := source.URIToPath(newURI); ok {
		doc.Path = canonicalExistingPath(p)
		newCuri = source.FileURI(doc.Path)
	}
	doc.URI = newCuri
	m.docs[newCuri] = doc
}

// DidDeleteFile removes a deleted file's open overlay.
func (m *Manager) DidDeleteFile(uri string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.docs, NormalizeURI(uri))
}

type managerState struct {
	folders        []Folder
	globalLayer    config.Layer
	folderSettings map[string]config.Layer
	docs           map[string]Document
	cache          *unitCache
}

func (m *Manager) stateCopy() managerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := managerState{
		folders:        append([]Folder(nil), m.folders...),
		globalLayer:    m.globalLayer,
		folderSettings: make(map[string]config.Layer, len(m.folderSettings)),
		docs:           make(map[string]Document, len(m.docs)),
		cache:          m.cache,
	}
	for k, v := range m.folderSettings {
		st.folderSettings[k] = v
	}
	for k, v := range m.docs {
		v.Text = append([]byte(nil), v.Text...)
		st.docs[k] = v
	}
	return st
}

// Snapshot builds a fresh immutable workspace snapshot.
func (m *Manager) Snapshot() *Snapshot {
	snap, _ := m.SnapshotWithProgress(context.Background(), nil)
	return snap
}

// SnapshotWithProgress builds a snapshot, checking ctx for cancellation and
// reporting processed/total units through progress when non-nil.
func (m *Manager) SnapshotWithProgress(ctx context.Context, progress func(processed, total int)) (*Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	st := m.stateCopy()
	return buildSnapshot(ctx, st, progress)
}

type workspaceResolver struct {
	overlays  map[string]Document // canonical path -> document for open file docs
	metaPaths map[string]bool
	mu        sync.Mutex
	reads     map[string][]byte
	aliases   map[string]string // canonical requested path -> captured resolved path
}

func metaPathIdentityKeys(path string) []string {
	var keys []string
	add := func(p string) {
		if p == "" {
			return
		}
		keys = append(keys, canonicalFolderPath(p), canonicalExistingPath(p))
	}
	add(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		add(resolved)
	}
	return keys
}

func (r *workspaceResolver) IsMetaPath(path string) bool {
	if r == nil || len(r.metaPaths) == 0 {
		return false
	}
	for _, k := range metaPathIdentityKeys(path) {
		if r.metaPaths[k] {
			return true
		}
	}
	return false
}

func (r *workspaceResolver) resolvePath(path string) string {
	raw := canonicalFolderPath(path)
	p := canonicalExistingPath(path)
	if p != raw {
		r.mu.Lock()
		if r.aliases == nil {
			r.aliases = make(map[string]string)
		}
		r.aliases[raw] = p
		r.mu.Unlock()
	}
	if _, ok := r.overlays[p]; ok {
		return p
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		for k := range r.overlays {
			if strings.EqualFold(k, p) {
				return k
			}
		}
	}
	return p
}

func resolveCaseInsensitivePath(path string, enabled bool) (string, bool) {
	if !enabled {
		return "", false
	}
	path = canonicalFolderPath(path)
	vol := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, vol)
	sep := string(filepath.Separator)
	root := vol + sep
	if !strings.HasPrefix(rest, sep) {
		root = vol
	}
	parts := strings.Split(strings.Trim(rest, sep), sep)
	cur := root
	resolvedAny := false
	for i, part := range parts {
		if part == "" {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			// If the exact component still resolves (e.g. an 8.3 short name on
			// Windows), keep it; otherwise append the remaining original parts.
			if _, statErr := os.Lstat(filepath.Join(cur, part)); statErr == nil {
				cur = filepath.Join(cur, part)
				continue
			}
			cur = filepath.Join(append([]string{cur}, parts[i:]...)...)
			return filepath.Clean(cur), resolvedAny
		}
		match := ""
		for _, e := range entries {
			if e.Name() == part {
				match = e.Name()
				break
			}
		}
		if match == "" {
			for _, e := range entries {
				if strings.EqualFold(e.Name(), part) {
					match = e.Name()
					break
				}
			}
		}
		if match == "" {
			// Directory listings use long names, so an existing 8.3 short name
			// (e.g. RUNNER~1) has no equal-fold entry; preserve it when it
			// resolves on disk instead of treating the path as missing.
			if _, statErr := os.Lstat(filepath.Join(cur, part)); statErr == nil {
				cur = filepath.Join(cur, part)
				continue
			}
			cur = filepath.Join(append([]string{cur}, parts[i:]...)...)
			return filepath.Clean(cur), resolvedAny
		}
		if match != part {
			resolvedAny = true
		}
		cur = filepath.Join(cur, match)
	}
	return filepath.Clean(cur), resolvedAny
}

func (r *workspaceResolver) Stat(path string) (assembly.FileInfo, error) {
	p := r.resolvePath(path)
	if _, ok := r.overlays[p]; ok {
		return assembly.FileInfo{IsRegular: true}, nil
	}
	r.mu.Lock()
	_, cached := r.reads[p]
	r.mu.Unlock()
	if cached {
		return assembly.FileInfo{IsRegular: true}, nil
	}
	fi, err := os.Stat(p)
	if err != nil {
		return assembly.FileInfo{}, err
	}
	return assembly.FileInfo{IsDir: fi.IsDir(), IsRegular: fi.Mode().IsRegular()}, nil
}

func (r *workspaceResolver) ReadFile(path string) ([]byte, error) {
	p := r.resolvePath(path)
	if doc, ok := r.overlays[p]; ok {
		return append([]byte(nil), doc.Text...), nil
	}
	r.mu.Lock()
	if data, ok := r.reads[p]; ok {
		r.mu.Unlock()
		return append([]byte(nil), data...), nil
	}
	r.mu.Unlock()
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.reads == nil {
		r.reads = make(map[string][]byte)
	}
	r.reads[p] = append([]byte(nil), data...)
	r.mu.Unlock()
	return data, nil
}

func (r *workspaceResolver) URI(path string) string {
	return source.FileURI(r.resolvePath(path))
}

func buildSnapshot(ctx context.Context, st managerState, progress func(processed, total int)) (*Snapshot, error) {
	checkCtx := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	if err := checkCtx(); err != nil {
		return nil, err
	}
	snap := &Snapshot{
		Documents:       make(map[string]Document, len(st.docs)),
		RootUnits:       make(map[string]*analysis.Unit),
		IncludedParents: make(map[string][]*analysis.Unit),
		MetaFiles:       make(map[string]bool),
		MetaSources:     make(map[string][]byte),
		MetaDiagnostics: make(map[string][]analysis.Diagnostic),
	}

	// Folder configs: defaults < .picolsp.json < folder LSP settings.
	for _, f := range st.folders {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		var layers []config.Layer
		cfgPath := filepath.Join(f.Path, config.DefaultPath)
		if fi, err := os.Stat(cfgPath); err == nil {
			if !fi.Mode().IsRegular() {
				snap.ConfigWarnings = append(snap.ConfigWarnings, ConfigWarning{
					URI: f.URI, Message: cfgPath + ": not a regular file",
				})
			} else {
				layer, err := config.LoadFile(cfgPath)
				if err != nil {
					snap.ConfigWarnings = append(snap.ConfigWarnings, ConfigWarning{
						URI: f.URI, Message: cfgPath + ": " + err.Error(),
					})
				} else {
					layers = append(layers, layer)
				}
			}
		} else if !os.IsNotExist(err) {
			snap.ConfigWarnings = append(snap.ConfigWarnings, ConfigWarning{
				URI: f.URI, Message: cfgPath + ": " + err.Error(),
			})
		}
		if layer, ok := st.folderSettings[NormalizeURI(f.URI)]; ok {
			layers = append(layers, layer)
		}
		cfg, warns := config.Effective(layers...)
		for _, w := range warns {
			snap.ConfigWarnings = append(snap.ConfigWarnings, ConfigWarning{URI: f.URI, Message: w})
		}
		snap.Folders = append(snap.Folders, FolderState{URI: f.URI, Path: f.Path, Config: cfg})
	}
	sort.SliceStable(snap.Folders, func(i, j int) bool { return snap.Folders[i].URI < snap.Folders[j].URI })
	// Deepest folder first for ownership.
	snap.folderByPath = append([]FolderState(nil), snap.Folders...)
	sort.SliceStable(snap.folderByPath, func(i, j int) bool {
		if len(snap.folderByPath[i].Path) != len(snap.folderByPath[j].Path) {
			return len(snap.folderByPath[i].Path) > len(snap.folderByPath[j].Path)
		}
		return snap.folderByPath[i].URI < snap.folderByPath[j].URI
	})
	globalCfg, gw := config.Effective(st.globalLayer)
	for _, w := range gw {
		snap.ConfigWarnings = append(snap.ConfigWarnings, ConfigWarning{Message: w})
	}
	snap.global = globalCfg
	snap.ConfigWarnings = dedupeWarnings(snap.ConfigWarnings)

	// Open document overlays and path-based resolver.
	overlaysByPath := make(map[string]Document)
	for uri, doc := range st.docs {
		if doc.Path != "" {
			overlaysByPath[canonicalExistingPath(doc.Path)] = doc
		}
		// Ensure canonical URI for file docs.
		if doc.URI == "" {
			doc.URI = uri
		}
		snap.Documents[uri] = doc
	}
	res := &workspaceResolver{overlays: overlaysByPath, metaPaths: make(map[string]bool), reads: make(map[string][]byte), aliases: make(map[string]string)}
	processed := 0
	total := 0
	report := func() {
		if progress != nil {
			progress(processed, total)
		}
	}
	// Load per-folder meta files and build their ambient type environments.
	for i := range snap.Folders {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		folder := &snap.Folders[i]
		if len(folder.Config.MetaFiles) == 0 {
			continue
		}
		candidates, err := discoverMetaPaths(ctx, *folder, overlaysByPath)
		if err != nil {
			return nil, err
		}
		var owned []string
		for _, p := range candidates {
			if err := checkCtx(); err != nil {
				return nil, err
			}
			if owner, ok := snap.folderForPath(p); ok && owner.URI != folder.URI {
				continue
			}
			owned = append(owned, p)
		}
		sort.Strings(owned)
		var sources []types.MetaSource
		var uris []string
		seen := map[string]bool{}
		for _, p := range owned {
			if err := checkCtx(); err != nil {
				return nil, err
			}
			uri := source.FileURI(p)
			if seen[uri] {
				continue
			}
			data, err := res.ReadFile(p)
			if err != nil {
				continue
			}
			seen[uri] = true
			uris = append(uris, uri)
			sources = append(sources, types.MetaSource{URI: uri, Source: append([]byte(nil), data...)})
		}
		if len(uris) == 0 {
			continue
		}
		if err := checkCtx(); err != nil {
			return nil, err
		}
		env, rawDiags := types.BuildEnvironment(catalog.Default(), sources)
		if err := checkCtx(); err != nil {
			return nil, err
		}
		folder.MetaFiles = uris
		folder.TypeEnv = env
		for i, u := range uris {
			snap.MetaFiles[u] = true
			snap.MetaSources[u] = append([]byte(nil), sources[i].Source...)
			if p, ok := source.URIToPath(u); ok {
				for _, k := range metaPathIdentityKeys(p) {
					res.metaPaths[k] = true
				}
			}
		}
		converted := analysis.ConvertMetaDiagnostics(folder.Config, rawDiags)
		for _, d := range converted {
			if d.URI != "" {
				snap.MetaDiagnostics[d.URI] = append(snap.MetaDiagnostics[d.URI], d)
			}
		}
	}
	for uri := range snap.MetaDiagnostics {
		snap.MetaDiagnostics[uri] = dedupeDiagnostics(snap.MetaDiagnostics[uri])
		sortDiagnostics(snap.MetaDiagnostics[uri])
	}
	// Keep folderByPath copies synchronized with meta environments.
	for i := range snap.folderByPath {
		for _, f := range snap.Folders {
			if f.URI == snap.folderByPath[i].URI {
				snap.folderByPath[i].TypeEnv = f.TypeEnv
				snap.folderByPath[i].MetaFiles = f.MetaFiles
				break
			}
		}
	}

	// Cart discovery from workspace folders; deepest folder owns a file in
	// nested roots, so a parent folder's excludes do not affect child-owned files.
	cartPaths := make(map[string]bool)
	for _, folder := range snap.Folders {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		candidates := make(map[string]bool)
		if err := discoverCarts(ctx, folder, candidates); err != nil {
			return nil, err
		}
		for p := range candidates {
			if err := checkCtx(); err != nil {
				return nil, err
			}
			if owner, ok := snap.folderForPath(p); !ok || owner.URI == folder.URI {
				cartPaths[p] = true
			}
		}
	}
	// Open .p8 text carts always tracked even outside roots/excludes.
	for _, doc := range snap.Documents {
		if doc.Path != "" && strings.HasSuffix(strings.ToLower(doc.Path), ".p8") {
			cartPaths[canonicalFolderPath(doc.Path)] = true
		}
	}
	paths := make([]string, 0, len(cartPaths))
	for p := range cartPaths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	total = len(paths) + len(snap.Documents)
	if progress != nil {
		report()
	}
	for _, p := range paths {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		data, err := res.ReadFile(p)
		if err != nil {
			continue
		}
		cfg := snap.ConfigForPath(p)
		var metaEnv *types.Env
		metaHash := metaScopeHash(FolderState{}, nil)
		if folder, ok := snap.folderForPath(p); ok {
			metaEnv = folder.TypeEnv
			metaHash = metaScopeHash(folder, snap.MetaSources)
		}
		unit := analyzeCached(st.cache, assembly.Root{
			Kind: assembly.RootCart, URI: source.FileURI(p), Path: p, Data: data,
		}, res, cfg, analysis.Options{MetaEnv: metaEnv}, metaHash)
		snap.RootUnits[unit.RootURI] = unit
		processed++
		report()
	}
	cartIncluded := map[string]bool{}
	for _, unit := range snap.RootUnits {
		if unit.Kind != analysis.UnitCart {
			continue
		}
		for _, inc := range unit.IncludedURIs {
			if strings.HasSuffix(strings.ToLower(inc), ".lua") {
				cartIncluded[inc] = true
			}
		}
		for _, inc := range unit.IncludedURIs {
			snap.IncludedParents[inc] = append(snap.IncludedParents[inc], unit)
		}
	}
	for uri := range snap.IncludedParents {
		sort.SliceStable(snap.IncludedParents[uri], func(i, j int) bool {
			return snap.IncludedParents[uri][i].RootURI < snap.IncludedParents[uri][j].RootURI
		})
	}

	// Configured standalone .lua discovery. Cart inclusion wins over standalone
	// association; meta files remain definition-only.
	standaloneCandidates := make(map[string]bool)
	metaPaths := map[string]bool{}
	for metaURI := range snap.MetaFiles {
		if p, ok := source.URIToPath(metaURI); ok {
			metaPaths[canonicalFolderPath(p)] = true
		}
	}
	for _, folder := range snap.Folders {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		discovered, err := discoverStandaloneLuaPaths(ctx, folder, overlaysByPath, metaPaths)
		if err != nil {
			return nil, err
		}
		for _, p := range discovered {
			if err := checkCtx(); err != nil {
				return nil, err
			}
			if owner, ok := snap.folderForPath(p); !ok || owner.URI == folder.URI {
				standaloneCandidates[p] = true
			}
		}
	}
	standalonePaths := make([]string, 0, len(standaloneCandidates))
	for p := range standaloneCandidates {
		standalonePaths = append(standalonePaths, p)
	}
	sort.Strings(standalonePaths)
	for _, p := range standalonePaths {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		uri := source.FileURI(p)
		if snap.MetaFiles[uri] || cartIncluded[uri] {
			continue
		}
		data, err := res.ReadFile(p)
		if err != nil {
			continue
		}
		cfg := snap.ConfigForPath(p)
		metaHash := metaScopeHash(FolderState{}, nil)
		var metaEnv *types.Env
		if folder, ok := snap.folderForPath(p); ok {
			metaEnv = folder.TypeEnv
			metaHash = metaScopeHash(folder, snap.MetaSources)
		}
		unit := analyzeCached(st.cache, assembly.Root{
			Kind: assembly.RootStandalone, URI: uri, Path: p, Data: data,
		}, res, cfg, analysis.Options{MetaEnv: metaEnv}, metaHash)
		snap.RootUnits[uri] = unit
		processed++
		if processed > total {
			total = processed
		}
		report()
		for _, inc := range unit.IncludedURIs {
			snap.IncludedParents[inc] = append(snap.IncludedParents[inc], unit)
		}
	}

	// Open documents: binary unsupported, standalone .lua opt-in, inert others.
	docURIs := make([]string, 0, len(snap.Documents))
	for uri := range snap.Documents {
		docURIs = append(docURIs, uri)
	}
	sort.Strings(docURIs)
	for _, uri := range docURIs {
		if err := checkCtx(); err != nil {
			return nil, err
		}
		doc := snap.Documents[uri]
		lower := strings.ToLower(doc.Path)
		switch {
		case strings.HasSuffix(lower, ".p8.png") || strings.HasSuffix(lower, ".p8.rom"):
			if _, exists := snap.RootUnits[uri]; !exists {
				snap.RootUnits[uri] = analysis.UnsupportedUnit(uri, doc.Path)
			}
		case strings.HasSuffix(lower, ".p8"):
			// Already analyzed as cart root above (open overlay used).
		case strings.HasSuffix(lower, ".lua"):
			if snap.MetaFiles[uri] {
				continue
			}
			if cartIncluded[uri] {
				// Cart context wins; no standalone budget unit.
				continue
			}
			if _, exists := snap.RootUnits[uri]; exists {
				continue
			}
			folder, ok := snap.folderForPath(doc.Path)
			cfg := snap.global
			rel := ""
			if ok {
				cfg = folder.Config
				if r, err := filepath.Rel(folder.Path, doc.Path); err == nil {
					rel = filepath.ToSlash(r)
				}
			}
			enabled := doc.LanguageID == "pico8-lua"
			if !enabled && ok && rel != "" {
				enabled = openStandaloneLuaGlobEligible(cfg, rel, uri, snap.MetaFiles)
			}
			if !enabled {
				continue
			}
			var metaEnv *types.Env
			metaHash := metaScopeHash(FolderState{}, nil)
			if ok {
				if f, ok2 := snap.folderForPath(doc.Path); ok2 {
					metaEnv = f.TypeEnv
					metaHash = metaScopeHash(f, snap.MetaSources)
				}
			}
			unit := analyzeCached(st.cache, assembly.Root{
				Kind: assembly.RootStandalone, URI: uri, Path: doc.Path, Data: doc.Text,
			}, res, cfg, analysis.Options{MetaEnv: metaEnv}, metaHash)
			snap.RootUnits[uri] = unit
			for _, inc := range unit.IncludedURIs {
				snap.IncludedParents[inc] = append(snap.IncludedParents[inc], unit)
			}
		}
	}
	// Sort included parents after standalone additions (already sorted carts,
	// append standalone).
	for uri := range snap.IncludedParents {
		sort.SliceStable(snap.IncludedParents[uri], func(i, j int) bool {
			return snap.IncludedParents[uri][i].RootURI < snap.IncludedParents[uri][j].RootURI
		})
	}

	if err := checkCtx(); err != nil {
		return nil, err
	}
	processed = total
	if progress != nil {
		report()
	}
	if err := checkCtx(); err != nil {
		return nil, err
	}
	// Build the workspace-wide symbol/reference index from immutable unit
	// outputs.
	var unitInputs []index.UnitContext
	rootURIs := make([]string, 0, len(snap.RootUnits))
	for uri := range snap.RootUnits {
		rootURIs = append(rootURIs, uri)
	}
	sort.Strings(rootURIs)
	for _, uri := range rootURIs {
		u := snap.RootUnits[uri]
		folderURI := ""
		if u.Kind != analysis.UnitUnsupported && u.RootPath != "" {
			if folder, ok := snap.folderForPath(u.RootPath); ok {
				folderURI = folder.URI
			}
		}
		unitInputs = append(unitInputs, index.UnitContext{Unit: u, FolderURI: folderURI})
	}
	var metaInputs []index.MetaFile
	metaEnvs := make(map[string]*types.Env, len(snap.Folders))
	folderRoots := make(map[string]string, len(snap.Folders))
	for _, folder := range snap.Folders {
		metaEnvs[folder.URI] = folder.TypeEnv
		folderRoots[folder.URI] = folder.Path
		for _, metaURI := range folder.MetaFiles {
			metaInputs = append(metaInputs, index.MetaFile{
				URI: metaURI, FolderURI: folder.URI,
				Source: append([]byte(nil), snap.MetaSources[metaURI]...),
			})
		}
	}
	snap.Index = index.Build(index.Input{
		Units: unitInputs, MetaFiles: metaInputs,
		MetaEnvs: metaEnvs, FolderRoots: folderRoots,
	})
	if err := checkCtx(); err != nil {
		return nil, err
	}
	if st.cache != nil {
		active := map[string]bool{}
		for uri := range snap.RootUnits {
			active[uri] = true
		}
		for uri := range snap.Documents {
			active[uri] = true
		}
		st.cache.evict(active)
	}
	res.mu.Lock()
	if len(res.aliases) > 0 {
		snap.symlinkAliases = make(map[string]string, len(res.aliases))
		for from, to := range res.aliases {
			snap.symlinkAliases[from] = to
		}
	}
	res.mu.Unlock()
	return snap, nil
}

func dedupeWarnings(in []ConfigWarning) []ConfigWarning {
	seen := map[string]bool{}
	var out []ConfigWarning
	for _, w := range in {
		key := w.URI + "\x00" + w.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, w)
	}
	return out
}

// FolderForPath returns the workspace folder owning path using deepest-root
// ownership.
func (s *Snapshot) FolderForPath(path string) (FolderState, bool) {
	if s == nil {
		return FolderState{}, false
	}
	return s.folderForPath(path)
}

// FolderForURI returns the workspace folder owning uri.
func (s *Snapshot) FolderForURI(uri string) (FolderState, bool) {
	if s == nil {
		return FolderState{}, false
	}
	if p, ok := source.URIToPath(uri); ok {
		return s.folderForPath(p)
	}
	return FolderState{}, false
}

func openStandaloneLuaGlobEligible(cfg config.Config, rel string, uri string, metaFiles map[string]bool) bool {
	if metaFiles[uri] {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "" || relSlash == "." || relSlash == ".." || strings.HasPrefix(relSlash, "../") {
		return false
	}
	parts := strings.Split(relSlash, "/")
	for i := 0; i < len(parts)-1; i++ {
		if strings.HasPrefix(parts[i], ".") {
			return false
		}
		dirRel := strings.Join(parts[:i+1], "/")
		if config.MatchAny(cfg.Workspace.Exclude, dirRel) {
			return false
		}
	}
	if config.MatchAny(cfg.Workspace.Exclude, relSlash) {
		return false
	}
	if config.MatchAny(cfg.MetaFiles, relSlash) {
		return false
	}
	return config.MatchAny(cfg.Files.StandaloneLuaGlobs, relSlash)
}

func discoverStandaloneLuaPaths(ctx context.Context, folder FolderState, overlays map[string]Document, metaPaths map[string]bool) ([]string, error) {
	root := canonicalFolderPath(folder.Path)
	walkRoot := root
	if fi, err := os.Lstat(root); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if eval, err := filepath.EvalSymlinks(root); err == nil {
			walkRoot = eval
		}
	}
	seen := map[string]bool{}
	var paths []string
	addIfMatch := func(p, relSlash string) {
		lower := strings.ToLower(p)
		if !strings.HasSuffix(lower, ".lua") || isBinaryCartPath(p) {
			return
		}
		if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
			return
		}
		if config.MatchAny(folder.Config.MetaFiles, relSlash) {
			return
		}
		cp := canonicalFolderPath(p)
		if metaPaths[cp] {
			return
		}
		if !config.MatchAny(folder.Config.Files.StandaloneLuaGlobs, relSlash) {
			return
		}
		if !seen[cp] {
			seen[cp] = true
			paths = append(paths, cp)
		}
	}
	var walkErr error
	walkErr = filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			walkErr = cerr
			return cerr
		}
		if err != nil {
			return nil
		}
		if p == walkRoot {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(p); err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		addIfMatch(filepath.Join(root, rel), relSlash)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	overlayPaths := make([]string, 0, len(overlays))
	for p := range overlays {
		overlayPaths = append(overlayPaths, p)
	}
	sort.Strings(overlayPaths)
	for _, p := range overlayPaths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		parts := strings.Split(relSlash, "/")
		skip := false
		for i := 0; i < len(parts)-1; i++ {
			if strings.HasPrefix(parts[i], ".") {
				skip = true
				break
			}
			dirRel := strings.Join(parts[:i+1], "/")
			if config.MatchAny(folder.Config.Workspace.Exclude, dirRel) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addIfMatch(p, relSlash)
	}
	sort.Strings(paths)
	return paths, nil
}

func discoverCarts(ctx context.Context, folder FolderState, out map[string]bool) error {
	root := canonicalFolderPath(folder.Path)
	walkRoot := root
	if fi, err := os.Lstat(root); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if eval, err := filepath.EvalSymlinks(root); err == nil {
			walkRoot = eval
		}
	}
	var walkErr error
	walkErr = filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			walkErr = cerr
			return cerr
		}
		if err != nil {
			return nil
		}
		if p == walkRoot {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			// Do not traverse directory symlinks, but do accept symlinks to
			// regular .p8 files (os.Stat follows the link safely).
			fi, err := os.Stat(p)
			if err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		lower := strings.ToLower(d.Name())
		if !strings.HasSuffix(lower, ".p8") || strings.HasSuffix(lower, ".p8.png") || strings.HasSuffix(lower, ".p8.rom") {
			return nil
		}
		if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
			return nil
		}
		out[canonicalFolderPath(filepath.Join(root, rel))] = true
		return nil
	})
	if walkErr != nil {
		return walkErr
	}
	return ctx.Err()
}

func discoverMetaPaths(ctx context.Context, folder FolderState, overlays map[string]Document) ([]string, error) {
	root := canonicalFolderPath(folder.Path)
	walkRoot := root
	if fi, err := os.Lstat(root); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if eval, err := filepath.EvalSymlinks(root); err == nil {
			walkRoot = eval
		}
	}
	seen := map[string]bool{}
	var paths []string
	addIfMatch := func(p, relSlash string) {
		if isBinaryCartPath(p) || strings.HasSuffix(strings.ToLower(p), ".p8") {
			return
		}
		if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
			return
		}
		if !config.MatchAny(folder.Config.MetaFiles, relSlash) {
			return
		}
		cp := canonicalFolderPath(p)
		if !seen[cp] {
			seen[cp] = true
			paths = append(paths, cp)
		}
	}
	var walkErr error
	walkErr = filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			walkErr = cerr
			return cerr
		}
		if err != nil {
			return nil
		}
		if p == walkRoot {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if config.MatchAny(folder.Config.Workspace.Exclude, relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(p); err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		addIfMatch(filepath.Join(root, rel), relSlash)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	// Open-buffer overlays can provide configured meta files that are new or
	// no longer present on disk.
	overlayPaths := make([]string, 0, len(overlays))
	for p := range overlays {
		overlayPaths = append(overlayPaths, p)
	}
	sort.Strings(overlayPaths)
	for _, p := range overlayPaths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		parts := strings.Split(relSlash, "/")
		skipOverlay := false
		for i := 0; i < len(parts); i++ {
			if i < len(parts)-1 {
				if strings.HasPrefix(parts[i], ".") {
					skipOverlay = true
					break
				}
				dirRel := strings.Join(parts[:i+1], "/")
				if config.MatchAny(folder.Config.Workspace.Exclude, dirRel) {
					skipOverlay = true
					break
				}
			}
		}
		if skipOverlay {
			continue
		}
		addIfMatch(p, relSlash)
	}
	sort.Strings(paths)
	return paths, nil
}

func isBinaryCartPath(p string) bool {
	lower := strings.ToLower(p)
	return strings.HasSuffix(lower, ".p8.png") || strings.HasSuffix(lower, ".p8.rom")
}

// discoverMetaFiles retains the previous helper shape for tests/callers that
// need sources and URIs directly.
func discoverMetaFiles(folder FolderState, res *workspaceResolver) ([]types.MetaSource, []string) {
	paths, _ := discoverMetaPaths(context.Background(), folder, res.overlays)
	var sources []types.MetaSource
	var uris []string
	for _, p := range paths {
		uri := source.FileURI(p)
		data, err := res.ReadFile(p)
		if err != nil {
			continue
		}
		uris = append(uris, uri)
		sources = append(sources, types.MetaSource{URI: uri, Source: append([]byte(nil), data...)})
	}
	return sources, uris
}

func (s *Snapshot) folderForPath(path string) (FolderState, bool) {
	if path == "" {
		return FolderState{}, false
	}
	p := canonicalFolderPath(path)
	for _, f := range s.folderByPath {
		rel, err := filepath.Rel(f.Path, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return f, true
	}
	return FolderState{}, false
}

// ConfigForPath returns the effective configuration for a host path.
func (s *Snapshot) ConfigForPath(path string) config.Config {
	if s == nil {
		return config.Default()
	}
	if f, ok := s.folderForPath(path); ok {
		return f.Config
	}
	return s.global
}

// ConfigForURI returns the effective configuration for an origin URI.
func (s *Snapshot) ConfigForURI(uri string) config.Config {
	if s == nil {
		return config.Default()
	}
	if p, ok := source.URIToPath(uri); ok {
		return s.ConfigForPath(p)
	}
	return s.global
}

// OpenDocument returns the open document for a canonical URI.
func (s *Snapshot) OpenDocument(uri string) (Document, bool) {
	if s == nil {
		return Document{}, false
	}
	d, ok := s.Documents[NormalizeURI(uri)]
	return d, ok
}

// OriginText returns the latest origin bytes for a URI (open overlay or
// analyzed source). If not otherwise known, it reads from disk for file URIs.
func (s *Snapshot) OriginText(uri string) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	curi := NormalizeURI(uri)
	if doc, ok := s.Documents[curi]; ok {
		return append([]byte(nil), doc.Text...), true
	}
	if src, ok := s.MetaSources[curi]; ok {
		return append([]byte(nil), src...), true
	}
	// Prefer the exact bytes used to build this snapshot before falling back
	// to disk, so spans and text never come from different snapshots.
	for _, u := range s.RootUnits {
		if data, ok := u.OriginSources[curi]; ok {
			return append([]byte(nil), data...), true
		}
	}
	if p, ok := source.URIToPath(uri); ok {
		if data, err := os.ReadFile(p); err == nil {
			return data, true
		}
	}
	return nil, false
}

// CodeLensUnitsForDocument returns the units that contribute lenses/hovers for
// a document URI: root unit if any, plus parent units for included files.
func (s *Snapshot) UnitsForDocument(uri string) (root *analysis.Unit, parents []*analysis.Unit) {
	if s == nil {
		return nil, nil
	}
	curi := NormalizeURI(uri)
	root = s.RootUnits[curi]
	parents = append(parents, s.IncludedParents[curi]...)
	return root, parents
}

// PublishTargets computes diagnostics publication targets for all carts and
// open documents, merging diagnostics for included files. Results are cached
// per immutable snapshot.
func (s *Snapshot) PublishTargets() []PublishTarget {
	if s == nil {
		return nil
	}
	s.publishOnce.Do(func() {
		s.publishCache = s.computePublishTargets()
	})
	out := make([]PublishTarget, len(s.publishCache))
	copy(out, s.publishCache)
	return out
}

func (s *Snapshot) computePublishTargets() []PublishTarget {
	targets := make(map[string]*PublishTarget)
	rootUnitURIs := make([]string, 0, len(s.RootUnits))
	for uri := range s.RootUnits {
		rootUnitURIs = append(rootUnitURIs, uri)
	}
	sort.Strings(rootUnitURIs)
	for _, uri := range rootUnitURIs {
		unit := s.RootUnits[uri]
		t := &PublishTarget{URI: uri, Diagnostics: unit.DiagnosticsForURI(uri)}
		if doc, ok := s.Documents[uri]; ok {
			t.Version, t.HasVersion = doc.Version, true
		}
		targets[uri] = t
	}
	// Open documents are always targets, even when inert; included files get
	// diagnostics mapped from every parent context (open included .p8 carts
	// also merge their parent diagnostics with their own root diagnostics).
	docURIs := make([]string, 0, len(s.Documents))
	for uri := range s.Documents {
		docURIs = append(docURIs, uri)
	}
	sort.Strings(docURIs)
	for _, uri := range docURIs {
		if _, exists := targets[uri]; exists {
			continue
		}
		doc := s.Documents[uri]
		targets[uri] = &PublishTarget{URI: uri, Version: doc.Version, HasVersion: true}
	}
	// Meta-file diagnostics are published on the meta document even when it
	// is not open so malformed annotations/conflicts are discoverable.
	metaSet := map[string]bool{}
	for uri := range s.MetaDiagnostics {
		metaSet[uri] = true
	}
	for uri := range s.MetaFiles {
		metaSet[uri] = true
	}
	metaURIs := make([]string, 0, len(metaSet))
	for uri := range metaSet {
		metaURIs = append(metaURIs, uri)
	}
	sort.Strings(metaURIs)
	for _, uri := range metaURIs {
		diags := s.MetaDiagnostics[uri]
		t := targets[uri]
		if t == nil {
			if len(diags) == 0 && !s.MetaFiles[uri] {
				continue
			}
			t = &PublishTarget{URI: uri}
			if doc, ok := s.Documents[uri]; ok {
				t.Version, t.HasVersion = doc.Version, true
			}
			targets[uri] = t
		}
		t.Diagnostics = dedupeDiagnostics(append(t.Diagnostics, diags...))
		sortDiagnostics(t.Diagnostics)
	}
	// Included origin documents that are publication targets receive parent
	// diagnostics aggregated across contexts. Closed included .lua files are
	// not published until opened.
	includedURIs := make([]string, 0, len(s.IncludedParents))
	for uri := range s.IncludedParents {
		includedURIs = append(includedURIs, uri)
	}
	sort.Strings(includedURIs)
	for _, uri := range includedURIs {
		t := targets[uri]
		if t == nil {
			continue
		}
		parents := s.IncludedParents[uri]
		agg := aggregateParentDiagnostics(parents, uri)
		t.Diagnostics = dedupeDiagnostics(append(t.Diagnostics, agg...))
		sortDiagnostics(t.Diagnostics)
	}
	out := make([]PublishTarget, 0, len(targets))
	for _, t := range targets {
		out = append(out, *t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].URI < out[j].URI })
	return out
}

func workspaceSeverityRank(s source.Severity) int {
	switch s {
	case source.SeverityError:
		return 4
	case source.SeverityWarning:
		return 3
	case source.SeverityInformation:
		return 2
	case source.SeverityHint:
		return 1
	}
	return 0
}

type parentDiagGroup struct {
	key         string
	diag        analysis.Diagnostic
	severity    source.Severity
	contexts    map[string]*analysis.Unit
	severitySet map[source.Severity]bool
}

func aggregateParentDiagnostics(parents []*analysis.Unit, uri string) []analysis.Diagnostic {
	if len(parents) == 0 {
		return nil
	}
	totalContexts := 0
	seenParent := map[string]bool{}
	for _, p := range parents {
		if p == nil || seenParent[p.RootURI] {
			continue
		}
		seenParent[p.RootURI] = true
		totalContexts++
	}
	groups := map[string]*parentDiagGroup{}
	order := []string{}
	messagesBySpan := map[string]map[string]bool{}
	maxSeverityBySpan := map[string]source.Severity{}
	severitySetBySpan := map[string]map[source.Severity]bool{}
	contextsBySpan := map[string]map[string]*analysis.Unit{}
	for _, p := range parents {
		if p == nil {
			continue
		}
		for _, d := range p.DiagnosticsForURI(uri) {
			key := d.Code + "\x00" + itoa(d.Span.Start) + "\x00" + itoa(d.Span.End) + "\x00" + d.Message
			g := groups[key]
			if g == nil {
				g = &parentDiagGroup{
					key: key, diag: d, severity: d.Severity,
					contexts: map[string]*analysis.Unit{}, severitySet: map[source.Severity]bool{},
				}
				groups[key] = g
				order = append(order, key)
			}
			if d.Severity == "" {
				// keep previous non-empty
			}
			g.contexts[p.RootURI] = p
			g.severitySet[d.Severity] = true
			if workspaceSeverityRank(d.Severity) > workspaceSeverityRank(g.severity) {
				g.severity = d.Severity
			}
			spanKey := d.Code + "\x00" + itoa(d.Span.Start) + "\x00" + itoa(d.Span.End)
			if messagesBySpan[spanKey] == nil {
				messagesBySpan[spanKey] = map[string]bool{}
			}
			messagesBySpan[spanKey][d.Message] = true
			if severitySetBySpan[spanKey] == nil {
				severitySetBySpan[spanKey] = map[source.Severity]bool{}
			}
			severitySetBySpan[spanKey][d.Severity] = true
			if workspaceSeverityRank(d.Severity) > workspaceSeverityRank(maxSeverityBySpan[spanKey]) {
				maxSeverityBySpan[spanKey] = d.Severity
			}
			if contextsBySpan[spanKey] == nil {
				contextsBySpan[spanKey] = map[string]*analysis.Unit{}
			}
			contextsBySpan[spanKey][p.RootURI] = p
		}
	}
	var out []analysis.Diagnostic
	for _, key := range order {
		g := groups[key]
		d := g.diag
		spanKey := d.Code + "\x00" + itoa(d.Span.Start) + "\x00" + itoa(d.Span.End)
		d.Severity = maxSeverityBySpan[spanKey]
		contexts := contextsBySpan[spanKey]
		contextDependent := false
		if d.Code != "syntax-error" && len(contexts) < totalContexts {
			contextDependent = true
		}
		if len(severitySetBySpan[spanKey]) > 1 {
			contextDependent = true
		}
		if len(messagesBySpan[spanKey]) > 1 {
			contextDependent = true
		}
		if strings.HasPrefix(d.Code, "include-") {
			contextDependent = true
		}
		if contextDependent {
			contextURIs := make([]string, 0, len(contexts))
			for cu := range contexts {
				contextURIs = append(contextURIs, cu)
			}
			sort.Strings(contextURIs)
			for _, cu := range contextURIs {
				p := contexts[cu]
				msg := "Checked in '" + p.Name + "'"
				d.Related = append(d.Related, analysis.RelatedInformation{
					URI: cu, Span: p.AnchorSpan, Message: msg,
				})
			}
		}
		out = append(out, d)
	}
	return out
}

func sortDiagnostics(diags []analysis.Diagnostic) {
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if a.URI != b.URI {
			return a.URI < b.URI
		}
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
}

func dedupeDiagnostics(in []analysis.Diagnostic) []analysis.Diagnostic {
	seen := map[string]bool{}
	var out []analysis.Diagnostic
	for _, d := range in {
		key := d.Code + "\x00" + string(d.Severity) + "\x00" + d.URI + "\x00" + d.Message + "\x00" + itoa(d.Span.Start) + ":" + itoa(d.Span.End)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	return out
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
