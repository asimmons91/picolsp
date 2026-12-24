// Package lint implements the PICO-8-aware linter. It operates on
// the assembled flat program using the shared lexer/parser/type/catalog/
// counting infrastructure and returns origin-mapped diagnostics and verified
// quick fixes.
package lint

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// RuleMeta describes one lint rule's static metadata.
type RuleMeta struct {
	Code        string
	Category    string
	Preset      string // recommended or strict
	Severity    string // default lint severity: warning or hint
	Fixable     bool
	AutoFixable bool
	TokenSaving bool
}

// Rules is the complete lint rule catalog in deterministic order.
var Rules = []RuleMeta{
	{Code: "almost-swapped", Category: "correctness", Preset: "recommended", Severity: "warning", Fixable: true, AutoFixable: true},
	{Code: "duplicate-keys", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "constant-table-comparison", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "if-same-then-else", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "ifs-same-cond", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "type-check-inside-call", Category: "correctness", Preset: "recommended", Severity: "warning", Fixable: true, AutoFixable: true},
	{Code: "suspicious-reverse-loop", Category: "correctness", Preset: "recommended", Severity: "warning", Fixable: true, AutoFixable: true},
	{Code: "unbalanced-assignments", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "unreachable-code", Category: "unused", Preset: "recommended", Severity: "warning"},
	{Code: "same-scope-redeclaration", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "and-or-fallback", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "empty-if", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "empty-loop", Category: "correctness", Preset: "recommended", Severity: "warning"},
	{Code: "conflicting-callbacks", Category: "pico8", Preset: "recommended", Severity: "warning"},
	{Code: "non-global-callback", Category: "pico8", Preset: "recommended", Severity: "warning"},
	{Code: "must-use-call", Category: "pico8", Preset: "recommended", Severity: "warning"},
	{Code: "unused-local", Category: "unused", Preset: "recommended", Severity: "hint", Fixable: true},
	{Code: "unused-parameter", Category: "unused", Preset: "recommended", Severity: "hint", Fixable: true},
	{Code: "shadowed-local", Category: "unused", Preset: "recommended", Severity: "hint"},
	{Code: "compound-assignment", Category: "tokens", Preset: "recommended", Severity: "hint", Fixable: true, AutoFixable: true, TokenSaving: true},
	{Code: "list-append-idiom", Category: "tokens", Preset: "recommended", Severity: "hint", Fixable: true, AutoFixable: true, TokenSaving: true},
	{Code: "print-shorthand", Category: "tokens", Preset: "recommended", Severity: "hint", Fixable: true, AutoFixable: true, TokenSaving: true},
	{Code: "unfolded-sign-literal", Category: "tokens", Preset: "recommended", Severity: "hint", Fixable: true, AutoFixable: true, TokenSaving: true},
	{Code: "call-sugar-parens", Category: "tokens", Preset: "recommended", Severity: "hint", Fixable: true, AutoFixable: true, TokenSaving: true},

	{Code: "unscoped-global-write", Category: "correctness", Preset: "strict", Severity: "warning"},
	{Code: "misspelled-global", Category: "correctness", Preset: "strict", Severity: "hint"},
	{Code: "shadowed-builtin", Category: "pico8", Preset: "strict", Severity: "hint"},
	{Code: "callback-typo", Category: "pico8", Preset: "strict", Severity: "hint"},
	{Code: "self-comparison", Category: "correctness", Preset: "strict", Severity: "hint"},
	{Code: "constant-condition", Category: "correctness", Preset: "strict", Severity: "hint"},
	{Code: "cyclomatic-complexity", Category: "complexity", Preset: "strict", Severity: "hint"},
	{Code: "parenthese-conditions", Category: "style", Preset: "strict", Severity: "hint"},
	{Code: "multiple-statements", Category: "style", Preset: "strict", Severity: "hint"},
	{Code: "mixed-table", Category: "style", Preset: "strict", Severity: "hint"},
	{Code: "unnecessary-string-escape", Category: "style", Preset: "strict", Severity: "hint"},
}

var ruleByCode = func() map[string]RuleMeta {
	m := make(map[string]RuleMeta, len(Rules))
	for _, r := range Rules {
		m[r.Code] = r
	}
	return m
}()

// RuleMetaFor returns metadata for a known lint code.
func RuleMetaFor(code string) (RuleMeta, bool) {
	m, ok := ruleByCode[code]
	return m, ok
}

// IsLintCode reports whether code is a lint diagnostic code.
func IsLintCode(code string) bool {
	_, ok := ruleByCode[code]
	return ok
}

// BindingFact is the lint-facing projection of one resolved symbol binding.
type BindingFact struct {
	ID              int
	Name            string
	Kind            string
	BaseKind        string
	NameSpan        source.Span
	FullSpan        source.Span
	ScopeID         int
	ParentScopeID   int
	VisibleFrom     int
	IsLocal         bool
	IsGlobal        bool
	IsFunction      bool
	IsMethod        bool
	IsParameter     bool
	IsLoopVariable  bool
	IsType          bool
	IsMember        bool
	OwnerID         int
	ImplicitSelf    bool
	Vararg          bool
	Params          []string
	Builtin         bool
	ExplicitGlobal  bool
	AnnotationParam bool
	ParamDocumented bool
}

// RefFact is the lint-facing projection of one resolved reference occurrence.
type RefFact struct {
	BindingID int
	Name      string
	Span      source.Span
	Kind      string
	Read      bool
	Write     bool
	Builtin   string
	InDoc     bool
}

// Facts carries symbol/scope facts projected from analysis.SymbolIndex.
type Facts struct {
	Bindings    []BindingFact
	Refs        []RefFact
	Scopes      map[int]ScopeFact
	MetaGlobals []string
}

// ScopeFact describes one lexical scope.
type ScopeFact struct {
	ID       int
	ParentID int
	Span     source.Span
	Depth    int
}

// Context is the assembled unit input for one lint pass.
type Context struct {
	Tree      *parser.Tree
	Flat      []byte
	Assembled *assembly.Assembled
	Origins   map[string][]byte
	Config    config.Config
	Catalog   *catalog.Catalog
	Types     *types.Result
	Facts     *Facts

	invalidTokenStarts []int
	commentSpans       []source.Span
	refsByBinding      map[int][]int
	refsByStart        map[int][]int
	bindingsByScope    map[int][]int
	scopeChildren      map[int][]ScopeFact
	rootScopeID        int
	metaGlobalSet      map[string]bool
	shadowingGlobals   map[string]bool
	safeCache          map[*parser.Node]bool
}

// Edit is an origin-document byte-span replacement.
type Edit struct {
	URI     string
	Span    source.Span
	NewText string
}

// Fix is a verified quick-fix plan in origin coordinates.
type Fix struct {
	Title       string
	Edits       []Edit
	EditDeltas  []int // per-edit token deltas aligned with Edits
	Preferred   bool
	TokenDelta  int
	AutoFixable bool
}

// Related is origin-mapped related information.
type Related struct {
	URI     string
	Span    source.Span
	Message string
}

// Diagnostic is one finalized lint diagnostic.
type Diagnostic struct {
	Code        string
	Severity    source.Severity
	Message     string
	URI         string
	Span        source.Span
	FlatSpan    source.Span
	HasFlat     bool
	Related     []Related
	Fix         *Fix
	TokenDelta  int
	HasDelta    bool
	AutoFixable bool
	Tags        []string
}

// Result is the output of one lint pass.
type Result struct {
	Diagnostics []Diagnostic
	FixAll      map[string]*Fix
}

type rawRelated struct {
	span    source.Span
	message string
}

type flatEdit struct {
	span    source.Span
	newText string
}

type rawFix struct {
	action    string
	edits     []flatEdit
	preferred bool
}

type rawDiag struct {
	code        string
	message     string
	span        source.Span
	related     []rawRelated
	fix         *rawFix
	tokenSaving bool
}

const (
	TagUnnecessary = "unnecessary"
	TagDeprecated  = "deprecated"
)

// Analyze runs all enabled lint rules and finalizes origin mapping,
// suppression, severity, and quick-fix verification.
func Analyze(ctx *Context) Result {
	res := Result{FixAll: map[string]*Fix{}}
	if ctx == nil || ctx.Tree == nil || ctx.Tree.Root == nil {
		return res
	}
	if ctx.Flat == nil {
		ctx.Flat = ctx.Tree.Source
	}
	if ctx.Catalog == nil {
		ctx.Catalog = catalog.Default()
	}
	initCaches(ctx)
	originKey := func(flat int) string {
		if ctx.Assembled == nil || ctx.Assembled.Map == nil {
			return ""
		}
		uri, _, ok := ctx.Assembled.Map.MapSpan(source.Span{Start: flat, End: flat})
		if !ok {
			return ""
		}
		return uri
	}
	var suppress *types.SuppressionIndex
	if ctx.Types != nil {
		suppress = types.NewSuppressionIndexWithOrigin(ctx.Flat, ctx.Types.Directives, originKey)
	}
	origTokens := counting.CountTokens(ctx.Tree.Tokens).Total
	origChars := counting.CountChars(ctx.Flat)

	var raws []rawDiag
	for code, fn := range ruleRunners {
		if _, ok := effectiveSeverity(ctx.Config, code); !ok {
			continue
		}
		raws = append(raws, fn(ctx)...)
	}
	sort.SliceStable(raws, func(i, j int) bool {
		if raws[i].span.Start != raws[j].span.Start {
			return raws[i].span.Start < raws[j].span.Start
		}
		if raws[i].span.End != raws[j].span.End {
			return raws[i].span.End < raws[j].span.End
		}
		if raws[i].code != raws[j].code {
			return raws[i].code < raws[j].code
		}
		return raws[i].message < raws[j].message
	})
	var allRaw []fixAllItem
	for _, rd := range raws {
		if suppress != nil && suppress.Suppressed(rd.code, rd.span.Start) {
			continue
		}
		sev, ok := effectiveSeverity(ctx.Config, rd.code)
		if !ok {
			continue
		}
		meta := ruleByCode[rd.code]
		rd.tokenSaving = meta.TokenSaving
		uri, originSpan, ok := ctx.mapSpan(rd.span)
		if !ok || uri == "" {
			continue
		}
		out := Diagnostic{
			Code: rd.code, Severity: sev, Message: rd.message,
			URI: uri, Span: originSpan, FlatSpan: rd.span, HasFlat: true,
			AutoFixable: meta.AutoFixable,
		}
		if meta.Preset == "" || (rd.code == "unused-local" || rd.code == "unused-parameter" || rd.code == "unreachable-code") {
			out.Tags = []string{TagUnnecessary}
		}
		for _, rel := range rd.related {
			ruri, rspan, ok := ctx.mapSpan(rel.span)
			if ok && ruri != "" {
				out.Related = append(out.Related, Related{URI: ruri, Span: rspan, Message: rel.message})
			}
		}
		delta := 0
		if rd.fix != nil {
			fix, d, ok := ctx.verifyFix(rd, origTokens, origChars)
			if ok {
				out.Fix = fix
				delta = d
				if meta.TokenSaving {
					out.TokenDelta = d
					out.HasDelta = true
				} else if d != 0 {
					out.TokenDelta = d
					out.HasDelta = true
				}
			}
		}
		if out.Fix != nil && delta != 0 {
			out.Message = appendDelta(rd.message, delta)
		}
		if out.Fix != nil {
			out.Fix.Preferred = rd.fix.preferred
			out.Fix.AutoFixable = meta.AutoFixable
		}
		res.Diagnostics = append(res.Diagnostics, out)
		if out.Fix != nil && meta.AutoFixable {
			allRaw = append(allRaw, fixAllItem{d: rd, uri: uri, origin: originSpan, delta: delta})
		}
	}
	res.FixAll = ctx.combineFixAll(allRaw, origTokens, origChars)
	sort.SliceStable(res.Diagnostics, func(i, j int) bool {
		a, b := res.Diagnostics[i], res.Diagnostics[j]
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
	return res
}

// Suppressed reports whether code at a flat offset is disabled by a
// ---@diagnostic directive.
func (c *Context) Suppressed(code string, flatOffset int) bool {
	if c == nil || c.Types == nil {
		return false
	}
	idx := types.NewSuppressionIndexWithOrigin(c.Flat, c.Types.Directives, func(flat int) string {
		if c.Assembled == nil || c.Assembled.Map == nil {
			return ""
		}
		uri, _, ok := c.Assembled.Map.MapSpan(source.Span{Start: flat, End: flat})
		if !ok {
			return ""
		}
		return uri
	})
	return idx.Suppressed(code, flatOffset)
}

func effectiveSeverity(cfg config.Config, code string) (source.Severity, bool) {
	meta, ok := ruleByCode[code]
	if !ok {
		return "", false
	}
	preset := cfg.Lint.Preset
	if preset == "" {
		preset = "recommended"
	}
	enabled := false
	switch preset {
	case "recommended":
		enabled = meta.Preset == "recommended"
	case "strict":
		enabled = meta.Preset == "recommended" || meta.Preset == "strict"
	}
	name := ""
	if enabled {
		name = meta.Severity
	}
	if ov, ok := cfg.SeverityOverride(code); ok {
		name = ov
	}
	switch name {
	case "error":
		return source.SeverityError, true
	case "warning":
		return source.SeverityWarning, true
	case "information":
		return source.SeverityInformation, true
	case "hint":
		return source.SeverityHint, true
	default:
		return "", false
	}
}

func appendDelta(message string, delta int) string {
	phrase := deltaPhrase(delta)
	if phrase == "" {
		return message
	}
	return message + " (" + phrase + ")"
}

func deltaPhrase(delta int) string {
	switch {
	case delta < 0:
		n := -delta
		if n == 1 {
			return "saves 1 token"
		}
		return "saves " + itoa(n) + " tokens"
	case delta > 0:
		if delta == 1 {
			return "adds 1 token"
		}
		return "adds " + itoa(delta) + " tokens"
	default:
		return ""
	}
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

func (c *Context) mapSpan(flat source.Span) (string, source.Span, bool) {
	if c == nil || c.Assembled == nil || c.Assembled.Map == nil {
		return "", source.Span{}, false
	}
	return c.Assembled.Map.MapSpan(flat)
}

func (c *Context) mapFlatEditExact(ed flatEdit) (Edit, bool) {
	if c == nil || c.Assembled == nil || c.Assembled.Map == nil {
		return Edit{}, false
	}
	if ed.span.Start < 0 || ed.span.End < ed.span.Start || ed.span.End > len(c.Flat) {
		return Edit{}, false
	}
	for si := range c.Assembled.Map.Segments {
		seg := &c.Assembled.Map.Segments[si]
		if seg.Kind == assembly.SegmentSynthetic {
			continue
		}
		if ed.span.Start >= seg.FlatStart && ed.span.End <= seg.FlatEnd {
			uri := seg.OriginURI
			if uri == "" {
				return Edit{}, false
			}
			os := seg.OriginStart + (ed.span.Start - seg.FlatStart)
			oe := seg.OriginStart + (ed.span.End - seg.FlatStart)
			raw := c.Origins[uri]
			// Normalization drops CR bytes before normalized LF bytes (and
			// truncates line tails after NUL). An edit that starts on a
			// normalized newline at a segment boundary must also cover the
			// dropped CR; otherwise applying the origin edit would leave a
			// stray CR before the following content. Reject edits crossing any
			// other dropped-byte gap.
			if ed.span.Start == seg.FlatStart && ed.span.Start < len(c.Flat) && c.Flat[ed.span.Start] == '\n' {
				prevEnd, hasPrev := c.prevMappedOriginEnd(si)
				gapKnown := false
				gapStart := os
				if hasPrev && prevEnd <= os {
					gapKnown = true
					switch {
					case prevEnd == os:
						gapStart = os
					case raw != nil && prevEnd == os-1 && prevEnd >= 0 && prevEnd < len(raw) && raw[prevEnd] == '\r':
						gapStart = prevEnd
					default:
						return Edit{}, false
					}
				} else if raw != nil && os > 0 && os <= len(raw) && raw[os-1] == '\r' {
					gapKnown = true
					gapStart = os - 1
				}
				if raw != nil {
					if os < 0 || os >= len(raw) || raw[os] != '\n' {
						if hasPrev && prevEnd < os {
							return Edit{}, false
						}
					} else if gapKnown {
						if ed.span.Start == ed.span.End {
							os, oe = gapStart, gapStart
						} else {
							os = gapStart
						}
					}
				} else if hasPrev && prevEnd < os {
					return Edit{}, false
				}
			}
			if os < 0 || oe < os {
				return Edit{}, false
			}
			if raw != nil {
				if oe > len(raw) {
					return Edit{}, false
				}
				// A flat edit spanning a newline must map to an origin slice
				// that also contains a newline (never a collapsed gap).
				if spanHasByte(c.Flat, ed.span, '\n') && !spanHasByte(raw, source.Span{Start: os, End: oe}, '\n') {
					return Edit{}, false
				}
				// Never map onto a raw CR that is not part of CRLF.
				for i := os; i < oe; i++ {
					if raw[i] == '\r' && (i+1 >= len(raw) || raw[i+1] != '\n') {
						return Edit{}, false
					}
				}
			}
			return Edit{URI: uri, Span: source.Span{Start: os, End: oe}, NewText: ed.newText}, true
		}
	}
	// Allow a zero-width insertion at the end of a mapped segment.
	if ed.span.Start == ed.span.End {
		for _, seg := range c.Assembled.Map.Segments {
			if seg.Kind == assembly.SegmentSynthetic {
				continue
			}
			if ed.span.Start == seg.FlatEnd && seg.OriginEnd >= seg.OriginStart {
				return Edit{URI: seg.OriginURI, Span: source.Span{Start: seg.OriginEnd, End: seg.OriginEnd}, NewText: ed.newText}, true
			}
		}
	}
	return Edit{}, false
}

// prevMappedOriginEnd returns the end of the nearest preceding non-synthetic
// segment in flat coordinates.
func (c *Context) prevMappedOriginEnd(si int) (int, bool) {
	for i := si - 1; i >= 0; i-- {
		seg := c.Assembled.Map.Segments[i]
		if seg.Kind == assembly.SegmentSynthetic || seg.OriginURI != c.Assembled.Map.Segments[si].OriginURI {
			continue
		}
		return seg.OriginEnd, true
	}
	return 0, false
}

func spanHasByte(data []byte, sp source.Span, want byte) bool {
	if sp.Start < 0 || sp.End < sp.Start || sp.End > len(data) {
		return false
	}
	for _, b := range data[sp.Start:sp.End] {
		if b == want {
			return true
		}
	}
	return false
}

func applyFlatEdits(flat []byte, edits []flatEdit) ([]byte, bool) {
	if len(edits) == 0 {
		return append([]byte(nil), flat...), false
	}
	sorted := append([]flatEdit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].span.Start != sorted[j].span.Start {
			return sorted[i].span.Start < sorted[j].span.Start
		}
		return sorted[i].span.End < sorted[j].span.End
	})
	for i, ed := range sorted {
		if ed.span.Start < 0 || ed.span.End < ed.span.Start || ed.span.End > len(flat) {
			return nil, false
		}
		if i > 0 && ed.span.Start < sorted[i-1].span.End {
			return nil, false
		}
	}
	out := make([]byte, 0, len(flat))
	pos := 0
	for _, ed := range sorted {
		out = append(out, flat[pos:ed.span.Start]...)
		out = append(out, ed.newText...)
		pos = ed.span.End
	}
	out = append(out, flat[pos:]...)
	changed := string(out) != string(flat)
	return out, changed
}

func (c *Context) editsTouchMultiLineToken(edits []flatEdit) bool {
	if c == nil || c.Tree == nil {
		return false
	}
	for _, tok := range c.Tree.Tokens {
		switch tok.Kind {
		case lexer.TokenWhitespace, lexer.TokenNewline, lexer.TokenEOF:
			continue
		}
		if tok.Span.Start < 0 || tok.Span.End > len(c.Flat) || tok.Span.End <= tok.Span.Start {
			continue
		}
		multiLine := false
		for _, b := range c.Flat[tok.Span.Start:tok.Span.End] {
			if b == '\n' || b == '\r' {
				multiLine = true
				break
			}
		}
		if !multiLine {
			continue
		}
		for _, ed := range edits {
			if ed.span.Start < tok.Span.End && tok.Span.Start < ed.span.End {
				return true
			}
		}
	}
	return false
}

func sameParseDiagnostics(a, b []source.Diagnostic) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Code != b[i].Code || a[i].Severity != b[i].Severity ||
			a[i].Message != b[i].Message || a[i].Span != b[i].Span {
			return false
		}
	}
	return true
}

func (c *Context) verifyFlatEdits(edits []flatEdit, origTokens, origChars int) (delta int, ok bool) {
	if len(edits) == 0 {
		return 0, false
	}
	if c.editsTouchMultiLineToken(edits) {
		return 0, false
	}
	newFlat, changed := applyFlatEdits(c.Flat, edits)
	if !changed {
		return 0, false
	}
	newTree := parser.Parse(newFlat)
	if !sameParseDiagnostics(c.Tree.Diagnostics, newTree.Diagnostics) {
		return 0, false
	}
	newTokens := counting.CountTokens(newTree.Tokens).Total
	newChars := counting.CountChars(newFlat)
	if origTokens <= counting.TokenLimit && newTokens > counting.TokenLimit {
		return 0, false
	}
	if origChars <= counting.CharLimit && newChars > counting.CharLimit {
		return 0, false
	}
	return newTokens - origTokens, true
}

func (c *Context) verifyFix(rd rawDiag, origTokens, origChars int) (*Fix, int, bool) {
	if rd.fix == nil || len(rd.fix.edits) == 0 {
		return nil, 0, false
	}
	delta, ok := c.verifyFlatEdits(rd.fix.edits, origTokens, origChars)
	if !ok {
		return nil, 0, false
	}
	if rd.tokenSaving && delta >= 0 {
		return nil, 0, false
	}
	var originEdits []Edit
	uri := ""
	for _, ed := range rd.fix.edits {
		oe, ok := c.mapFlatEditExact(ed)
		if !ok {
			return nil, 0, false
		}
		if uri == "" {
			uri = oe.URI
		} else if oe.URI != uri {
			return nil, 0, false
		}
		originEdits = append(originEdits, oe)
	}
	title := rd.fix.action
	if phrase := deltaPhrase(delta); phrase != "" {
		title += " (" + phrase + ")"
	}
	return &Fix{Title: title, Edits: originEdits, TokenDelta: delta}, delta, true
}

type fixAllItem struct {
	d      rawDiag
	uri    string
	origin source.Span
	delta  int
}

func (c *Context) combineFixAll(items []fixAllItem, origTokens, origChars int) map[string]*Fix {
	out := map[string]*Fix{}
	byURI := map[string][]fixAllItem{}
	for _, it := range items {
		byURI[it.uri] = append(byURI[it.uri], it)
	}
	uris := make([]string, 0, len(byURI))
	for uri := range byURI {
		uris = append(uris, uri)
	}
	sort.Strings(uris)
	for _, uri := range uris {
		group := byURI[uri]
		sort.SliceStable(group, func(i, j int) bool {
			a, b := group[i].d, group[j].d
			if a.span.Start != b.span.Start {
				return a.span.Start < b.span.Start
			}
			if a.span.End != b.span.End {
				return a.span.End < b.span.End
			}
			return a.code < b.code
		})
		// Prefer token-saving/neutral fixes over token-increasing fixes; sort
		// deterministic by span while dropping overlaps. The only current
		// token-increasing auto-fix is suspicious-reverse-loop, so validate it
		// last and drop it first if the combined result fails verification.
		ordered := make([]fixAllItem, 0, len(group))
		for _, it := range group {
			if it.d.code != "suspicious-reverse-loop" {
				ordered = append(ordered, it)
			}
		}
		for _, it := range group {
			if it.d.code == "suspicious-reverse-loop" {
				ordered = append(ordered, it)
			}
		}
		var chosenItems []fixAllItem
		used := make([]source.Span, 0, len(group))
		overlap := func(sp source.Span) bool {
			for _, u := range used {
				if sp.Start < u.End && u.Start < sp.End {
					return true
				}
			}
			return false
		}
		for _, it := range ordered {
			if it.d.fix == nil || len(it.d.fix.edits) == 0 {
				continue
			}
			cand := it.d.fix.edits
			bad := false
			for _, ed := range cand {
				if overlap(ed.span) {
					bad = true
					break
				}
			}
			if bad {
				continue
			}
			used = append(used, spanUnion(cand))
			chosenItems = append(chosenItems, it)
		}
		if len(chosenItems) == 0 {
			continue
		}
		flatten := func(items []fixAllItem) ([]flatEdit, []int) {
			var edits []flatEdit
			var deltas []int
			for _, it := range items {
				for j, ed := range it.d.fix.edits {
					edits = append(edits, ed)
					if j == 0 {
						deltas = append(deltas, it.delta)
					} else {
						deltas = append(deltas, 0)
					}
				}
			}
			return edits, deltas
		}
		// Verify combined edits; on failure drop later fixes until valid.
		for len(chosenItems) > 0 {
			chosen, deltas := flatten(chosenItems)
			delta, ok := c.verifyFlatEdits(chosen, origTokens, origChars)
			if ok {
				var originEdits []Edit
				var editDeltas []int
				valid := true
				for i, ed := range chosen {
					oe, ok := c.mapFlatEditExact(ed)
					if !ok || oe.URI != uri {
						valid = false
						break
					}
					originEdits = append(originEdits, oe)
					editDeltas = append(editDeltas, deltas[i])
				}
				if valid {
					title := "Fix all auto-fixable lint issues (" + itoa(len(chosenItems)) + " fixes"
					if phrase := deltaPhrase(delta); phrase != "" {
						title += ", " + phrase
					}
					title += ")"
					out[uri] = &Fix{
						Title: title, Edits: originEdits, EditDeltas: editDeltas,
						TokenDelta: delta, AutoFixable: true,
					}
				}
				break
			}
			// Drop the last fix deterministically.
			chosenItems = chosenItems[:len(chosenItems)-1]
		}
	}
	return out
}

func spanUnion(edits []flatEdit) source.Span {
	sp := source.Span{Start: 0, End: 0}
	first := true
	for _, e := range edits {
		if first {
			sp = e.span
			first = false
			continue
		}
		if e.span.Start < sp.Start {
			sp.Start = e.span.Start
		}
		if e.span.End > sp.End {
			sp.End = e.span.End
		}
	}
	return sp
}

func initCaches(ctx *Context) {
	if ctx == nil || ctx.Tree == nil {
		return
	}
	ctx.invalidTokenStarts = ctx.invalidTokenStarts[:0]
	ctx.commentSpans = ctx.commentSpans[:0]
	for _, tok := range ctx.Tree.Tokens {
		if tok.Invalid {
			ctx.invalidTokenStarts = append(ctx.invalidTokenStarts, tok.Span.Start)
		}
		if isCommentToken(tok) {
			ctx.commentSpans = append(ctx.commentSpans, tok.Span)
		}
	}
	ctx.refsByBinding = map[int][]int{}
	ctx.refsByStart = map[int][]int{}
	ctx.bindingsByScope = map[int][]int{}
	ctx.scopeChildren = map[int][]ScopeFact{}
	ctx.rootScopeID = 0
	ctx.metaGlobalSet = map[string]bool{}
	ctx.shadowingGlobals = map[string]bool{}
	ctx.safeCache = map[*parser.Node]bool{}
	if ctx.Facts != nil {
		for i := range ctx.Facts.Bindings {
			b := ctx.Facts.Bindings[i]
			if b.ScopeID != 0 {
				ctx.bindingsByScope[b.ScopeID] = append(ctx.bindingsByScope[b.ScopeID], i)
			}
			if b.Name != "" && b.IsGlobal && !b.IsLocal && !b.IsType && !b.IsMember &&
				!b.AnnotationParam && b.OwnerID == 0 {
				ctx.shadowingGlobals[b.Name] = true
			}
		}
		for i, r := range ctx.Facts.Refs {
			if r.BindingID != 0 {
				ctx.refsByBinding[r.BindingID] = append(ctx.refsByBinding[r.BindingID], i)
			}
			if r.Span.Start != r.Span.End {
				ctx.refsByStart[r.Span.Start] = append(ctx.refsByStart[r.Span.Start], i)
			}
		}
		for id, sc := range ctx.Facts.Scopes {
			ctx.scopeChildren[sc.ParentID] = append(ctx.scopeChildren[sc.ParentID], sc)
			if sc.ParentID == 0 && (ctx.rootScopeID == 0 || sc.Depth < ctx.Facts.Scopes[ctx.rootScopeID].Depth) {
				ctx.rootScopeID = id
			}
		}
		for parent := range ctx.scopeChildren {
			children := ctx.scopeChildren[parent]
			sort.SliceStable(children, func(i, j int) bool {
				if children[i].Span.Start != children[j].Span.Start {
					return children[i].Span.Start < children[j].Span.Start
				}
				if children[i].Span.End != children[j].Span.End {
					return children[i].Span.End > children[j].Span.End
				}
				return children[i].Depth > children[j].Depth
			})
			ctx.scopeChildren[parent] = children
		}
		for _, name := range ctx.Facts.MetaGlobals {
			if name != "" {
				ctx.metaGlobalSet[name] = true
			}
		}
	}
}

func scopeContains(span source.Span, offset int) bool {
	if span.End < span.Start {
		return false
	}
	if span.Start == span.End {
		return offset == span.Start
	}
	return offset >= span.Start && offset < span.End
}

// scopeAtOffset returns the innermost lexical scope containing offset.
func (c *Context) scopeAtOffset(offset int) (ScopeFact, bool) {
	if c == nil || c.Facts == nil || len(c.Facts.Scopes) == 0 {
		return ScopeFact{}, false
	}
	if c.rootScopeID != 0 {
		root, ok := c.Facts.Scopes[c.rootScopeID]
		if !ok {
			return ScopeFact{}, false
		}
		if !scopeContains(root.Span, offset) {
			return ScopeFact{}, false
		}
		cur := root
		for {
			children := c.scopeChildren[cur.ID]
			if len(children) == 0 {
				return cur, true
			}
			idx := sort.Search(len(children), func(i int) bool {
				return children[i].Span.Start > offset
			}) - 1
			var next ScopeFact
			found := false
			for i := idx; i >= 0; i-- {
				ch := children[i]
				if scopeContains(ch.Span, offset) {
					if !found || ch.Depth > next.Depth || (ch.Depth == next.Depth && ch.Span.Len() < next.Span.Len()) {
						next = ch
						found = true
					}
					if children[i].Span.End <= offset {
						break
					}
					continue
				}
				if children[i].Span.End <= offset {
					break
				}
			}
			if !found {
				return cur, true
			}
			cur = next
		}
	}
	var best ScopeFact
	found := false
	for _, sc := range c.Facts.Scopes {
		if !scopeContains(sc.Span, offset) {
			continue
		}
		if !found || sc.Depth > best.Depth || (sc.Depth == best.Depth && sc.Span.Len() < best.Span.Len()) {
			best = sc
			found = true
		}
	}
	return best, found
}

func bindingIsLexicalValue(b BindingFact) bool {
	if b.AnnotationParam || b.IsType || b.IsMember || b.OwnerID != 0 {
		return false
	}
	if b.Kind == "annotation-param" || b.Kind == "type-name" || b.Kind == "table-member" || b.Kind == "method" {
		return false
	}
	switch b.BaseKind {
	case "parameter", "loop-variable", "local", "function":
		return b.IsLocal || b.IsParameter || b.IsLoopVariable
	}
	return b.IsLocal || b.IsParameter || b.IsLoopVariable
}

// visibleLocalBinding returns the lexical value binding named name visible at
// offset, ignoring table members, type names, annotation params, and locals in
// unrelated scopes.
func (c *Context) visibleLocalBinding(name string, offset int) (BindingFact, bool) {
	if c == nil || c.Facts == nil || name == "" {
		return BindingFact{}, false
	}
	sc, ok := c.scopeAtOffset(offset)
	if !ok {
		return BindingFact{}, false
	}
	for depth := 0; sc.ID != 0 && depth < 512; depth++ {
		var best BindingFact
		found := false
		for _, bi := range c.bindingsByScope[sc.ID] {
			b := c.Facts.Bindings[bi]
			if b.Name != name || !bindingIsLexicalValue(b) {
				continue
			}
			if b.VisibleFrom >= 0 && b.VisibleFrom > offset {
				continue
			}
			if !found || b.ID > best.ID {
				best = b
				found = true
			}
		}
		if found {
			return best, true
		}
		if sc.ParentID == 0 || sc.ParentID == sc.ID {
			break
		}
		parent, ok := c.Facts.Scopes[sc.ParentID]
		if !ok {
			break
		}
		sc = parent
	}
	return BindingFact{}, false
}

// visibleLocalNames returns all lexical value binding names visible at offset.
func (c *Context) visibleLocalNames(offset int) map[string]bool {
	out := map[string]bool{}
	if c == nil || c.Facts == nil {
		return out
	}
	sc, ok := c.scopeAtOffset(offset)
	if !ok {
		return out
	}
	for depth := 0; sc.ID != 0 && depth < 512; depth++ {
		for _, bi := range c.bindingsByScope[sc.ID] {
			b := c.Facts.Bindings[bi]
			if b.Name == "" || !bindingIsLexicalValue(b) {
				continue
			}
			if b.VisibleFrom >= 0 && b.VisibleFrom > offset {
				continue
			}
			out[b.Name] = true
		}
		if sc.ParentID == 0 || sc.ParentID == sc.ID {
			break
		}
		parent, ok := c.Facts.Scopes[sc.ParentID]
		if !ok {
			break
		}
		sc = parent
	}
	return out
}

// isMetaGlobal reports whether name is declared by a configured meta file.
func (c *Context) isMetaGlobal(name string) bool {
	if c == nil || name == "" {
		return false
	}
	if c.metaGlobalSet != nil && c.metaGlobalSet[name] {
		return true
	}
	if c.Types != nil && c.Types.Env != nil {
		if gd := c.Types.Env.LookupGlobal(name); gd != nil && gd.Layer == types.LayerMeta {
			return true
		}
	}
	return false
}

// builtinUnshadowedAt reports whether name resolves to a catalog builtin at
// flat offset (no visible local, user/meta global, or meta override).
func (c *Context) builtinUnshadowedAt(name string, offset int) bool {
	if c == nil || c.Catalog == nil || name == "" {
		return false
	}
	if c.Catalog.Lookup(name) == nil {
		return false
	}
	if c.Types != nil && c.Types.Env != nil {
		if gd := c.Types.Env.LookupGlobal(name); gd != nil && (gd.Builtin == nil || gd.Layer != types.LayerCatalog) {
			return false
		}
	}
	if c.shadowingGlobals != nil && c.shadowingGlobals[name] {
		return false
	}
	if c.Facts != nil {
		if _, ok := c.visibleLocalBinding(name, offset); ok {
			return false
		}
	}
	return true
}

// builtinAtToken reports whether the name token at tokenStart resolves to the
// catalog builtin name, using type facts when available.
func (c *Context) builtinAtToken(name string, tokenStart int) bool {
	if c == nil {
		return false
	}
	if c.Types != nil {
		if info := c.Types.TypeAt(tokenStart); info != nil {
			if !info.Builtin {
				return false
			}
			if info.CatalogEntry != "" {
				return info.CatalogEntry == name
			}
			return info.Name == name
		}
	}
	return c.builtinUnshadowedAt(name, tokenStart)
}

func (c *Context) hasInvalidTokenIn(sp source.Span) bool {
	if c == nil || len(c.invalidTokenStarts) == 0 {
		return false
	}
	i := sort.SearchInts(c.invalidTokenStarts, sp.Start)
	return i < len(c.invalidTokenStarts) && c.invalidTokenStarts[i] < sp.End
}

func (c *Context) hasCommentTokenIn(sp source.Span) bool {
	if c == nil || len(c.commentSpans) == 0 {
		return false
	}
	i := sort.Search(len(c.commentSpans), func(i int) bool { return c.commentSpans[i].Start >= sp.Start })
	return i < len(c.commentSpans) && c.commentSpans[i].Start < sp.End && c.commentSpans[i].End <= sp.End
}

// ruleRunners maps rule codes to implementations.
var ruleRunners = map[string]func(*Context) []rawDiag{}

func registerRule(code string, fn func(*Context) []rawDiag) {
	ruleRunners[code] = fn
}

func isTriviaToken(t lexer.Token) bool {
	switch t.Kind {
	case lexer.TokenWhitespace, lexer.TokenNewline, lexer.TokenLineComment, lexer.TokenLongComment, lexer.TokenEOF:
		return true
	}
	return false
}

func isCommentToken(t lexer.Token) bool {
	return t.Kind == lexer.TokenLineComment || t.Kind == lexer.TokenLongComment
}

func normalizedNodeTokens(ctx *Context, n *parser.Node) string {
	if ctx == nil || ctx.Tree == nil || n == nil {
		return ""
	}
	type boundaryEvent struct {
		pos int
		key string
	}
	var events []boundaryEvent
	var collect func(x *parser.Node)
	collect = func(x *parser.Node) {
		if x == nil {
			return
		}
		switch x.Kind {
		case parser.NodeShorthandIfStmt:
			events = append(events,
				boundaryEvent{pos: x.Span.Start, key: "\x1eSH_IF_START"},
				boundaryEvent{pos: x.Span.End, key: "\x1eSH_IF_END"})
		case parser.NodeShorthandWhileStmt:
			events = append(events,
				boundaryEvent{pos: x.Span.Start, key: "\x1eSH_WHILE_START"},
				boundaryEvent{pos: x.Span.End, key: "\x1eSH_WHILE_END"})
		case parser.NodePrintShorthandStmt:
			events = append(events,
				boundaryEvent{pos: x.Span.Start, key: "\x1eSH_PRINT_START"},
				boundaryEvent{pos: x.Span.End, key: "\x1eSH_PRINT_END"})
		}
		for _, part := range x.Parts {
			collect(part.Node)
		}
	}
	collect(n)
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].pos != events[j].pos {
			return events[i].pos < events[j].pos
		}
		return events[i].key < events[j].key
	})
	toks := ctx.Tree.Tokens
	lo := sort.Search(len(toks), func(i int) bool { return toks[i].Span.Start >= n.Span.Start })
	var parts []string
	ei := 0
	emitBefore := func(pos int) {
		for ei < len(events) && events[ei].pos <= pos {
			parts = append(parts, events[ei].key)
			ei++
		}
	}
	for i := lo; i < len(toks); i++ {
		tok := toks[i]
		if tok.Span.Start >= n.Span.End {
			break
		}
		emitBefore(tok.Span.Start)
		if tok.Span.End > n.Span.End {
			continue
		}
		if isTriviaToken(tok) || tok.Kind == lexer.TokenNewline {
			continue
		}
		key := tok.Text
		if tok.Kind == lexer.TokenNumber {
			if v, ok := types.ParseNumberNormalized(tok.Text); ok {
				key = "N:" + v
			}
		}
		parts = append(parts, key)
	}
	emitBefore(n.Span.End)
	for ; ei < len(events); ei++ {
		parts = append(parts, events[ei].key)
	}
	return strings.Join(parts, "\x1f")
}

// safeNode reports whether a node's subtree contains no lexer/parser error.
func safeNode(ctx *Context, n *parser.Node) bool {
	if ctx == nil || ctx.Tree == nil || n == nil {
		return false
	}
	return safeNodeAt(ctx, n, nil)
}

func safeNodeAt(ctx *Context, x, parent *parser.Node) bool {
	if x == nil {
		return true
	}
	if x.Kind == parser.NodeError || x.Kind == parser.NodeMissingToken || x.Missing {
		// A zero-width recovery marker pinned to the end of the preceding
		// statement (for example parser recovery after return) does not make
		// the enclosing block unsafe for statement-level rules.
		if x.Kind == parser.NodeError && !x.Missing && x.Span.Empty() &&
			parent != nil && x.Span.Start == parent.Span.End {
			return true
		}
		return false
	}
	if ctx.safeCache != nil {
		if v, ok := ctx.safeCache[x]; ok {
			return v
		}
	}
	if ctx.hasInvalidTokenIn(x.Span) {
		if ctx.safeCache != nil {
			ctx.safeCache[x] = false
		}
		return false
	}
	safe := true
	for _, part := range x.Parts {
		if part.Node != nil && !safeNodeAt(ctx, part.Node, x) {
			safe = false
			break
		}
	}
	if ctx.safeCache != nil {
		ctx.safeCache[x] = safe
	}
	return safe
}
