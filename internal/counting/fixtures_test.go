package counting

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/lexer"
)

var fixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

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
		if !fixtureSlugRE.MatchString(meta.Name) {
			t.Errorf("%s: fixture slug %q is not lowercase kebab-case", metaPath, meta.Name)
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
		capture, err := os.ReadFile(filepath.Join(dir, "capture.p8"))
		if err != nil {
			t.Errorf("%s: missing capture.p8: %v", meta.Name, err)
		} else {
			wantCapture := append([]byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n"), src...)
			wantCapture = append(wantCapture, '\n')
			if !bytes.Equal(capture, wantCapture) {
				t.Errorf("%s: capture.p8 does not contain the exact main.lua text plus final newline", meta.Name)
			}
		}
		checkRawInfo(t, meta.Name, meta.Expected.RawInfo, meta.Expected.Tokens, meta.Expected.Chars, meta.Expected.Compressed)
	}
}

func validateRawInfo(raw string, tokens, chars, compressed int) error {
	lines := strings.Split(raw, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "file: ") {
		return fmt.Errorf("rawInfo must have 4 INFO lines, got %q", raw)
	}
	re := regexp.MustCompile(`^(tokens|chars|compressed):\s+(\d+) /\s*(\d+)$`)
	want := map[string]int{"tokens": tokens, "chars": chars, "compressed": compressed}
	limits := map[string]int{"tokens": TokenLimit, "chars": CharLimit, "compressed": 15616}
	seen := make(map[string]bool, len(want))
	for _, line := range lines[1:] {
		m := re.FindStringSubmatch(line)
		if m == nil {
			return fmt.Errorf("malformed rawInfo line %q", line)
		}
		key := m[1]
		if seen[key] {
			return fmt.Errorf("duplicate rawInfo line for %s", key)
		}
		seen[key] = true
		got, err := strconv.Atoi(m[2])
		if err != nil {
			return err
		}
		lim, err := strconv.Atoi(m[3])
		if err != nil {
			return err
		}
		if got != want[key] || lim != limits[key] {
			return fmt.Errorf("rawInfo %s = %d/%d, want %d/%d", key, got, lim, want[key], limits[key])
		}
	}
	for _, key := range []string{"tokens", "chars", "compressed"} {
		if !seen[key] {
			return fmt.Errorf("rawInfo missing %s line", key)
		}
	}
	return nil
}

func checkRawInfo(t *testing.T, name, raw string, tokens, chars, compressed int) {
	t.Helper()
	if err := validateRawInfo(raw, tokens, chars, compressed); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func TestValidateRawInfoRequiresEachInfoLineOnce(t *testing.T) {
	valid := "file: main.p8\ntokens: 3 / 8192\nchars: 3 / 65535\ncompressed: 10 / 15616"
	if err := validateRawInfo(valid, 3, 3, 10); err != nil {
		t.Fatalf("valid rawInfo rejected: %v", err)
	}
	duplicate := "file: main.p8\ntokens: 3 / 8192\ntokens: 3 / 8192\ntokens: 3 / 8192"
	if err := validateRawInfo(duplicate, 3, 3, 10); err == nil {
		t.Fatal("duplicate rawInfo lines accepted")
	}
	missingCompressed := "file: main.p8\ntokens: 3 / 8192\nchars: 3 / 65535"
	if err := validateRawInfo(missingCompressed, 3, 3, 10); err == nil {
		t.Fatal("rawInfo missing compressed line accepted")
	}
}

func TestQuirksFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "quirks", "*", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no quirks fixtures found")
	}
	wantBytes := map[string][]byte{
		"loader-crlf":             []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\r\nb=2\r\n"),
		"loader-bare-cr":          []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\rb=2\r"),
		"loader-trailing-newline": []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n\n"),
		"loader-nul":              []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n-- x\x00y\nb=2\n"),
		"id-case":                 []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nFoo=1\n"),
	}
	seen := make(map[string]bool, len(wantBytes))
	for _, metaPath := range paths {
		dir := filepath.Dir(metaPath)
		name := filepath.Base(dir)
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
		if meta.Name != name {
			t.Errorf("%s: name %q does not match directory %q", metaPath, meta.Name, name)
		}
		if !fixtureSlugRE.MatchString(meta.Name) {
			t.Errorf("%s: fixture slug %q is not lowercase kebab-case", metaPath, meta.Name)
		}
		if meta.SchemaVersion != 1 || meta.Pico8.Version != "0.2.7" || meta.Pico8.Build == "" || meta.Pico8.Platform == "" {
			t.Errorf("%s: incomplete provenance metadata", metaPath)
		}
		checkRawInfo(t, meta.Name, meta.Expected.RawInfo, meta.Expected.Tokens, meta.Expected.Chars, meta.Expected.Compressed)
		got, err := os.ReadFile(filepath.Join(dir, "main.p8"))
		if err != nil {
			t.Fatal(err)
		}
		want, ok := wantBytes[name]
		if !ok {
			t.Errorf("%s: no expected raw bytes registered for quirk fixture", name)
			continue
		}
		seen[name] = true
		if !bytes.Equal(got, want) {
			t.Errorf("%s: raw main.p8 bytes changed (got %q, want %q)", name, got, want)
		}
	}
	for name := range wantBytes {
		if !seen[name] {
			t.Errorf("missing quirk fixture %q", name)
		}
	}
}

func TestGitAttributesProtectRawFixtures(t *testing.T) {
	root := filepath.Join("..", "..")
	attrs, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(attrs), "testdata/** -text -whitespace") {
		t.Fatalf(".gitattributes missing raw fixture protection rule: %q", attrs)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		t.Skip("not running inside a git checkout")
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git executable not available")
	}
	paths := []string{
		"testdata/quirks/loader-crlf/main.p8",
		"testdata/quirks/loader-bare-cr/main.p8",
		"testdata/counting/trailing-whitespace/main.lua",
	}
	args := append([]string{"check-attr", "text", "whitespace", "--"}, paths...)
	cmd := exec.Command(gitPath, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git check-attr failed: %v: %s", err, out)
	}
	text := string(out)
	if strings.Count(text, "text: unset") != len(paths) || strings.Count(text, "whitespace: unset") != len(paths) {
		t.Fatalf("git attributes do not disable text/whitespace normalization for all raw fixtures:\n%s", text)
	}
}
