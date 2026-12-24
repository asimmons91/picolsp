package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

type tokenBreakdown struct {
	Label  string `json:"label"`
	URI    string `json:"uri"`
	Kind   string `json:"kind"`
	Tab    *int   `json:"tab,omitempty"`
	Tokens int    `json:"tokens"`
	Chars  int    `json:"chars"`
	Path   string `json:"path,omitempty"`
}

type tokenDiagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	URI      string `json:"uri,omitempty"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

type tokenFileResult struct {
	Path        string            `json:"path"`
	Tokens      *int              `json:"tokens,omitempty"`
	Chars       *int              `json:"chars,omitempty"`
	Error       string            `json:"error,omitempty"`
	Breakdown   []tokenBreakdown  `json:"breakdown,omitempty"`
	Diagnostics []tokenDiagnostic `json:"diagnostics,omitempty"`
}

type tokenTotals struct {
	Tokens int `json:"tokens"`
	Chars  int `json:"chars"`
}

type tokenJSONOutput struct {
	SchemaVersion int               `json:"schemaVersion"`
	Files         []tokenFileResult `json:"files"`
	Total         tokenTotals       `json:"total"`
}

func runTokens(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	asJSON := false
	endOptions := false
	var paths []string
	for _, arg := range args {
		if endOptions {
			paths = append(paths, arg)
			continue
		}
		switch {
		case arg == "--":
			endOptions = true
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			fmt.Fprintf(stderr, "picolsp: unknown option %q for tokens\n", arg)
			fmt.Fprintln(stderr, "usage: picolsp tokens [--json] <path...>")
			return 1
		default:
			paths = append(paths, arg)
		}
	}
	if len(paths) == 0 {
		fmt.Fprintln(stderr, "usage: picolsp tokens [--json] <path...>")
		return 1
	}

	stdinUsed := false
	results := make([]tokenFileResult, 0, len(paths))
	var total tokenTotals
	hadError := false
	hadDiagError := false
	warnedConfig := map[string]bool{}
	contexts := map[string]*cliConfigContext{}

	for _, path := range paths {
		var data []byte
		var err error
		switch {
		case path == "-":
			if stdinUsed {
				err = errors.New("stdin can only be read once")
			} else {
				stdinUsed = true
				data, err = io.ReadAll(stdin)
			}
		case isBinCartPath(path):
			err = fmt.Errorf("cart-aware counting supports text .p8 cartridges only; %s is not supported", path)
		default:
			data, err = os.ReadFile(path)
		}
		if err != nil {
			hadError = true
			results = append(results, tokenFileResult{Path: path, Error: err.Error()})
			if !asJSON {
				fmt.Fprintf(stderr, "picolsp: %s: %v\n", path, err)
			}
			continue
		}
		if path != "-" && isTextCartPath(path) {
			ctx := cachedCLIConfigContext(contexts, canonicalCLIPath(path))
			warnCLIConfig(stderr, ctx.warnings, warnedConfig)
			unit, rootURI := analyzeCLIFile(path, data, assembly.RootCart, ctx)
			tokens := unit.Tokens.Total
			chars := unit.Chars
			tokVal, charVal := tokens, chars
			res := tokenFileResult{Path: path, Tokens: &tokVal, Chars: &charVal}
			res.Breakdown = breakdownFromUnit(unit)
			var diagErr bool
			res.Diagnostics, diagErr = tokenDiagnosticsForUnit(unit, path, rootURI)
			if diagErr {
				hadDiagError = true
			}
			results = append(results, res)
			total.Tokens += tokens
			total.Chars += chars
			if !asJSON {
				if _, err := fmt.Fprintf(stdout, "%s: %d tokens, %d chars\n", path, tokens, chars); err != nil {
					fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
					return 1
				}
				for _, b := range res.Breakdown {
					if _, err := fmt.Fprintf(stdout, "  %s: %d tokens, %d chars\n", b.Label, b.Tokens, b.Chars); err != nil {
						fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
						return 1
					}
				}
				writeTokenDiagnosticsHuman(stderr, unit, path, rootURI)
			}
			continue
		}
		lexed := lexer.Lex(data)
		tokens := counting.CountTokens(lexed.Tokens).Total
		chars := counting.CountChars(data)
		tokVal, charVal := tokens, chars
		results = append(results, tokenFileResult{Path: path, Tokens: &tokVal, Chars: &charVal})
		total.Tokens += tokens
		total.Chars += chars
		if !asJSON {
			if _, err := fmt.Fprintf(stdout, "%s: %d tokens, %d chars\n", path, tokens, chars); err != nil {
				fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
				return 1
			}
		}
	}

	if asJSON {
		out := tokenJSONOutput{SchemaVersion: 1, Files: results, Total: total}
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "picolsp: writing JSON output: %v\n", err)
			return 1
		}
	} else if len(paths) > 1 {
		if _, err := fmt.Fprintf(stdout, "total: %d tokens, %d chars\n", total.Tokens, total.Chars); err != nil {
			fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
			return 1
		}
	}
	if hadError || hadDiagError {
		return 1
	}
	return 0
}

func breakdownFromUnit(unit *analysis.Unit) []tokenBreakdown {
	if unit == nil {
		return nil
	}
	out := make([]tokenBreakdown, 0, len(unit.Breakdown))
	for _, e := range unit.Breakdown {
		entry := tokenBreakdown{Label: e.Label, URI: e.URI, Kind: e.Kind, Tokens: e.Tokens, Chars: e.Chars}
		if e.HasTab {
			tab := e.Tab
			entry.Tab = &tab
		}
		if e.Kind == "file" && e.Path != "" {
			entry.Path = e.Path
		}
		out = append(out, entry)
	}
	return out
}

func reportableTokenDiagnostic(d analysis.Diagnostic) bool {
	return strings.HasPrefix(d.Code, "cart-") || strings.HasPrefix(d.Code, "include-") || d.Code == "unsupported-cart-format"
}

func tokenDiagnosticsForUnit(unit *analysis.Unit, path, rootURI string) ([]tokenDiagnostic, bool) {
	if unit == nil {
		return nil, false
	}
	var out []tokenDiagnostic
	hasError := false
	for _, d := range unit.Diagnostics {
		if !reportableTokenDiagnostic(d) {
			continue
		}
		if d.Severity == source.SeverityError {
			hasError = true
		}
		out = append(out, tokenDiagnostic{
			Code: d.Code, Severity: string(d.Severity), Message: d.Message,
			URI: d.URI, Start: d.Span.Start, End: d.Span.End,
		})
	}
	return out, hasError
}

func writeTokenDiagnosticsHuman(stderr io.Writer, unit *analysis.Unit, rootPath, rootURI string) {
	if unit == nil {
		return
	}
	lineCache := map[string]source.LineIndex{}
	for _, d := range unit.Diagnostics {
		if !reportableTokenDiagnostic(d) {
			continue
		}
		src, _ := unit.OriginSources[d.URI]
		line, col := cachedLineCol(lineCache, d.URI, src, d.Span.Start)
		display := originDisplayPath(d.URI, rootPath, rootURI)
		fmt.Fprintf(stderr, "%s:%d:%d: %s %s: %s\n", display, line, col, d.Severity, d.Code, d.Message)
	}
}

func isCartPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".p8") ||
		strings.HasSuffix(lower, ".p8.png") ||
		strings.HasSuffix(lower, ".p8.rom")
}
