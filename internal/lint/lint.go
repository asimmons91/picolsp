// Package lint implements the Phase 10 PICO-8-aware linter. It operates on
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

// Rules is the complete Phase 10 rule catalog in deterministic order.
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

// IsLintCode reports whether code is a Phase 10 lint diagnostic code.
func IsLintCode(code string) bool {
	_, ok := ruleByCode[code]
	return ok
}

// BindingFact is the lint-facing projection of one resolved symbol binding.
type BindingFact struct {
	ID              int
	Name            string
	Kind            string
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
	Write     bool
	Builtin   string
	InDoc     bool
}

// Facts carries symbol/scope facts projected from analysis.SymbolIndex.
type Facts struct {
	Bindings []BindingFact
	Refs     []RefFact
	Scopes   map[int]ScopeFact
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
	bindingNames       map[string]bool
	refsByBinding      map[int][]int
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
	for _, seg := range c.Assembled.Map.Segments {
		if seg.Kind == assembly.SegmentSynthetic {
			continue
		}
		if ed.span.Start >= seg.FlatStart && ed.span.End <= seg.FlatEnd {
			os := seg.OriginStart + (ed.span.Start - seg.FlatStart)
			oe := seg.OriginStart + (ed.span.End - seg.FlatStart)
			uri := seg.OriginURI
			if uri == "" {
				return Edit{}, false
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
	ctx.bindingNames = map[string]bool{}
	ctx.refsByBinding = map[int][]int{}
	if ctx.Facts != nil {
		for _, b := range ctx.Facts.Bindings {
			if b.Name != "" {
				ctx.bindingNames[b.Name] = true
			}
		}
		for i, r := range ctx.Facts.Refs {
			if r.BindingID != 0 {
				ctx.refsByBinding[r.BindingID] = append(ctx.refsByBinding[r.BindingID], i)
			}
		}
	}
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
	toks := ctx.Tree.Tokens
	lo := sort.Search(len(toks), func(i int) bool { return toks[i].Span.Start >= n.Span.Start })
	var parts []string
	for i := lo; i < len(toks); i++ {
		tok := toks[i]
		if tok.Span.Start >= n.Span.End {
			break
		}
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
	return strings.Join(parts, "\x1f")
}

// safeNode reports whether a node's subtree contains no lexer/parser error.
func safeNode(ctx *Context, n *parser.Node) bool {
	if ctx == nil || ctx.Tree == nil || n == nil {
		return false
	}
	if ctx.hasInvalidTokenIn(n.Span) {
		return false
	}
	bad := false
	var visit func(x, parent *parser.Node)
	visit = func(x, parent *parser.Node) {
		if x == nil || bad {
			return
		}
		if x.Kind == parser.NodeError || x.Kind == parser.NodeMissingToken || x.Missing {
			// A zero-width recovery marker pinned to the end of the preceding
			// statement (for example parser recovery after return) does not
			// make the enclosing block unsafe for statement-level rules.
			if x.Kind == parser.NodeError && !x.Missing && x.Span.Empty() &&
				parent != nil && x.Span.Start == parent.Span.End {
				return
			}
			bad = true
			return
		}
		for _, part := range x.Parts {
			if part.Node != nil {
				visit(part.Node, x)
			}
		}
	}
	visit(n, nil)
	return !bad
}
