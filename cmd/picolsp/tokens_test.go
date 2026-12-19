package main

import (
	"bytes"
	"encoding/json"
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
}
