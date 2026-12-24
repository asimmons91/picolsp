// Package analysis builds immutable per-unit analysis snapshots (cart or
// standalone .lua) from Phase 1 front-end and Phase 2 assembly outputs.
package analysis

import (
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// UnitKind distinguishes analyzed unit roots.
type UnitKind string

const (
	UnitCart        UnitKind = "cart"
	UnitStandalone  UnitKind = "standalone"
	UnitUnsupported UnitKind = "unsupported"
)

// RelatedInformation is an origin location attached to a diagnostic.
type RelatedInformation struct {
	URI     string
	Span    source.Span
	Message string
}

// Diagnostic is an analysis diagnostic in origin coordinates.
type Diagnostic struct {
	Code          string
	Severity      source.Severity
	Message       string
	URI           string
	Span          source.Span
	FlatSpan      source.Span
	HasFlat       bool
	Related       []RelatedInformation
	Fix           *lint.Fix
	TokenDelta    int
	HasTokenDelta bool
	AutoFixable   bool
	Tags          []string
}

// BreakdownEntry is one contributor's token/character attribution.
type BreakdownEntry struct {
	Key         string
	Label       string
	URI         string
	Kind        string
	Path        string
	Tab         int
	HasTab      bool
	Tokens      int
	Chars       int
	Occurrences int
	AnchorURI   string
	AnchorSpan  source.Span
}

// Unit is an immutable analyzed compilation/budget unit.
type Unit struct {
	RootURI       string
	RootPath      string
	Kind          UnitKind
	Name          string
	Config        config.Config
	Cart          *cart.Cart
	Assembled     *assembly.Assembled
	Tree          *parser.Tree
	Tokens        counting.TokenCount
	Chars         int
	Diagnostics   []Diagnostic
	Breakdown     []BreakdownEntry
	HasBudget     bool
	AnchorSpan    source.Span // origin byte span of the budget anchor line
	IncludedURIs  []string
	OriginSources map[string][]byte
	ContentHashes map[string]string
	Symbols       *SymbolIndex
	TypeInfo      *types.Result
	TypeEnv       *types.Env
	LintContext   *lint.Context
	LintFixAll    map[string]*lint.Fix
}

// Options carries optional ambient context (meta files) for analysis.
type Options struct {
	MetaEnv *types.Env
}

// DiagnosticsForURI returns diagnostics anchored in the given origin URI.
func (u *Unit) DiagnosticsForURI(uri string) []Diagnostic {
	if u == nil {
		return nil
	}
	var out []Diagnostic
	for _, d := range u.Diagnostics {
		if d.URI == uri {
			out = append(out, d)
		}
	}
	return out
}

// BudgetLensTitle formats the cart/standalone budget lens title.
func (u *Unit) BudgetLensTitle() string {
	if u == nil || !u.HasBudget {
		return ""
	}
	left := func(used, limit int) string {
		if used > limit {
			return formatOver(used - limit)
		}
		return formatLeft(limit - used)
	}
	return "Tokens: " + itoa(u.Tokens.Total) + " / " + itoa(counting.TokenLimit) + " " + left(u.Tokens.Total, counting.TokenLimit) +
		"   Characters: " + itoa(u.Chars) + " / " + itoa(counting.CharLimit) + " " + left(u.Chars, counting.CharLimit)
}

func markdownText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\\", "\\\\")
	replacer := strings.NewReplacer(
		"#", "\\#", "*", "\\*", "_", "\\_", "`", "\\`",
		"[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>",
	)
	return replacer.Replace(s)
}

func markdownCell(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\\", "\\\\")
	return strings.ReplaceAll(s, "|", "\\|")
}

// HoverMarkdown formats the budget anchor hover breakdown.
func (u *Unit) HoverMarkdown() string {
	if u == nil || !u.HasBudget {
		return ""
	}
	status := func(used, limit int) string {
		if used > limit {
			return "+" + itoa(used-limit) + " over"
		}
		return itoa(limit-used) + " left"
	}
	out := "## PICO-8 cart budget — " + markdownText(u.Name) + "\n\n"
	out += "Tokens: " + itoa(u.Tokens.Total) + " / " + itoa(counting.TokenLimit) + " (" + status(u.Tokens.Total, counting.TokenLimit) + ")\n\n"
	out += "Characters: " + itoa(u.Chars) + " / " + itoa(counting.CharLimit) + " (" + status(u.Chars, counting.CharLimit) + ")\n\n"
	out += "| Contributor | Kind | Tokens | Characters |\n"
	out += "| --- | --- | ---: | ---: |\n"
	for _, e := range u.Breakdown {
		out += "| " + markdownCell(e.Label) + " | " + markdownCell(e.Kind) + " | " + itoa(e.Tokens) + " | " + itoa(e.Chars) + " |\n"
	}
	out += "| Total |  | " + itoa(u.Tokens.Total) + " | " + itoa(u.Chars) + " |\n\n"
	out += "Warning threshold: " + itoa(u.Config.Budget.WarningThreshold) + "%\n"
	return out
}
