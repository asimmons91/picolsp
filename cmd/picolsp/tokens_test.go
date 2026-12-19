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
	if string(out.Files[0]["path"]) != `"`+empty+`"` {
		t.Fatalf("files[0].path = %s, want %q", out.Files[0]["path"], empty)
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

func TestTokensRejectsCartPaths(t *testing.T) {
	for _, name := range []string{"main.p8", "main.P8.PNG", "game.p8.rom"} {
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
		if !strings.Contains(stderr.String(), "Phase 2") {
			t.Fatalf("tokens %s stderr = %q, want Phase 2 message", name, stderr.String())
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

	cart := filepath.Join(dir, "main.p8")
	if err := os.WriteFile(cart, []byte("pico-8 cartridge"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"tokens", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("JSON cart error exit code = 0, want non-zero")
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
