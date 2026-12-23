package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokensHumanSingle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unit.lua")
	if err := os.WriteFile(path, []byte("a=1+-2"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"tokens", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("tokens exit code = %d, stderr=%q", code, stderr.String())
	}
	want := path + ": 5 tokens, 6 chars\n"
	if got := stdout.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestTokensHumanMultipleAndStdin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.lua")
	if err := os.WriteFile(path, []byte("print(\"hi\")"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", "-", path}, strings.NewReader("a=1"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("tokens exit code = %d, stderr=%q", code, stderr.String())
	}
	want := "-: 3 tokens, 3 chars\n" + path + ": 3 tokens, 11 chars\ntotal: 6 tokens, 14 chars\n"
	if got := stdout.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestTokensJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.lua")
	if err := os.WriteFile(path, []byte("a=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", "--json", path}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("tokens --json exit code = %d, stderr=%q", code, stderr.String())
	}
	var got struct {
		SchemaVersion int `json:"schemaVersion"`
		Files         []struct {
			Path   string `json:"path"`
			Tokens int    `json:"tokens"`
			Chars  int    `json:"chars"`
		} `json:"files"`
		Total struct {
			Tokens int `json:"tokens"`
			Chars  int `json:"chars"`
		} `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if got.SchemaVersion != 1 || len(got.Files) != 1 || got.Files[0].Path != path ||
		got.Files[0].Tokens != 3 || got.Files[0].Chars != 3 ||
		got.Total.Tokens != 3 || got.Total.Chars != 3 {
		t.Fatalf("unexpected JSON: %+v", got)
	}
}

func TestTokensJSONPerFileErrorContinues(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.lua")
	bad := filepath.Join(dir, "missing.lua")
	if err := os.WriteFile(good, []byte("a=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", "--json", bad, good}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero for per-file read failure")
	}
	var out struct {
		Files []map[string]any `json:"files"`
		Total struct {
			Tokens int `json:"tokens"`
			Chars  int `json:"chars"`
		} `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if len(out.Files) != 2 || out.Files[0]["path"] != bad || out.Files[0]["error"] == nil ||
		out.Files[1]["path"] != good {
		t.Fatalf("unexpected files: %#v", out.Files)
	}
	if out.Total.Tokens != 3 || out.Total.Chars != 3 {
		t.Fatalf("total = %+v, want 3/3", out.Total)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty in JSON mode", stderr.String())
	}
}

func TestTokensJSONZeroValuesAndErrorFieldSchema(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.lua")
	missing := filepath.Join(dir, "missing.lua")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", "--json", empty, missing}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero for per-file read failure")
	}
	var out struct {
		SchemaVersion int                          `json:"schemaVersion"`
		Files         []map[string]json.RawMessage `json:"files"`
		Total         map[string]json.RawMessage   `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if out.SchemaVersion != 1 || len(out.Files) != 2 {
		t.Fatalf("unexpected JSON envelope: %+v", out)
	}
	var gotPath string
	if err := json.Unmarshal(out.Files[0]["path"], &gotPath); err != nil {
		t.Fatalf("files[0].path = %s: %v", out.Files[0]["path"], err)
	}
	if gotPath != empty {
		t.Fatalf("files[0].path = %q, want %q", gotPath, empty)
	}
	if _, ok := out.Files[0]["error"]; ok {
		t.Fatalf("valid file entry unexpectedly has error field: %s", stdout.String())
	}
	for _, key := range []string{"tokens", "chars"} {
		if string(out.Files[0][key]) != "0" {
			t.Fatalf("files[0].%s = %q, want zero value present", key, out.Files[0][key])
		}
		if string(out.Total[key]) != "0" {
			t.Fatalf("total.%s = %q, want zero value present", key, out.Total[key])
		}
	}
	if _, ok := out.Files[1]["error"]; !ok {
		t.Fatalf("error file entry missing error field: %s", stdout.String())
	}
	for _, key := range []string{"tokens", "chars"} {
		if _, ok := out.Files[1][key]; ok {
			t.Fatalf("error file entry unexpectedly has %s field: %s", key, stdout.String())
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty in JSON mode", stderr.String())
	}
}

func TestTokensJSONStdinAndMixedHumanErrors(t *testing.T) {
	t.Run("json stdin", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"tokens", "--json", "-"}, strings.NewReader("a=1"), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
		}
		var out struct {
			Files []struct {
				Path   string `json:"path"`
				Tokens int    `json:"tokens"`
				Chars  int    `json:"chars"`
			} `json:"files"`
			Total struct {
				Tokens int `json:"tokens"`
				Chars  int `json:"chars"`
			} `json:"total"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
		}
		if len(out.Files) != 1 || out.Files[0].Path != "-" || out.Files[0].Tokens != 3 || out.Files[0].Chars != 3 ||
			out.Total.Tokens != 3 || out.Total.Chars != 3 || stderr.Len() != 0 {
			t.Fatalf("unexpected JSON stdin result: %+v stderr=%q", out, stderr.String())
		}
	})
	t.Run("json duplicate stdin error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"tokens", "--json", "-", "-"}, strings.NewReader("a=1"), &stdout, &stderr)
		if code == 0 {
			t.Fatal("exit = 0, want non-zero for duplicate stdin")
		}
		var out struct {
			Files []map[string]json.RawMessage `json:"files"`
			Total struct {
				Tokens int `json:"tokens"`
				Chars  int `json:"chars"`
			} `json:"total"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
		}
		if len(out.Files) != 2 || string(out.Files[0]["tokens"]) != "3" || out.Files[1]["error"] == nil ||
			out.Total.Tokens != 3 || out.Total.Chars != 3 || stderr.Len() != 0 {
			t.Fatalf("unexpected duplicate stdin JSON: %s stderr=%q", stdout.String(), stderr.String())
		}
	})
	t.Run("json stdin read error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"tokens", "--json", "-"}, failingReader{}, &stdout, &stderr)
		if code == 0 {
			t.Fatal("exit = 0, want non-zero for stdin read failure")
		}
		if !strings.Contains(stdout.String(), `"error":"boom read"`) || stderr.Len() != 0 {
			t.Fatalf("stdout=%q stderr=%q, want JSON error without stderr", stdout.String(), stderr.String())
		}
	})
	t.Run("human mixed success and error", func(t *testing.T) {
		dir := t.TempDir()
		good := filepath.Join(dir, "good.lua")
		missing := filepath.Join(dir, "missing.lua")
		if err := os.WriteFile(good, []byte("a=1"), 0o644); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"tokens", good, missing}, strings.NewReader(""), &stdout, &stderr)
		if code == 0 {
			t.Fatal("exit = 0, want non-zero for mixed read failure")
		}
		if !strings.Contains(stdout.String(), good+": 3 tokens, 3 chars\n") ||
			!strings.Contains(stdout.String(), "total: 3 tokens, 3 chars\n") {
			t.Fatalf("stdout = %q, want success line and total", stdout.String())
		}
		if !strings.Contains(stderr.String(), missing) {
			t.Fatalf("stderr = %q, want missing file error", stderr.String())
		}
	})
}

func TestTokensCartAndBinaryPaths(t *testing.T) {
	cart := filepath.Join(t.TempDir(), "main.p8")
	cartData := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1"
	if err := os.WriteFile(cart, []byte(cartData), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"tokens", cart}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("tokens main.p8 exit code = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), cart+": 3 tokens, 3 chars\n") {
		t.Fatalf("tokens main.p8 stdout = %q", stdout.String())
	}
	for _, name := range []string{"main.P8.PNG", "game.p8.rom"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("pico-8 cartridge"), 0o644); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if code := runIO([]string{"tokens", path}, strings.NewReader(""), &stdout, &stderr); code == 0 {
			t.Fatalf("tokens %s exit code = 0, want non-zero", name)
		}
		if stdout.Len() != 0 {
			t.Fatalf("tokens %s stdout = %q, want empty", name, stdout.String())
		}
		if !strings.Contains(stderr.String(), "not supported") {
			t.Fatalf("tokens %s stderr = %q, want unsupported message", name, stderr.String())
		}
	}
}

func TestTokensUsageErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"tokens"}, strings.NewReader(""), &stdout, &stderr); code == 0 {
		t.Fatal("tokens with no paths exit code = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "usage: picolsp tokens") {
		t.Fatalf("stderr = %q, want usage", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"tokens", "--bogus", "x"}, strings.NewReader(""), &stdout, &stderr); code == 0 {
		t.Fatal("tokens with unknown option exit code = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "unknown option") {
		t.Fatalf("stderr = %q, want unknown option diagnostic", stderr.String())
	}
}

func TestTokensEndOfOptionsAndDuplicateStdin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "-unit.lua"), []byte("a=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", "--", "-unit.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("tokens -- -unit.lua exit = %d, stderr=%q", code, stderr.String())
	}
	if got := stdout.String(); got != "-unit.lua: 3 tokens, 3 chars\n" {
		t.Fatalf("stdout = %q", got)
	}
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"tokens", "-", "-"}, strings.NewReader("a=1"), &stdout, &stderr)
	if code == 0 {
		t.Fatal("duplicate stdin exit code = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "stdin") {
		t.Fatalf("stderr = %q, want duplicate stdin error", stderr.String())
	}
}

func TestTokensAllFailingTotalsAndJSONCartError(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"tokens", filepath.Join(dir, "missing1.lua"), filepath.Join(dir, "missing2.lua")}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("all-failing tokens exit code = 0, want non-zero")
	}
	if got := stdout.String(); got != "total: 0 tokens, 0 chars\n" {
		t.Fatalf("stdout = %q, want total line for multiple paths", got)
	}
	if strings.Count(stderr.String(), "picolsp:") != 2 {
		t.Fatalf("stderr = %q, want two file errors", stderr.String())
	}

	cart := filepath.Join(dir, "main.p8.png")
	if err := os.WriteFile(cart, []byte("pico-8 cartridge"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"tokens", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("JSON binary cart error exit code = 0, want non-zero")
	}
	var out struct {
		Files []map[string]any `json:"files"`
		Total struct {
			Tokens int `json:"tokens"`
			Chars  int `json:"chars"`
		} `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if len(out.Files) != 1 || out.Files[0]["error"] == nil {
		t.Fatalf("unexpected JSON files: %#v", out.Files)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty in JSON mode", stderr.String())
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom read") }

type failingWriter struct {
	limit  int
	writes int
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.writes >= w.limit {
		return 0, errors.New("boom write")
	}
	w.writes++
	return len(p), nil
}

func TestTokensIOErrors(t *testing.T) {
	t.Run("stdin read", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"tokens", "-"}, failingReader{}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if !strings.Contains(stderr.String(), "boom read") {
			t.Fatalf("stderr = %q, want read error", stderr.String())
		}
	})
	dir := t.TempDir()
	path := filepath.Join(dir, "a.lua")
	if err := os.WriteFile(path, []byte("a=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Run("human write", func(t *testing.T) {
		var stderr bytes.Buffer
		code := runIO([]string{"tokens", path}, strings.NewReader(""), &failingWriter{limit: 0}, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "writing output") {
			t.Fatalf("exit=%d stderr=%q, want write error", code, stderr.String())
		}
	})
	t.Run("json write", func(t *testing.T) {
		var stderr bytes.Buffer
		code := runIO([]string{"tokens", "--json", path}, strings.NewReader(""), &failingWriter{limit: 0}, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "writing JSON output") {
			t.Fatalf("exit=%d stderr=%q, want JSON write error", code, stderr.String())
		}
	})
	t.Run("totals write", func(t *testing.T) {
		var stderr bytes.Buffer
		// The first two writes are the per-file lines; the third is the total.
		code := runIO([]string{"tokens", path, path}, strings.NewReader(""), &failingWriter{limit: 2}, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "writing output") {
			t.Fatalf("exit=%d stderr=%q, want totals write error", code, stderr.String())
		}
	})
}

func TestTokensCartBreakdownAndDiagnostics(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.p8")
	writeCLIFile(t, main, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\na=1")
	writeCLIFile(t, filepath.Join(dir, "lib.lua"), "b=2\n")
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"tokens", main}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("tokens cart exit=%d stderr=%q", code, stderr.String())
	}
	want := main + ": 6 tokens, 10 chars\n  lib.lua: 3 tokens, 7 chars\n  Tab 1: 3 tokens, 3 chars\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"tokens", "--json", main}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("json exit=%d stderr=%q", code, stderr.String())
	}
	var out struct {
		SchemaVersion int `json:"schemaVersion"`
		Files         []struct {
			Path      string `json:"path"`
			Tokens    int    `json:"tokens"`
			Chars     int    `json:"chars"`
			Breakdown []struct {
				Label  string `json:"label"`
				URI    string `json:"uri"`
				Kind   string `json:"kind"`
				Tab    *int   `json:"tab"`
				Path   string `json:"path"`
				Tokens int    `json:"tokens"`
				Chars  int    `json:"chars"`
			} `json:"breakdown"`
		} `json:"files"`
		Total tokenTotals `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if len(out.Files) != 1 || out.Files[0].Tokens != 6 || out.Files[0].Chars != 10 || out.Total.Tokens != 6 || out.Total.Chars != 10 {
		t.Fatalf("file totals = %+v total=%+v", out.Files, out.Total)
	}
	if len(out.Files[0].Breakdown) != 2 {
		t.Fatalf("breakdown = %+v", out.Files[0].Breakdown)
	}
	fileEntry, tab := out.Files[0].Breakdown[0], out.Files[0].Breakdown[1]
	if tab.Kind != "cart-tab" || tab.Tab == nil || *tab.Tab != 0 || tab.Path != "" || tab.Tokens != 3 || tab.Chars != 3 {
		t.Errorf("tab breakdown = %+v", tab)
	}
	if fileEntry.Kind != "file" || fileEntry.Tab != nil || !strings.HasSuffix(filepath.ToSlash(fileEntry.Path), "/lib.lua") || fileEntry.Tokens != 3 || fileEntry.Chars != 7 {
		t.Errorf("file breakdown = %+v", fileEntry)
	}
	if !strings.Contains(fileEntry.URI, "lib.lua") || stderr.Len() != 0 {
		t.Errorf("file uri=%q stderr=%q", fileEntry.URI, stderr.String())
	}
}

func TestTokensCartDiagnosticsAndExitCodes(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.p8")
	writeCLIFile(t, main, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include missing.lua\na=1")
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"tokens", main}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("tokens include error exit=%d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), main+": 3 tokens, 6 chars\n") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), main+":4:1: error include-not-found:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"tokens", "--json", main}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("JSON include error exit=%d", code)
	}
	var out struct {
		Files []struct {
			Diagnostics []tokenDiagnostic `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Files[0].Diagnostics) != 1 || out.Files[0].Diagnostics[0].Code != "include-not-found" ||
		out.Files[0].Diagnostics[0].Severity != "error" || out.Files[0].Diagnostics[0].Start == 0 || stderr.Len() != 0 {
		t.Fatalf("JSON diagnostics = %+v stderr=%q", out.Files[0].Diagnostics, stderr.String())
	}
	// Structural warnings report in diagnostics but do not fail exit code.
	warn := filepath.Join(dir, "future.p8")
	writeCLIFile(t, warn, "pico-8 cartridge // http://www.pico-8.com\nversion 99\n__lua__\na=1\n")
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"tokens", "--json", warn}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("warning-only cart exit=%d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"code":"cart-future-version"`) || !strings.Contains(stdout.String(), `"severity":"warning"`) {
		t.Fatalf("warning JSON = %s", stdout.String())
	}
}
