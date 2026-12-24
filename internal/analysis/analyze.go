package analysis

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func itoa(n int) string       { return strconv.Itoa(n) }
func formatLeft(n int) string { return "(" + strconv.Itoa(n) + " left)" }
func formatOver(n int) string { return "(+" + strconv.Itoa(n) + " over)" }

// Analyze builds an immutable analysis unit for a cart or standalone root.
func Analyze(root assembly.Root, resolver assembly.Resolver, cfg config.Config) *Unit {
	return AnalyzeWithOptions(root, resolver, cfg, Options{})
}

// AnalyzeWithOptions builds an immutable analysis unit with optional meta
// environment context.
func AnalyzeWithOptions(root assembly.Root, resolver assembly.Resolver, cfg config.Config, opts Options) *Unit {
	u := &Unit{
		RootURI: root.URI, RootPath: root.Path, Config: cfg,
		OriginSources: make(map[string][]byte), ContentHashes: make(map[string]string),
	}
	if root.Kind == assembly.RootCart {
		u.Kind = UnitCart
	} else {
		u.Kind = UnitStandalone
	}
	u.Name = filepath.Base(root.Path)
	if u.Name == "" || u.Name == "." {
		u.Name = root.URI
	}
	var model *cart.Cart
	if root.Kind == assembly.RootCart {
		model = cart.Parse(root.Data)
		u.Cart = model
		if model.HasLua() {
			u.HasBudget = true
			u.AnchorSpan = model.CodeRegions[0].DelimiterSpan
		}
	} else {
		u.HasBudget = true
		u.AnchorSpan = firstLineSpan(root.Data)
	}
	u.OriginSources[root.URI] = append([]byte(nil), root.Data...)

	asm := assembly.Assemble(root, resolver)
	u.Assembled = asm
	for uri, data := range asm.Sources {
		u.OriginSources[uri] = append([]byte(nil), data...)
	}
	// Structural cart diagnostics.
	if model != nil {
		for _, f := range model.Findings {
			u.Diagnostics = append(u.Diagnostics, Diagnostic{
				Code: f.Code, Severity: f.Severity, Message: f.Message, URI: root.URI, Span: f.Span,
			})
		}
	}
	// Include/assembly diagnostics.
	for _, d := range asm.Diagnostics {
		u.Diagnostics = append(u.Diagnostics, Diagnostic{
			Code: d.Code, Severity: d.Severity, Message: d.Message, URI: d.URI, Span: d.Span,
		})
	}
	// Lex/parse assembled code, except carts with no __lua__ region.
	syntaxError := false
	if root.Kind == assembly.RootStandalone || (model != nil && model.HasLua()) {
		parseText := asm.Text
		copied := false
		bom := []byte{0xEF, 0xBB, 0xBF}
		if asm.Map != nil {
			for _, seg := range asm.Map.Segments {
				if seg.Kind == assembly.SegmentSynthetic || seg.OriginStart != 0 {
					continue
				}
				src := asm.Sources[seg.OriginURI]
				if len(src) < len(bom) || !bytes.Equal(src[:len(bom)], bom) {
					continue
				}
				if !copied {
					parseText = append([]byte(nil), asm.Text...)
					copied = true
				}
				// Ignore a leading UTF-8 BOM while preserving byte offsets.
				for i := 0; i < len(bom); i++ {
					flat := seg.FlatStart + i
					if flat < seg.FlatEnd && flat < len(parseText) {
						parseText[flat] = ' '
					}
				}
			}
		}
		tree := parser.Parse(parseText)
		u.Tree = tree
		for _, d := range tree.Diagnostics {
			if inSuppressedSpan(d.Span, asm.SuppressedSyntaxSpans) {
				continue
			}
			syntaxError = true
			uri, span, ok := asm.Map.MapSpan(d.Span)
			if !ok {
				uri, span = root.URI, d.Span
			}
			u.Diagnostics = append(u.Diagnostics, Diagnostic{
				Code: "syntax-error", Severity: source.SeverityError, Message: d.Message,
				URI: uri, Span: span, FlatSpan: d.Span, HasFlat: true,
			})
		}
		u.Tokens = counting.CountTokens(tree.Tokens)
		u.Chars = counting.CountChars(asm.Text)
		u.Breakdown = computeBreakdown(asm, u.Tokens)
		if u.HasBudget {
			u.addBudgetDiagnostics()
		}
	}
	if u.Tree != nil {
		// Type checking runs over the assembled unit with ambient meta/catalog
		// definitions. Suppress type diagnostics when the unit has syntax
		// errors to avoid cascades on broken code.
		emit := !syntaxError
		originKey := func(flat int) string {
			if u.Assembled == nil || u.Assembled.Map == nil {
				return ""
			}
			if uri, _, ok := u.Assembled.Map.MapSpan(source.Span{Start: flat, End: flat}); ok {
				return uri
			}
			return ""
		}
		res := types.Check(types.CheckOptions{
			Tree: u.Tree, Env: opts.MetaEnv, Catalog: catalog.Default(),
			EmitDiagnostics: emit, OriginKey: originKey,
		})
		u.TypeInfo = res
		u.TypeEnv = res.Env
		u.addTypeDiagnostics(res)
		u.Symbols = buildSymbolIndex(u)
		u.runLint()
	}
	// Sort diagnostics deterministically by URI, span, code, message.
	sort.SliceStable(u.Diagnostics, func(i, j int) bool {
		a, b := u.Diagnostics[i], u.Diagnostics[j]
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
	// Included URIs sorted; content hashes over all input origins.
	seen := map[string]bool{}
	for _, c := range asm.Contributors {
		if c.Kind == "file" && c.URI != root.URI && !seen[c.URI] {
			seen[c.URI] = true
			u.IncludedURIs = append(u.IncludedURIs, c.URI)
		}
	}
	sort.Strings(u.IncludedURIs)
	for uri, data := range u.OriginSources {
		sum := sha256.Sum256(data)
		u.ContentHashes[uri] = hex.EncodeToString(sum[:])
	}
	return u
}

// UnsupportedUnit builds the inert unit for binary cart documents.
func UnsupportedUnit(uri, path string) *Unit {
	name := filepath.Base(path)
	if name == "" || name == "." {
		name = uri
	}
	return &Unit{
		RootURI: uri, RootPath: path, Kind: UnitUnsupported, Name: name,
		OriginSources: map[string][]byte{}, ContentHashes: map[string]string{},
		Diagnostics: []Diagnostic{{
			Code: "unsupported-cart-format", Severity: source.SeverityWarning,
			Message: "PicoLSP supports text .p8 cartridges only; .p8.png/.p8.rom are not supported",
			URI:     uri, Span: source.Span{Start: 0, End: 0},
		}},
	}
}

func firstLineSpan(src []byte) source.Span {
	end := 0
	for end < len(src) && src[end] != '\n' && src[end] != '\r' {
		end++
	}
	return source.Span{Start: 0, End: end}
}

func inSuppressedSpan(sp source.Span, sups []source.Span) bool {
	for _, s := range sups {
		if sp.Start >= s.Start && sp.End <= s.End {
			return true
		}
	}
	return false
}

func computeBreakdown(asm *assembly.Assembled, tokens counting.TokenCount) []BreakdownEntry {
	tokBy := make(map[assembly.ContributorKey]int)
	for _, c := range tokens.Contributions {
		if c.Count == 0 {
			continue
		}
		seg := asm.Map.SegmentAt(c.Span.Start)
		if seg == nil {
			continue
		}
		tokBy[seg.Contributor] += c.Count
	}
	charBy := make(map[assembly.ContributorKey]int)
	counting.WalkChars(asm.Text, func(start, _ int) {
		seg := asm.Map.SegmentAt(start)
		if seg == nil {
			return
		}
		charBy[seg.Contributor]++
	})
	contribByKey := make(map[assembly.ContributorKey]assembly.Contributor, len(asm.Contributors))
	for _, c := range asm.Contributors {
		contribByKey[c.Key] = c
	}
	var entries []BreakdownEntry
	for _, c := range asm.Contributors {
		t := tokBy[c.Key]
		ch := charBy[c.Key]
		if t == 0 && ch == 0 {
			continue
		}
		occ := c.Occurrences
		if occ < 1 {
			occ = 1
		}
		entries = append(entries, BreakdownEntry{
			Key: string(c.Key), Label: c.Label, URI: c.URI, Kind: c.Kind,
			Path: c.Path, Tab: c.Tab, HasTab: c.Kind == "cart-tab",
			Tokens: t, Chars: ch, Occurrences: occ,
			AnchorURI: c.AnchorURI, AnchorSpan: c.AnchorSpan,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		if a.Chars != b.Chars {
			return a.Chars > b.Chars
		}
		if a.Label != b.Label {
			return a.Label < b.Label
		}
		return a.Key < b.Key
	})
	return entries
}

func (u *Unit) resolveSeverity(code string, def source.Severity) (source.Severity, bool) {
	if !u.Config.Budget.Warnings && (code == "token-threshold" || code == "char-threshold") {
		return "", false
	}
	if ov, ok := u.Config.SeverityOverride(code); ok {
		switch ov {
		case "off":
			return "", false
		case "error":
			return source.SeverityError, true
		case "warning":
			return source.SeverityWarning, true
		case "information":
			return source.SeverityInformation, true
		case "hint":
			return source.SeverityHint, true
		}
	}
	return def, true
}

// TypeSeverity resolves the effective severity for a type/annotation code.
func TypeSeverity(cfg config.Config, code string) (source.Severity, bool) {
	def := types.DefaultSeverity(code)
	if code == "syntax-error" {
		return source.SeverityError, true
	}
	if code == "deprecated" && cfg.Lint.Preset == "strict" {
		def = "warning"
	}
	if def == "" {
		return "", false
	}
	name := def
	if ov, ok := cfg.SeverityOverride(code); ok {
		name = ov
	}
	switch name {
	case "off":
		return "", false
	case "error":
		return source.SeverityError, true
	case "warning":
		return source.SeverityWarning, true
	case "information":
		return source.SeverityInformation, true
	case "hint":
		return source.SeverityHint, true
	}
	return "", false
}

func severityRank(s source.Severity) int {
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

func (u *Unit) addTypeDiagnostics(res *types.Result) {
	if res == nil {
		return
	}
	mapRelated := func(in []types.Related) []RelatedInformation {
		var out []RelatedInformation
		for _, rel := range in {
			if rel.URI != "" {
				out = append(out, RelatedInformation{URI: rel.URI, Span: rel.Span, Message: rel.Message})
				continue
			}
			if u.Assembled == nil || u.Assembled.Map == nil {
				continue
			}
			uri, span, ok := u.Assembled.Map.MapSpan(rel.Span)
			if !ok || uri == "" {
				continue
			}
			out = append(out, RelatedInformation{URI: uri, Span: span, Message: rel.Message})
		}
		return out
	}
	for _, d := range res.Diagnostics {
		sev, ok := TypeSeverity(u.Config, d.Code)
		if !ok {
			continue
		}
		if d.URI != "" {
			diag := Diagnostic{
				Code: d.Code, Severity: sev, Message: d.Message, URI: d.URI, Span: d.Span,
				Related: mapRelated(d.Related),
			}
			if d.Code == "deprecated" {
				diag.Tags = []string{"deprecated"}
			}
			u.Diagnostics = append(u.Diagnostics, diag)
			continue
		}
		uri, span := u.RootURI, d.Span
		if u.Assembled != nil && u.Assembled.Map != nil {
			if mURI, mSpan, ok := u.Assembled.Map.MapSpan(d.Span); ok && mURI != "" {
				uri, span = mURI, mSpan
			} else {
				continue
			}
		}
		diag := Diagnostic{
			Code: d.Code, Severity: sev, Message: d.Message, URI: uri, Span: span,
			FlatSpan: d.Span, HasFlat: true, Related: mapRelated(d.Related),
		}
		if d.Code == "deprecated" {
			diag.Tags = []string{"deprecated"}
		}
		u.Diagnostics = append(u.Diagnostics, diag)
	}
	sort.SliceStable(u.Diagnostics, func(i, j int) bool {
		a, b := u.Diagnostics[i], u.Diagnostics[j]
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

// ConvertMetaDiagnostics converts meta-file diagnostics to analysis
// diagnostics honoring config severity overrides.
func ConvertMetaDiagnostics(cfg config.Config, in []types.Diagnostic) []Diagnostic {
	var out []Diagnostic
	for _, d := range in {
		sev, ok := TypeSeverity(cfg, d.Code)
		if !ok {
			continue
		}
		diag := Diagnostic{
			Code: d.Code, Severity: sev, Message: d.Message, URI: d.URI, Span: d.Span,
		}
		for _, rel := range d.Related {
			if rel.URI != "" {
				diag.Related = append(diag.Related, RelatedInformation{URI: rel.URI, Span: rel.Span, Message: rel.Message})
			}
		}
		out = append(out, diag)
	}
	return out
}

func (u *Unit) addBudgetDiagnostics() {
	type metric struct {
		name, label string
		used, limit int
		limitCode   string
		threshCode  string
	}
	metrics := []metric{
		{"tokens", "Token", u.Tokens.Total, counting.TokenLimit, "token-limit", "token-threshold"},
		{"chars", "Character", u.Chars, counting.CharLimit, "char-limit", "char-threshold"},
	}
	related := make([]RelatedInformation, 0, 5)
	for _, e := range u.Breakdown {
		if len(related) >= 5 {
			break
		}
		related = append(related, RelatedInformation{
			URI: e.AnchorURI, Span: e.AnchorSpan,
			Message: fmt.Sprintf("%s: %d tokens, %d characters", e.Label, e.Tokens, e.Chars),
		})
	}
	for _, m := range metrics {
		var code string
		var sev source.Severity
		var msg string
		if m.used > m.limit {
			code = m.limitCode
			sev = source.SeverityError
			msg = fmt.Sprintf("%s limit exceeded: %d / %d (+%d over)", m.label, m.used, m.limit, m.used-m.limit)
		} else if u.Config.Budget.Warnings && m.used*100 >= m.limit*u.Config.Budget.WarningThreshold {
			code = m.threshCode
			sev = source.SeverityWarning
			msg = fmt.Sprintf("%s usage at %d / %d (%d remaining; warning threshold %d%%)", m.label, m.used, m.limit, m.limit-m.used, u.Config.Budget.WarningThreshold)
		} else {
			continue
		}
		effective, ok := u.resolveSeverity(code, sev)
		if !ok {
			continue
		}
		u.Diagnostics = append(u.Diagnostics, Diagnostic{
			Code: code, Severity: effective, Message: msg, URI: u.RootURI, Span: u.AnchorSpan,
			Related: related,
		})
	}
}

// IncludedFileLens returns the informational lens title/range for an included
// .lua file under this parent cart unit, if the file contributes to it.
func (u *Unit) IncludedFileLens(fileURI string) (source.Span, string, bool) {
	if u == nil || !u.HasBudget || !u.Config.Budget.CodeLens || u.Kind == UnitUnsupported {
		return source.Span{}, "", false
	}
	for _, e := range u.Breakdown {
		if e.Kind == "file" && e.URI == fileURI && e.URI != u.RootURI {
			title := fmt.Sprintf("%s: %d/%d tokens · %d/%d chars · this file: %d tokens / %d chars",
				u.Name, u.Tokens.Total, counting.TokenLimit, u.Chars, counting.CharLimit, e.Tokens, e.Chars)
			span := source.Span{}
			if raw, ok := u.OriginSources[fileURI]; ok {
				span = firstLineSpan(raw)
			}
			return span, title, true
		}
	}
	return source.Span{}, "", false
}

// HoverMarkdown for an included file combines parent cart breakdowns.
func CombinedHoverMarkdown(units []*Unit, fileURI string) string {
	if len(units) == 0 {
		return ""
	}
	var parts []string
	for _, u := range units {
		if u == nil || !u.HasBudget {
			continue
		}
		if u.RootURI == fileURI {
			parts = append(parts, u.HoverMarkdown())
			continue
		}
		found := false
		for _, e := range u.Breakdown {
			if e.Kind == "file" && e.URI == fileURI && e.URI != u.RootURI {
				found = true
				break
			}
		}
		if found {
			parts = append(parts, u.HoverMarkdown())
		}
	}
	return strings.Join(parts, "\n---\n\n")
}

func (u *Unit) runLint() {
	if u == nil || u.Tree == nil {
		return
	}
	flat := []byte(nil)
	if u.Assembled != nil {
		flat = u.Assembled.Text
	}
	if flat == nil {
		flat = u.Tree.Source
	}
	ctx := &lint.Context{
		Tree: u.Tree, Flat: flat, Assembled: u.Assembled,
		Origins: u.OriginSources, Config: u.Config,
		Catalog: catalog.Default(), Types: u.TypeInfo, Facts: buildLintFacts(u),
	}
	res := lint.Analyze(ctx)
	u.LintContext = ctx
	u.LintFixAll = res.FixAll
	for _, d := range res.Diagnostics {
		ad := Diagnostic{
			Code: d.Code, Severity: d.Severity, Message: d.Message,
			URI: d.URI, Span: d.Span, FlatSpan: d.FlatSpan, HasFlat: d.HasFlat,
			Fix: d.Fix, TokenDelta: d.TokenDelta, HasTokenDelta: d.HasDelta,
			AutoFixable: d.AutoFixable, Tags: append([]string(nil), d.Tags...),
		}
		for _, rel := range d.Related {
			ad.Related = append(ad.Related, RelatedInformation{URI: rel.URI, Span: rel.Span, Message: rel.Message})
		}
		u.Diagnostics = append(u.Diagnostics, ad)
	}
}

func buildLintFacts(u *Unit) *lint.Facts {
	f := &lint.Facts{Scopes: map[int]lint.ScopeFact{}}
	if u == nil || u.Symbols == nil {
		return f
	}
	for _, sc := range u.Symbols.Scopes {
		if sc == nil {
			continue
		}
		parent := 0
		if sc.Parent != nil {
			parent = sc.Parent.ID + 1
		}
		f.Scopes[sc.ID+1] = lint.ScopeFact{ID: sc.ID + 1, ParentID: parent, Span: sc.Span, Depth: sc.Depth}
	}
	for _, b := range u.Symbols.Bindings {
		if b == nil {
			continue
		}
		parent := 0
		if b.Scope != nil && b.Scope.Parent != nil {
			parent = b.Scope.Parent.ID + 1
		}
		scopeID := 0
		if b.Scope != nil {
			scopeID = b.Scope.ID + 1
		}
		baseKind := b.BaseKind
		if baseKind == "" {
			if b.IsType {
				baseKind = BindTypeName
			} else {
				baseKind = b.Kind
			}
		}
		ownerID := 0
		if b.Owner != nil {
			ownerID = b.Owner.ID + 1
		}
		isParam := baseKind == BindParameter || b.Kind == BindParameter
		isLoop := baseKind == BindLoopVariable || b.Kind == BindLoopVariable
		f.Bindings = append(f.Bindings, lint.BindingFact{
			ID: b.ID + 1, Name: b.Name, Kind: string(b.Kind), BaseKind: string(baseKind),
			NameSpan: b.NameSpan, FullSpan: b.FullSpan,
			ScopeID: scopeID, ParentScopeID: parent, VisibleFrom: b.VisibleFrom,
			IsLocal: b.IsLocal, IsGlobal: b.IsGlobal,
			IsFunction: b.IsFunction, IsMethod: b.IsMethod,
			IsParameter: isParam, IsLoopVariable: isLoop,
			IsType: b.IsType, IsMember: b.Owner != nil, OwnerID: ownerID,
			ImplicitSelf: b.ImplicitSelf, Vararg: b.Vararg, Params: append([]string(nil), b.Params...),
			Builtin:         b.Builtin != nil,
			AnnotationParam: baseKind == BindAnnotationParam || b.Kind == BindAnnotationParam,
			ParamDocumented: b.ParamDocumented,
		})
	}
	for _, r := range u.Symbols.Refs {
		bid := 0
		if r.Binding != nil {
			bid = r.Binding.ID + 1
		}
		builtin := ""
		if r.Builtin != nil {
			builtin = r.Builtin.Name
		}
		f.Refs = append(f.Refs, lint.RefFact{
			BindingID: bid, Name: r.Name, Span: r.FlatSpan,
			Read: r.Read, Write: r.Write, Builtin: builtin, InDoc: r.InDoc,
		})
	}
	if u.TypeEnv != nil {
		for _, g := range u.TypeEnv.GlobalSymbols() {
			if g != nil && g.Name != "" {
				f.MetaGlobals = append(f.MetaGlobals, g.Name)
			}
		}
		sort.Strings(f.MetaGlobals)
	}
	return f
}
