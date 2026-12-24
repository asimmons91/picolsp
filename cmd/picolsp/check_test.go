package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCLIFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFlatAndCartHumanAndJSON(t *testing.T) {
	dir := t.TempDir()
	lua := filepath.Join(dir, "bad.lua")
	writeCLIFile(t, lua, "if\n")
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check", lua}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("check bad.lua exit = %d, want 1; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), lua+":1:3: error syntax-error:") {
		t.Fatalf("human check output = %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}

	good := filepath.Join(dir, "good.p8")
	writeCLIFile(t, good, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n")
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", good}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("check good.p8 exit = %d, stderr=%q", code, stderr.String())
	}
	var out struct {
		SchemaVersion int `json:"schemaVersion"`
		Files         []struct {
			Path        string `json:"path"`
			Tokens      int    `json:"tokens"`
			Chars       int    `json:"chars"`
			Diagnostics []struct {
				Code     string `json:"code"`
				Severity string `json:"severity"`
				Message  string `json:"message"`
				Start    int    `json:"start"`
				End      int    `json:"end"`
				URI      string `json:"uri"`
			} `json:"diagnostics"`
			Breakdown []struct {
				Label  string `json:"label"`
				Kind   string `json:"kind"`
				Tab    *int   `json:"tab"`
				Tokens int    `json:"tokens"`
				Chars  int    `json:"chars"`
			} `json:"breakdown"`
		} `json:"files"`
		Total tokenTotals `json:"total"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid check JSON: %v\n%s", err, stdout.String())
	}
	if out.SchemaVersion != 1 || len(out.Files) != 1 || out.Files[0].Path != good || out.Files[0].Tokens != 3 || out.Files[0].Chars != 3 ||
		out.Files[0].Diagnostics == nil || len(out.Files[0].Diagnostics) != 0 || out.Total.Tokens != 3 || out.Total.Chars != 3 {
		t.Fatalf("unexpected check JSON: %+v", out)
	}
	if len(out.Files[0].Breakdown) != 1 || out.Files[0].Breakdown[0].Label != "Tab 1" || out.Files[0].Breakdown[0].Tab == nil || *out.Files[0].Breakdown[0].Tab != 0 {
		t.Fatalf("breakdown = %+v", out.Files[0].Breakdown)
	}
	if stderr.Len() != 0 {
		t.Fatalf("JSON stderr = %q", stderr.String())
	}
}

func TestCheckIncludeErrorsAndOriginURIs(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.p8")
	writeCLIFile(t, main, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include missing.lua\n#include lib.lua\na=1")
	lib := filepath.Join(dir, "lib.lua")
	writeCLIFile(t, lib, "#include other.lua\nb=2\n")
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check", main}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("check include errors exit = %d, want 1", code)
	}
	out := stdout.String()
	if !strings.Contains(out, main+":4:1: error include-not-found:") || !strings.Contains(out, "lib.lua:1:1: error include-nested:") {
		t.Fatalf("human output = %q", out)
	}
	if strings.Index(out, "lib.lua:1:1") > strings.Index(out, main+":4:1") {
		t.Fatalf("diagnostics not sorted by origin URI: %q", out)
	}
	// Human line column uses origin bytes and does not print the nested line's
	// suppressed syntax cascade.
	if strings.Count(out, "syntax-error") != 0 {
		t.Fatalf("nested line syntax cascade leaked: %q", out)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", main}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("JSON include errors exit = %d, want 1", code)
	}
	var parsed struct {
		Files []struct {
			Diagnostics []struct {
				Code string `json:"code"`
				URI  string `json:"uri"`
			} `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	diags := parsed.Files[0].Diagnostics
	if len(diags) != 2 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	byCode := map[string]struct {
		Code string `json:"code"`
		URI  string `json:"uri"`
	}{}
	for _, d := range diags {
		byCode[d.Code] = d
	}
	if d := byCode["include-not-found"]; d.URI != "" {
		t.Errorf("root diagnostic = %+v, want no uri (anchored at checked path)", d)
	}
	if d := byCode["include-nested"]; !strings.Contains(d.URI, "lib.lua") {
		t.Errorf("included diagnostic = %+v, want lib.lua uri", d)
	}
}

func TestCheckBinaryAndStdin(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "game.p8.png")
	if err := os.WriteFile(bin, []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check", "--json", bin}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("binary check exit = %d, want 0 for warning only; stderr=%q", code, stderr.String())
	}
	var out struct {
		Files []struct {
			Tokens      *int              `json:"tokens"`
			Chars       *int              `json:"chars"`
			Diagnostics []checkDiagnostic `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Files[0].Tokens == nil || *out.Files[0].Tokens != 0 || len(out.Files[0].Diagnostics) != 1 ||
		out.Files[0].Diagnostics[0].Code != "unsupported-cart-format" || out.Files[0].Diagnostics[0].Severity != "warning" {
		t.Fatalf("binary check = %+v", out)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", bin}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("binary human exit = %d", code)
	}
	if !strings.Contains(stdout.String(), bin+":1:1: warning unsupported-cart-format:") {
		t.Fatalf("binary human output = %q", stdout.String())
	}
	rom := filepath.Join(dir, "game.p8.rom")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", rom}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("rom check exit = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"code":"unsupported-cart-format"`) {
		t.Fatalf("rom check JSON = %s", stdout.String())
	}
	dirPRG := filepath.Join(dir, "dir.p8.png")
	if err := os.Mkdir(dirPRG, 0o755); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", dirPRG}, strings.NewReader(""), &stdout, &stderr); code == 0 {
		t.Fatalf("directory binary check exit = 0, want I/O error exit 1")
	}
	if !strings.Contains(stdout.String(), `"error":`) || strings.Contains(stdout.String(), "unsupported-cart-format") {
		t.Fatalf("directory binary check JSON = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "-"}, strings.NewReader("if"), &stdout, &stderr); code != 1 {
		t.Fatalf("stdin check exit = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "-:1:3: error syntax-error:") {
		t.Fatalf("stdin human output = %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", "-"}, strings.NewReader("a=1"), &stdout, &stderr); code != 0 {
		t.Fatalf("stdin JSON exit = %d", code)
	}
	if !strings.Contains(stdout.String(), `"path":"-"`) || !strings.Contains(stdout.String(), `"tokens":3`) {
		t.Fatalf("stdin JSON = %s", stdout.String())
	}
}

func TestCheckBudgetDiagnosticsAndRelatedInformation(t *testing.T) {
	dir := t.TempDir()
	// 8193 tokens: 2731 lines of a=1 (3 tokens each), within char limit.
	path := filepath.Join(dir, "big.lua")
	var b strings.Builder
	for i := 0; i < 2731; i++ {
		b.WriteString("a=1\n")
	}
	writeCLIFile(t, path, b.String())
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check", "--json", path}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("over-limit check exit = %d, want 1", code)
	}
	var out struct {
		Files []struct {
			Tokens      int               `json:"tokens"`
			Chars       int               `json:"chars"`
			Diagnostics []checkDiagnostic `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Files[0].Tokens != 8193 || out.Files[0].Chars != 10923 {
		t.Fatalf("counts = %d/%d", out.Files[0].Tokens, out.Files[0].Chars)
	}
	var tokenLimit *checkDiagnostic
	for i := range out.Files[0].Diagnostics {
		if out.Files[0].Diagnostics[i].Code == "token-limit" {
			tokenLimit = &out.Files[0].Diagnostics[i]
		}
	}
	if tokenLimit == nil || tokenLimit.Severity != "error" ||
		tokenLimit.Message != "Token limit exceeded: 8193 / 8192 (+1 over)" {
		t.Fatalf("token-limit diagnostic = %+v (all=%+v)", tokenLimit, out.Files[0].Diagnostics)
	}
	if len(tokenLimit.RelatedInformation) != 1 ||
		!strings.Contains(tokenLimit.RelatedInformation[0].Message, "8193 tokens, 10923 characters") ||
		tokenLimit.RelatedInformation[0].Start != 0 || tokenLimit.RelatedInformation[0].End != 3 {
		t.Fatalf("relatedInformation = %+v", tokenLimit.RelatedInformation)
	}
	// Threshold warning only: 2458 lines = 7374 tokens, exit 0.
	thresh := filepath.Join(dir, "warn.lua")
	b.Reset()
	for i := 0; i < 2458; i++ {
		b.WriteString("a=1\n")
	}
	writeCLIFile(t, thresh, b.String())
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", thresh}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("threshold warning check exit = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"code":"token-threshold"`) || !strings.Contains(stdout.String(), `"severity":"warning"`) {
		t.Fatalf("threshold JSON = %s", stdout.String())
	}
}

func TestCheckUsageAndIOErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check"}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "usage: picolsp check") {
		t.Fatalf("check usage exit=%d stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--bogus"}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "unknown option") {
		t.Fatalf("check bad option exit=%d stderr=%q", code, stderr.String())
	}
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.p8")
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", missing}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), missing) {
		t.Fatalf("missing file exit=%d stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", missing}, strings.NewReader(""), &stdout, &stderr); code == 0 || stderr.Len() != 0 {
		t.Fatalf("missing JSON exit=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	var out struct {
		Files []struct {
			Error string `json:"error"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Files[0].Error == "" {
		t.Fatalf("missing JSON = %s (%v)", stdout.String(), err)
	}
	path := filepath.Join(dir, "bad.lua")
	writeCLIFile(t, path, "if")
	var fail failingWriter
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", path}, strings.NewReader(""), &fail, &stderr); code != 1 {
		t.Fatalf("write failure exit=%d", code)
	}
}

func TestCheckLintDiagnosticsAndConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lint.lua")
	writeCLIFile(t, path, "print(1)\n")
	var stdout, stderr bytes.Buffer
	if code := runIO([]string{"check", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("lint check exit = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hint print-shorthand:") || !strings.Contains(stdout.String(), "saves 1 token") {
		t.Fatalf("human lint output = %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("lint JSON exit = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"code":"print-shorthand"`) || !strings.Contains(stdout.String(), `"severity":"hint"`) {
		t.Fatalf("lint JSON output = %s", stdout.String())
	}
	// lint.preset=off disables lint diagnostics from workspace config.
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"lint":{"preset":"off"}}`)
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("lint-off JSON exit = %d", code)
	}
	if strings.Contains(stdout.String(), "print-shorthand") {
		t.Fatalf("lint-off still reported lint: %s", stdout.String())
	}
	// Severity override can enable a strict rule and fail check as error.
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"lint":{"preset":"strict"},"diagnostics":{"severities":{"unscoped-global-write":"error"}}}`)
	writeCLIFile(t, path, "g=1\nprint(g)\n")
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"check", "--json", path}, strings.NewReader(""), &stdout, &stderr); code != 1 {
		t.Fatalf("strict error lint exit = %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"code":"unscoped-global-write"`) || !strings.Contains(stdout.String(), `"severity":"error"`) {
		t.Fatalf("strict lint JSON = %s", stdout.String())
	}
}
