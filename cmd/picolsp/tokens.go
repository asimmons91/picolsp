package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
)

type tokenFileResult struct {
	Path   string `json:"path"`
	Tokens *int   `json:"tokens,omitempty"`
	Chars  *int   `json:"chars,omitempty"`
	Error  string `json:"error,omitempty"`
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
	validCount := 0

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
		case isCartPath(path):
			err = fmt.Errorf("cart-aware counting for .p8 files arrives in Phase 2; pass flat PICO-8 Lua code text")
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
		lexed := lexer.Lex(data)
		tokens := counting.CountTokens(lexed.Tokens).Total
		chars := counting.CountChars(data)
		tokVal, charVal := tokens, chars
		results = append(results, tokenFileResult{Path: path, Tokens: &tokVal, Chars: &charVal})
		total.Tokens += tokens
		total.Chars += chars
		validCount++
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
	} else if len(paths) > 1 && validCount > 0 {
		if _, err := fmt.Fprintf(stdout, "total: %d tokens, %d chars\n", total.Tokens, total.Chars); err != nil {
			fmt.Fprintf(stderr, "picolsp: writing output: %v\n", err)
			return 1
		}
	}
	if hadError {
		return 1
	}
	return 0
}

func isCartPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".p8") ||
		strings.HasSuffix(lower, ".p8.png") ||
		strings.HasSuffix(lower, ".p8.rom")
}
