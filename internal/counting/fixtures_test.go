package counting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/lexer"
)

func TestCountingFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "counting", "*", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no counting fixtures found")
	}
	for _, metaPath := range paths {
		dir := filepath.Dir(metaPath)
		var meta struct {
			SchemaVersion int    `json:"schemaVersion"`
			Name          string `json:"name"`
			Pico8         struct {
				Version  string `json:"version"`
				Build    string `json:"build"`
				Platform string `json:"platform"`
			} `json:"pico8"`
			Expected struct {
				Tokens     int    `json:"tokens"`
				Chars      int    `json:"chars"`
				Compressed int    `json:"compressed"`
				RawInfo    string `json:"rawInfo"`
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
		src, err := os.ReadFile(filepath.Join(dir, "main.lua"))
		if err != nil {
			t.Fatal(err)
		}
		gotTokens := CountTokens(lexer.Lex(src).Tokens).Total
		gotChars := CountChars(src)
		if gotTokens != meta.Expected.Tokens {
			t.Errorf("%s: tokens = %d, want %d", meta.Name, gotTokens, meta.Expected.Tokens)
		}
		if gotChars != meta.Expected.Chars {
			t.Errorf("%s: chars = %d, want %d", meta.Name, gotChars, meta.Expected.Chars)
		}
		if strings.HasSuffix(string(src), "\n") {
			t.Errorf("%s: counting fixture main.lua must not end with a newline (capture parity)", meta.Name)
		}
		if meta.SchemaVersion != 1 || meta.Pico8.Version != "0.2.7" || meta.Pico8.Build == "" || meta.Pico8.Platform == "" {
			t.Errorf("%s: incomplete provenance metadata", meta.Name)
		}
		if _, err := os.Stat(filepath.Join(dir, "capture.p8")); err != nil {
			t.Errorf("%s: missing capture.p8: %v", meta.Name, err)
		}
		checkRawInfo(t, meta.Name, meta.Expected.RawInfo, meta.Expected.Tokens, meta.Expected.Chars, meta.Expected.Compressed)
	}
}

func checkRawInfo(t *testing.T, name, raw string, tokens, chars, compressed int) {
	t.Helper()
	lines := strings.Split(raw, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "file: ") {
		t.Fatalf("%s: rawInfo must have 4 INFO lines, got %q", name, raw)
	}
	re := regexp.MustCompile(`^(tokens|chars|compressed):\s+(\d+) /\s*(\d+)$`)
	want := map[string]int{"tokens": tokens, "chars": chars, "compressed": compressed}
	limits := map[string]int{"tokens": TokenLimit, "chars": CharLimit, "compressed": 15616}
	for _, line := range lines[1:] {
		m := re.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("%s: malformed rawInfo line %q", name, line)
		}
		got, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		lim, err := strconv.Atoi(m[3])
		if err != nil {
			t.Fatal(err)
		}
		if got != want[m[1]] || lim != limits[m[1]] {
			t.Errorf("%s: rawInfo %s = %d/%d, want %d/%d", name, m[1], got, lim, want[m[1]], limits[m[1]])
		}
	}
}
