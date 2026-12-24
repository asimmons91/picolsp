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
	"github.com/asimmons91/picolsp/internal/source"
)

type checkRelated struct {
	URI     string `json:"uri,omitempty"`
	Message string `json:"message"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

type checkDiagnostic struct {
	Code               string         `json:"code"`
	Severity           string         `json:"severity"`
	Message            string         `json:"message"`
	URI                string         `json:"uri,omitempty"`
	Start              int            `json:"start"`
	End                int            `json:"end"`
	RelatedInformation []checkRelated `json:"relatedInformation,omitempty"`
}

type checkFileResult struct {
	Path        string            `json:"path"`
	Tokens      *int              `json:"tokens,omitempty"`
	Chars       *int              `json:"chars,omitempty"`
	Error       string            `json:"error,omitempty"`
	Diagnostics []checkDiagnostic `json:"diagnostics"`
	Breakdown   []tokenBreakdown  `json:"breakdown,omitempty"`
}

type checkJSONOutput struct {
	SchemaVersion int               `json:"schemaVersion"`
	Files         []checkFileResult `json:"files"`
	Total         tokenTotals       `json:"total"`
}

func runCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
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
			fmt.Fprintf(stderr, "picolsp: unknown option %q for check\n", arg)
			fmt.Fprintln(stderr, "usage: picolsp check [--json] <path...>")
			return 1
		default:
			paths = append(paths, arg)
		}
	}
	if len(paths) == 0 {
		fmt.Fprintln(stderr, "usage: picolsp check [--json] <path...>")
		return 1
	}
	stdinUsed := false
	results := make([]checkFileResult, 0, len(paths))
	var total tokenTotals
	hadIOError := false
	hadDiagError := false
	warnedConfig := map[string]bool{}
	contexts := map[string]*cliConfigContext{}
	lineCache := map[string]source.LineIndex{}

	for _, path := range paths {
		var data []byte
		var err error
		binaryPath := path != "-" && isBinCartPath(path)
		switch {
		case path == "-":
			if stdinUsed {
				err = errors.New("stdin can only be read once")
			} else {
				stdinUsed = true
				data, err = io.ReadAll(stdin)
			}
		case binaryPath:
			fi, statErr := os.Stat(path)
			if statErr != nil {
				err = statErr
			} else if !fi.Mode().IsRegular() {
				err = fmt.Errorf("not a regular file")
			} else if f, openErr := os.Open(path); openErr != nil {
				err = openErr
			} else {
				_ = f.Close()
			}
		default:
			data, err = os.ReadFile(path)
		}
		if err != nil {
			hadIOError = true
			results = append(results, checkFileResult{Path: path, Error: err.Error(), Diagnostics: []checkDiagnostic{}})
			if !asJSON {
				fmt.Fprintf(stderr, "picolsp: %s: %v\n", path, err)
			}
			continue
		}
		var unit *analysis.Unit
		var rootURI string
		switch {
		case binaryPath:
			abs := canonicalCLIPath(path)
			rootURI = source.FileURI(abs)
			unit = analysis.UnsupportedUnit(rootURI, abs)
		case path == "-":
			unit, rootURI = analyzeCLIFile(path, data, assembly.RootStandalone, nil)
		default:
			abs := canonicalCLIPath(path)
			ctx := cachedCLIConfigContext(contexts, abs)
			warnCLIConfig(stderr, ctx.warnings, warnedConfig)
			if ctx.isMetaPath(abs) {
				unit = analyzeCLIMetaFile(ctx, abs, data)
				rootURI = source.FileURI(abs)
			} else if isTextCartPath(path) {
				unit, rootURI = analyzeCLIFile(path, data, assembly.RootCart, ctx)
			} else {
				unit, rootURI = analyzeCLIFile(path, data, assembly.RootStandalone, ctx)
			}
		}
		tokens := unit.Tokens.Total
		chars := unit.Chars
		tokVal, charVal := tokens, chars
		res := checkFileResult{Path: path, Tokens: &tokVal, Chars: &charVal, Diagnostics: []checkDiagnostic{}, Breakdown: breakdownFromUnit(unit)}
		for _, d := range unit.Diagnostics {
			if d.Severity == source.SeverityError {
				hadDiagError = true
			}
			cd := checkDiagnostic{Code: d.Code, Severity: string(d.Severity), Message: d.Message, Start: d.Span.Start, End: d.Span.End}
			if d.URI != rootURI {
				cd.URI = d.URI
			}
			for _, rel := range d.Related {
				cd.RelatedInformation = append(cd.RelatedInformation, checkRelated{
					URI: rel.URI, Message: rel.Message, Start: rel.Span.Start, End: rel.Span.End,
				})
			}
			res.Diagnostics = append(res.Diagnostics, cd)
		}
		results = append(results, res)
		total.Tokens += tokens
		total.Chars += chars
		if !asJSON {
			for _, d := range unit.Diagnostics {
				src, _ := unit.OriginSources[d.URI]
				line, col := cachedLineCol(lineCache, d.URI, src, d.Span.Start)
				display := originDisplayPath(d.URI, path, rootURI)
				if path == "-" && d.URI == rootURI {
					display = "-"
				}
				if _, err := fmt.Fprintf(stdout, "%s:%d:%d: %s %s: %s\n", display, line, col, d.Severity, d.Code, d.Message); err != nil {
					fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
					return 1
				}
			}
		}
	}
	if asJSON {
		out := checkJSONOutput{SchemaVersion: 1, Files: results, Total: total}
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "picolsp: writing JSON output: %v\n", err)
			return 1
		}
	}
	if hadIOError || hadDiagError {
		return 1
	}
	return 0
}
