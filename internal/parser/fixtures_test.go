package parser

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/lexer"
)

var fixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func TestParserFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "parser", "*", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no parser fixtures found")
	}
	for _, metaPath := range paths {
		dir := filepath.Dir(metaPath)
		var meta struct {
			Name     string `json:"name"`
			Expected struct {
				SyntaxErrors int `json:"syntaxErrors"`
			} `json:"expected"`
		}
		data, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			t.Fatalf("%s: %v", metaPath, err)
		}
		if meta.Name != filepath.Base(dir) {
			t.Errorf("%s: name %q does not match directory %q", metaPath, meta.Name, filepath.Base(dir))
		}
		if !fixtureSlugRE.MatchString(meta.Name) {
			t.Errorf("%s: fixture slug %q is not lowercase kebab-case", metaPath, meta.Name)
		}
		src, err := os.ReadFile(filepath.Join(dir, "main.lua"))
		if err != nil {
			t.Fatal(err)
		}
		if meta.Name == "lexical" && !bytes.Contains(src, []byte{'a', 0xff, 'b'}) {
			t.Errorf("lexical fixture lost its raw 0xFF identifier bytes")
		}
		tree := Parse(src)
		checkTokenMembership(t, tree)
		got := 0
		for _, d := range tree.Diagnostics {
			if d.Code == "syntax-error" && d.Severity == "error" {
				got++
			}
		}
		if got != meta.Expected.SyntaxErrors {
			t.Errorf("%s: syntax errors = %d, want %d; diagnostics: %+v\nsource:\n%s", meta.Name, got, meta.Expected.SyntaxErrors, tree.Diagnostics, src)
		}
		goldenPath := filepath.Join(dir, "diagnostics.golden.json")
		if goldenData, err := os.ReadFile(goldenPath); err == nil {
			var want []struct {
				Code      string `json:"code"`
				Severity  string `json:"severity"`
				SpanStart int    `json:"spanStart"`
				SpanEnd   int    `json:"spanEnd"`
			}
			if err := json.Unmarshal(goldenData, &want); err != nil {
				t.Fatalf("%s: %v", goldenPath, err)
			}
			if len(tree.Diagnostics) != len(want) {
				t.Fatalf("%s: diagnostics count = %d, want %d: %+v", meta.Name, len(tree.Diagnostics), len(want), tree.Diagnostics)
			}
			for i, d := range tree.Diagnostics {
				if string(d.Severity) != want[i].Severity || d.Code != want[i].Code ||
					d.Span.Start != want[i].SpanStart || d.Span.End != want[i].SpanEnd {
					t.Errorf("%s: diagnostic[%d] = {%s %s %d..%d}, want %+v", meta.Name, i, d.Code, d.Severity, d.Span.Start, d.Span.End, want[i])
				}
			}
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestExternalCorpus(t *testing.T) {
	root := os.Getenv("PICOLSP_EXTERNAL_CORPUS")
	if root == "" {
		t.Skip("PICOLSP_EXTERNAL_CORPUS not set")
	}
	count := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".lua") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: read: %v", path, err)
			return nil
		}
		count++
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panic: %v", path, r)
				}
			}()
			lexed := lexer.Lex(src)
			tree := Parse(src)
			_ = counting.CountTokens(lexed.Tokens)
			_ = counting.CountTokens(tree.Tokens)
			_ = counting.CountChars(src)
			if len(tree.Diagnostics) != 0 {
				for _, diag := range tree.Diagnostics {
					t.Errorf("%s: %s at %d..%d: %s", path, diag.Code, diag.Span.Start, diag.Span.End, diag.Message)
				}
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatalf("external corpus %q contained no .lua files", root)
	}
	t.Logf("external corpus files checked: %d", count)
}
