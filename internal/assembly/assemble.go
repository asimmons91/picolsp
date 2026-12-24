package assembly

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/source"
)

type builder struct {
	root         Root
	resolver     Resolver
	flat         []byte
	segments     []Segment
	contributors []Contributor
	contribIndex map[string]int
	diagnostics  []OriginDiagnostic
	sources      map[string][]byte
	suppressed   []source.Span
	includes     []IncludeInfo
	rootDir      string
}

// Assemble builds the flat program, source map, contributor attribution, and
// include diagnostics for a cart or standalone .lua root.
func Assemble(root Root, resolver Resolver) *Assembled {
	if resolver == nil {
		resolver = OSResolver{}
	}
	b := &builder{
		root: root, resolver: resolver,
		contribIndex: make(map[string]int),
		sources:      make(map[string][]byte),
	}
	if len(root.Data) > 0 {
		b.sources[root.URI] = append([]byte(nil), root.Data...)
	} else {
		b.sources[root.URI] = []byte{}
	}
	if root.Path != "" {
		b.rootDir = filepath.Dir(root.Path)
	}
	if root.Kind == RootCart {
		b.assembleCart()
	} else {
		b.assembleStandalone()
	}
	// Populate each contributor's flat spans (merged contiguous segments).
	contribSpans := make([][]source.Span, len(b.contributors))
	indexByKey := make(map[string]int, len(b.contributors))
	for i, c := range b.contributors {
		indexByKey[string(c.Key)] = i
	}
	for _, seg := range b.segments {
		i, ok := indexByKey[string(seg.Contributor)]
		if !ok {
			continue
		}
		spans := contribSpans[i]
		if len(spans) > 0 && spans[len(spans)-1].End == seg.FlatStart {
			spans[len(spans)-1].End = seg.FlatEnd
		} else {
			spans = append(spans, source.Span{Start: seg.FlatStart, End: seg.FlatEnd})
		}
		contribSpans[i] = spans
	}
	for i := range b.contributors {
		b.contributors[i].Spans = contribSpans[i]
	}
	m := &SourceMap{Segments: append([]Segment(nil), b.segments...), FlatLen: len(b.flat)}
	return &Assembled{
		Text: append([]byte(nil), b.flat...), Map: m,
		Contributors:          append([]Contributor(nil), b.contributors...),
		Diagnostics:           append([]OriginDiagnostic(nil), b.diagnostics...),
		Includes:              append([]IncludeInfo(nil), b.includes...),
		Sources:               b.sources,
		SuppressedSyntaxSpans: append([]source.Span(nil), b.suppressed...),
	}
}

func (b *builder) addContributor(c Contributor) ContributorKey {
	if idx, ok := b.contribIndex[string(c.Key)]; ok {
		// Keep first anchor/order; ensure label/path present.
		if b.contributors[idx].Label == "" {
			b.contributors[idx].Label = c.Label
		}
		b.contributors[idx].Occurrences++
		return c.Key
	}
	c.Occurrences = 1
	b.contribIndex[string(c.Key)] = len(b.contributors)
	b.contributors = append(b.contributors, c)
	return c.Key
}

func (b *builder) addDiagnostic(code string, severity source.Severity, uri string, span source.Span, format string, args ...any) {
	b.diagnostics = append(b.diagnostics, OriginDiagnostic{
		Code: code, Severity: severity, Message: fmt.Sprintf(format, args...), URI: uri, Span: span,
	})
}

func (b *builder) appendSynthetic(n int, key ContributorKey) {
	if n <= 0 {
		return
	}
	start := len(b.flat)
	b.flat = append(b.flat, make([]byte, n)...)
	for i := 0; i < n; i++ {
		b.flat[start+i] = '\n'
	}
	b.segments = append(b.segments, Segment{
		FlatStart: start, FlatEnd: len(b.flat), Kind: SegmentSynthetic, Contributor: key,
	})
}

func (b *builder) appendMapped(data []byte, origins []int, kind SegmentKind, uri string, key ContributorKey) {
	for i := 0; i < len(data); {
		if origins[i] < 0 {
			j := i + 1
			for j < len(data) && origins[j] < 0 {
				j++
			}
			start := len(b.flat)
			b.flat = append(b.flat, data[i:j]...)
			b.segments = append(b.segments, Segment{
				FlatStart: start, FlatEnd: len(b.flat), Kind: SegmentSynthetic, Contributor: key,
			})
			i = j
			continue
		}
		j := i + 1
		for j < len(data) && origins[j] >= 0 && origins[j] == origins[j-1]+1 {
			j++
		}
		start := len(b.flat)
		b.flat = append(b.flat, data[i:j]...)
		b.segments = append(b.segments, Segment{
			FlatStart: start, FlatEnd: len(b.flat), Kind: kind,
			OriginURI: uri, OriginStart: origins[i], OriginEnd: origins[j-1] + 1,
			Contributor: key,
		})
		i = j
	}
}

func (b *builder) assembleStandalone() {
	nt := normalizeChunks([]rawChunk{{data: b.root.Data, base: 0}}, true, true, false)
	label := filepath.Base(b.root.Path)
	if label == "" || label == "." {
		label = b.root.URI
	}
	key := b.addContributor(Contributor{
		Key: ContributorKey(b.root.URI), Kind: "file", URI: b.root.URI, Path: b.root.Path,
		Tab: -1, Label: label, AnchorURI: b.root.URI, AnchorSpan: firstLineContentSpan(b.root.Data),
	})
	b.assembleRootText(nt, b.root.URI, key, nil, nil)
}

func firstLineContentSpan(src []byte) source.Span {
	end := 0
	for end < len(src) && src[end] != '\n' && src[end] != '\r' {
		end++
	}
	return source.Span{Start: 0, End: end}
}

func (b *builder) assembleCart() {
	model := cart.Parse(b.root.Data)
	if !model.HasLua() {
		return
	}
	var chunks []rawChunk
	for _, r := range model.CodeRegions {
		chunks = append(chunks, rawChunk{data: r.PayloadSpan.Slice(b.root.Data), base: r.PayloadSpan.Start})
	}
	nt := normalizeChunks(chunks, true, true, false)
	// Register root tab contributors.
	tabKeys := make([]ContributorKey, len(model.Tabs))
	for _, tab := range model.Tabs {
		key := b.addContributor(Contributor{
			Key:  ContributorKey(fmt.Sprintf("%s#tab:%d", b.root.URI, tab.Ordinal)),
			Kind: "cart-tab", URI: b.root.URI, Path: b.root.Path, Tab: tab.Ordinal,
			Label: tab.Label(), AnchorURI: b.root.URI, AnchorSpan: tab.AnchorSpan,
		})
		if tab.Ordinal >= 0 && tab.Ordinal < len(tabKeys) {
			tabKeys[tab.Ordinal] = key
		}
	}
	if len(tabKeys) == 0 {
		// Defensive: model.Tabs is non-empty when HasLua, but keep fallback.
		key := b.addContributor(Contributor{
			Key: ContributorKey(fmt.Sprintf("%s#tab:0", b.root.URI)), Kind: "cart-tab",
			URI: b.root.URI, Path: b.root.Path, Tab: 0, Label: "Tab 1",
			AnchorURI: b.root.URI, AnchorSpan: model.CodeRegions[0].DelimiterSpan,
		})
		tabKeys = append(tabKeys, key)
	}
	tabForNorm := make([]int, len(nt.data))
	last := 0
	for i, org := range nt.origins {
		if org >= 0 {
			if t, ok := cartTabForOrigin(model, org); ok {
				last = t
			}
		}
		tabForNorm[i] = last
	}
	// Fill leading synthetic bytes with first mapped tab if needed.
	firstMapped := 0
	for i := range nt.data {
		if nt.origins[i] >= 0 {
			if t, ok := cartTabForOrigin(model, nt.origins[i]); ok {
				firstMapped = t
			}
			break
		}
	}
	for i := range tabForNorm {
		if nt.origins[i] < 0 && i < firstMappedIndex(nt.origins) {
			tabForNorm[i] = firstMapped
		}
	}
	keyForTab := func(t int) ContributorKey {
		if t >= 0 && t < len(tabKeys) && tabKeys[t] != "" {
			return tabKeys[t]
		}
		return tabKeys[0]
	}
	b.assembleRootText(nt, b.root.URI, "", keyForTab, tabForNorm)
}

func firstMappedIndex(origins []int) int {
	for i, o := range origins {
		if o >= 0 {
			return i
		}
	}
	return len(origins)
}

func cartTabForOrigin(model *cart.Cart, rawOff int) (int, bool) {
	base := 0
	for _, r := range model.CodeRegions {
		n := r.PayloadSpan.Len()
		if rawOff >= r.PayloadSpan.Start && rawOff < r.PayloadSpan.End {
			combined := base + (rawOff - r.PayloadSpan.Start)
			for _, tab := range model.Tabs {
				if combined >= tab.CodeSpan.Start && combined < tab.CodeSpan.End {
					return tab.Ordinal, true
				}
			}
			// At end of tab range, prefer the last tab boundary.
			for i := len(model.Tabs) - 1; i >= 0; i-- {
				if combined >= model.Tabs[i].CodeSpan.Start {
					return model.Tabs[i].Ordinal, true
				}
			}
		}
		base += n
	}
	return 0, false
}

// assembleRootText scans root directives and copies/replaces lines. For
// standalone roots keyOverride is non-empty and tabForNorm is nil. For carts,
// keyOverride is empty and tabForNorm selects root tab contributors per byte.
func (b *builder) assembleRootText(nt normText, originURI string, keyOverride ContributorKey, keyForTab func(int) ContributorKey, tabForNorm []int) {
	rootKeyAt := func(index int) ContributorKey {
		if keyOverride != "" {
			return keyOverride
		}
		if tabForNorm != nil && index >= 0 && index < len(tabForNorm) {
			return keyForTab(tabForNorm[index])
		}
		if keyForTab != nil {
			return keyForTab(0)
		}
		return keyOverride
	}
	appendRootRange := func(start, end int) {
		for i := start; i < end; {
			key := rootKeyAt(i)
			if nt.origins[i] < 0 {
				j := i + 1
				for j < end && nt.origins[j] < 0 && rootKeyAt(j) == key {
					j++
				}
				flatStart := len(b.flat)
				b.flat = append(b.flat, nt.data[i:j]...)
				b.segments = append(b.segments, Segment{
					FlatStart: flatStart, FlatEnd: len(b.flat), Kind: SegmentSynthetic, Contributor: key,
				})
				i = j
				continue
			}
			j := i + 1
			for j < end && nt.origins[j] >= 0 && nt.origins[j] == nt.origins[j-1]+1 && rootKeyAt(j) == key {
				j++
			}
			flatStart := len(b.flat)
			b.flat = append(b.flat, nt.data[i:j]...)
			b.segments = append(b.segments, Segment{
				FlatStart: flatStart, FlatEnd: len(b.flat), Kind: SegmentRootCode,
				OriginURI: originURI, OriginStart: nt.origins[i], OriginEnd: nt.origins[j-1] + 1,
				Contributor: key,
			})
			i = j
		}
	}
	sites := scanDirectiveSites(nt.data)
	cursor := 0
	for _, site := range sites {
		appendRootRange(cursor, site.LineStart)
		lineSpan := originSpanForNormRange(nt.origins, site.LineStart, site.ContentEnd)
		filenameSpan := originSpanForNormRange(nt.origins, site.FilenameStart, site.FilenameEnd)
		key := rootKeyAt(site.LineStart)
		b.processDirective(site, lineSpan, filenameSpan, key)
		cursor = site.LineEnd
	}
	appendRootRange(cursor, len(nt.data))
}

func originSpanForNormRange(origins []int, start, end int) source.Span {
	if start < 0 {
		start = 0
	}
	if end > len(origins) {
		end = len(origins)
	}
	min, max := -1, -1
	for i := start; i < end; i++ {
		o := origins[i]
		if o < 0 {
			continue
		}
		if min < 0 || o < min {
			min = o
		}
		if o+1 > max {
			max = o + 1
		}
	}
	if min < 0 {
		if start < len(origins) && origins[start] >= 0 {
			return source.Span{Start: origins[start], End: origins[start]}
		}
		return source.Span{}
	}
	return source.Span{Start: min, End: max}
}

type includeTarget struct {
	path        string
	displayName string
	isP8        bool
	hasTab      bool
	tabSuffix   string
	unsupported bool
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

func parseIncludeTarget(filename string) includeTarget {
	t := includeTarget{displayName: filename}
	// ASCII-only lowering preserves string length and byte indexes even when
	// the filename contains non-ASCII Unicode letters.
	lower := asciiLower(filename)
	if strings.HasSuffix(lower, ".p8") {
		t.path = filename
		t.isP8 = true
	} else if idx := strings.LastIndex(lower, ".p8:"); idx >= 0 {
		suffix := filename[idx+4:]
		if !strings.ContainsAny(suffix, "/\\") {
			t.path = filename[:idx+3]
			t.isP8 = true
			t.hasTab = true
			t.tabSuffix = suffix
		} else {
			t.path = filename
		}
	} else {
		t.path = filename
	}
	tl := asciiLower(t.path)
	if strings.HasSuffix(tl, ".p8.png") || strings.HasSuffix(tl, ".p8.rom") {
		t.unsupported = true
	}
	return t
}

func (b *builder) processDirective(site DirectiveSite, lineSpan, filenameSpan source.Span, rootKey ContributorKey) {
	target := parseIncludeTarget(site.Filename)
	failedReplacement := func(p8Style bool) {
		if !p8Style {
			b.appendSynthetic(3, rootKey)
		}
	}
	if target.unsupported {
		b.addDiagnostic("include-unsupported", source.SeverityError, b.root.URI, lineSpan,
			"Unsupported include target '%s': only text files and .p8 cartridge tabs are supported", site.Filename)
		failedReplacement(target.isP8 || strings.HasSuffix(strings.ToLower(target.path), ".p8.png") || strings.HasSuffix(strings.ToLower(target.path), ".p8.rom"))
		return
	}
	if b.rootDir == "" || b.root.Path == "" {
		b.addDiagnostic("include-not-found", source.SeverityError, b.root.URI, lineSpan,
			"Could not include '%s': relative include resolution requires a file path", site.Filename)
		failedReplacement(target.isP8)
		return
	}
	targetPath := filepath.Clean(filepath.Join(b.rootDir, filepath.FromSlash(target.path)))
	if checker, ok := b.resolver.(MetaPathChecker); ok && checker.IsMetaPath(targetPath) {
		b.addDiagnostic("include-unsupported", source.SeverityError, b.root.URI, lineSpan,
			"Unsupported include target '%s': meta files are not cart code", site.Filename)
		failedReplacement(target.isP8 || strings.HasSuffix(strings.ToLower(target.path), ".p8.png") || strings.HasSuffix(strings.ToLower(target.path), ".p8.rom"))
		return
	}
	if fi, err := b.resolver.Stat(targetPath); err != nil {
		b.addDiagnostic("include-not-found", source.SeverityError, b.root.URI, lineSpan,
			"Could not include '%s': file not found or unreadable", site.Filename)
		failedReplacement(target.isP8)
		return
	} else if fi.IsDir {
		b.addDiagnostic("include-unsupported", source.SeverityError, b.root.URI, lineSpan,
			"Unsupported include target '%s': directory", site.Filename)
		failedReplacement(target.isP8)
		return
	} else if !fi.IsRegular {
		b.addDiagnostic("include-not-found", source.SeverityError, b.root.URI, lineSpan,
			"Could not include '%s': not a regular file", site.Filename)
		failedReplacement(target.isP8)
		return
	}
	data, err := b.resolver.ReadFile(targetPath)
	if err != nil {
		b.addDiagnostic("include-not-found", source.SeverityError, b.root.URI, lineSpan,
			"Could not include '%s': file not found or unreadable", site.Filename)
		failedReplacement(target.isP8)
		return
	}
	uri := b.resolver.URI(targetPath)
	if uri == "" {
		uri = source.FileURI(targetPath)
	}
	label := filepath.Base(targetPath)
	if b.rootDir != "" {
		if rel, err := filepath.Rel(b.rootDir, targetPath); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			label = filepath.ToSlash(rel)
		} else {
			label = filepath.ToSlash(filepath.Clean(filepath.FromSlash(target.path)))
		}
	}
	if target.isP8 {
		ok, targetSpan, hasTarget := b.includeP8(site, lineSpan, target, targetPath, uri, label, data)
		if ok {
			// Retain the source only after the include actually expands.
			b.sources[uri] = append([]byte(nil), data...)
			b.includes = append(b.includes, IncludeInfo{
				DirectiveSpan: lineSpan, FilenameSpan: filenameSpan,
				TargetURI: uri, TargetSpan: targetSpan, HasTarget: hasTarget,
			})
		}
		return
	}
	b.sources[uri] = append([]byte(nil), data...)
	b.includes = append(b.includes, IncludeInfo{
		DirectiveSpan: lineSpan, FilenameSpan: filenameSpan,
		TargetURI: uri, TargetSpan: source.Span{}, HasTarget: true,
	})
	b.includePlain(site, lineSpan, targetPath, uri, label, data)
}

func (b *builder) includePlain(site DirectiveSite, lineSpan source.Span, targetPath, uri, label string, data []byte) {
	nt := normalizeChunks([]rawChunk{{data: data, base: 0}}, true, false, false)
	key := b.addContributor(Contributor{
		Key: ContributorKey(uri), Kind: "file", URI: uri, Path: targetPath, Tab: -1,
		Label: label, AnchorURI: uri, AnchorSpan: source.Span{},
	})
	// Prefix synthetic newline is attributed to the included file.
	b.appendSynthetic(1, key)
	contentFlatStart := len(b.flat)
	// Nested directives are diagnosed and left verbatim.
	sites := scanDirectiveSites(nt.data)
	for _, ns := range sites {
		sp := originSpanForNormRange(nt.origins, ns.LineStart, ns.ContentEnd)
		b.addDiagnostic("include-nested", source.SeverityError, uri, sp,
			"Nested #include '%s' is not expanded", ns.Filename)
		b.suppressed = append(b.suppressed, source.Span{
			Start: contentFlatStart + ns.LineStart,
			End:   contentFlatStart + ns.ContentEnd,
		})
	}
	b.appendMapped(nt.data, nt.origins, SegmentIncludedCode, uri, key)
	b.appendSynthetic(2, key)
}

func (b *builder) includeP8(site DirectiveSite, lineSpan source.Span, target includeTarget, targetPath, uri, label string, data []byte) (bool, source.Span, bool) {
	model := cart.Parse(data)
	var chunks []rawChunk
	for _, r := range model.CodeRegions {
		chunks = append(chunks, rawChunk{data: r.PayloadSpan.Slice(data), base: r.PayloadSpan.Start})
	}
	nt := normalizeChunks(chunks, true, false, true)
	lines := splitNormLines(nt.data)
	markerSet := recognizedMarkers(nt.data, lines)
	var markers []int
	for i := range lines {
		if markerSet[i] {
			markers = append(markers, i)
		}
	}
	tabCount := len(markers) + 1
	if len(nt.data) == 0 {
		if model.HasLua() {
			tabCount = 1
		} else {
			tabCount = 0
		}
	}
	type selection struct {
		data    []byte
		origins []int
		tab     int
		valid   bool
	}
	var sel selection
	if target.hasTab {
		suffix := target.tabSuffix
		if suffix == "" {
			sel.valid = false
		} else {
			ok := true
			for i := 0; i < len(suffix); i++ {
				if suffix[i] < '0' || suffix[i] > '9' {
					ok = false
					break
				}
			}
			if !ok {
				sel.valid = false
			} else {
				idx, err := strconv.Atoi(suffix)
				if err != nil || idx < 0 || idx >= tabCount {
					sel.valid = false
				} else {
					var start, end int
					if len(markers) == 0 {
						start, end = 0, len(nt.data)
					} else if idx == 0 {
						start, end = 0, lines[markers[0]].start
					} else {
						start = lines[markers[idx-1]].end
						if idx < len(markers) {
							end = lines[markers[idx]].start
						} else {
							end = len(nt.data)
						}
					}
					sel = selection{data: nt.data[start:end], origins: nt.origins[start:end], tab: idx, valid: true}
				}
			}
		}
		if !sel.valid {
			b.addDiagnostic("include-invalid-tab", source.SeverityError, b.root.URI, lineSpan,
				"Invalid tab index '%s' for include '%s'", target.tabSuffix, site.Filename)
			// Failed .p8 include removes the directive line without synthetic wrappers.
			return false, source.Span{}, false
		}
	} else {
		// All tabs mode: strip marker lines and the newline immediately before
		// each marker line.
		var outData []byte
		var outOrig []int
		for i, ln := range lines {
			if markerSet[i] {
				if len(outData) > 0 && outData[len(outData)-1] == '\n' {
					outData = outData[:len(outData)-1]
					outOrig = outOrig[:len(outOrig)-1]
				}
				continue
			}
			outData = append(outData, nt.data[ln.start:ln.end]...)
			outOrig = append(outOrig, nt.origins[ln.start:ln.end]...)
		}
		sel = selection{data: outData, origins: outOrig, tab: -1, valid: true}
	}
	// Contributor anchor: selected tab start or first __lua__ delimiter line.
	anchor := source.Span{}
	anchorURI := uri
	hasTarget := false
	if model.HasLua() {
		hasTarget = true
		if sel.tab >= 0 && sel.tab < len(model.Tabs) {
			anchor = model.Tabs[sel.tab].AnchorSpan
		} else if len(model.Tabs) > 0 {
			anchor = model.Tabs[0].AnchorSpan
		} else {
			anchor = model.CodeRegions[0].DelimiterSpan
		}
	}
	key := b.addContributor(Contributor{
		Key: ContributorKey(uri), Kind: "file", URI: uri, Path: targetPath, Tab: -1,
		Label: label, AnchorURI: anchorURI, AnchorSpan: anchor,
	})
	contentFlatStart := len(b.flat)
	if !target.hasTab {
		// All-tabs flattening removes/joins marker lines, so scan the original
		// normalized target content before marker removal to detect nested
		// directives at their real line starts and avoid corrupted filenames.
		for _, ns := range scanDirectiveSites(nt.data) {
			sp := originSpanForNormRange(nt.origins, ns.LineStart, ns.ContentEnd)
			b.addDiagnostic("include-nested", source.SeverityError, uri, sp,
				"Nested #include '%s' is not expanded", ns.Filename)
			flatStart, flatEnd := -1, -1
			for idx, origin := range sel.origins {
				if origin >= sp.Start && origin < sp.End {
					if flatStart < 0 {
						flatStart = idx
					}
					flatEnd = idx + 1
				}
			}
			if flatStart >= 0 {
				b.suppressed = append(b.suppressed, source.Span{
					Start: contentFlatStart + flatStart,
					End:   contentFlatStart + flatEnd,
				})
			}
		}
	} else {
		for _, ns := range scanDirectiveSites(sel.data) {
			sp := originSpanForNormRange(sel.origins, ns.LineStart, ns.ContentEnd)
			b.addDiagnostic("include-nested", source.SeverityError, uri, sp,
				"Nested #include '%s' is not expanded", ns.Filename)
			b.suppressed = append(b.suppressed, source.Span{
				Start: contentFlatStart + ns.LineStart,
				End:   contentFlatStart + ns.ContentEnd,
			})
		}
	}
	b.appendMapped(sel.data, sel.origins, SegmentIncludedCode, uri, key)
	return true, anchor, hasTarget
}
