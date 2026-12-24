package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/counting"
)

func TestRunFormatStdinAndOptions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"-"}, strings.NewReader("local x=1\n"), &stdout, &stderr)
	if code != 0 || stdout.String() != "local x = 1\n" || stderr.Len() != 0 {
		t.Fatalf("stdin format: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--quote-style", "FORCESINGLE", "--line-endings", "windows", "-"}, strings.NewReader("local s=\"x\"\n"), &stdout, &stderr)
	if code != 0 || stdout.String() != "local s = 'x'\r\n" {
		t.Fatalf("aliases: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"-"}, strings.NewReader("local x = 1\n"), &stdout, &stderr)
	if code != 0 || stdout.String() != "local x = 1\n" {
		t.Fatalf("unchanged stdin should still write: code=%d stdout=%q", code, stdout.String())
	}
}

func TestRunFormatCheckOutputFormats(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeCLIFile(t, filepath.Join(dir, "a.lua"), "local x=1\n")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"standard", []string{"format", "--check", "a.lua"}, []string{"Diff in a.lua:", "-local x=1", "+local x = 1"}},
		{"unified", []string{"format", "--check", "--output-format", "unified", "a.lua"}, []string{"--- old", "+++ new", "+local x = 1"}},
		{"summary", []string{"format", "--check", "--output-format", "summary", "a.lua"}, []string{"a.lua\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runIO(tc.args, strings.NewReader(""), &stdout, &stderr)
			if code != 1 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
			for _, w := range tc.want {
				if !strings.Contains(stdout.String(), w) {
					t.Fatalf("stdout %q missing %q", stdout.String(), w)
				}
			}
		})
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"format", "--check", "--output-format", "json", "a.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("json code=%d stderr=%q", code, stderr.String())
	}
	var line formatJSONLine
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &line); err != nil {
		t.Fatalf("json output %q: %v", stdout.String(), err)
	}
	if line.File != "a.lua" || len(line.Mismatches) != 1 ||
		line.Mismatches[0].OriginalStartLine != 0 || line.Mismatches[0].Original != "local x=1" ||
		line.Mismatches[0].Expected != "local x = 1" {
		t.Fatalf("json mismatch = %+v", line)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.lua")); string(data) != "local x=1\n" {
		t.Fatalf("--check modified file: %q", data)
	}
}

func TestRunFormatWritesAndPreservesMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.lua")
	writeCLIFile(t, path, "local x=1\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"format", path}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("format write: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "local x = 1\n" {
		t.Fatalf("written=%q err=%v", data, err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != 0o640 {
			t.Fatalf("mode=%v err=%v", fi.Mode().Perm(), err)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"format", "--check", path}, strings.NewReader(""), &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Fatalf("second check: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRunFormatConfigEditorConfigAndRanges(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	mainPath := filepath.Join(dir, "main.lua")
	writeCLIFile(t, mainPath, "if x then\nlocal s=\"a\"\nlocal y=2\nend\n")
	// EditorConfig is used only when no .picolsp.json exists.
	writeCLIFile(t, filepath.Join(dir, ".editorconfig"), "[*.lua]\nindent_style = tab\nindent_size = 4\npicolsp_quote_style = forcesingle\n")
	var stdout, stderr bytes.Buffer
	if code := runFormat([]string{"main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("editorconfig format: code=%d stderr=%q", code, stderr.String())
	}
	data, _ := os.ReadFile(mainPath)
	want := "if x then\n\tlocal s = 'a'\n\tlocal y = 2\nend\n"
	if string(data) != want {
		t.Fatalf("editorconfig output=%q want=%q", data, want)
	}
	// A .picolsp.json takes precedence over EditorConfig.
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"formatter":{"quoteStyle":"forceDouble","lineEndings":"unix"}}`)
	writeCLIFile(t, mainPath, "if x then\nlocal s='a'\nend\n")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{"main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("config format: code=%d stderr=%q", code, stderr.String())
	}
	data, _ = os.ReadFile(mainPath)
	if want := "if x then\n  local s = \"a\"\nend\n"; string(data) != want {
		t.Fatalf("config output=%q want=%q", data, want)
	}
	// Explicit config overrides discovery.
	cfgPath := filepath.Join(dir, "other.json")
	writeCLIFile(t, cfgPath, `{"formatter":{"quoteStyle":"forceSingle"}}`)
	writeCLIFile(t, mainPath, "local s='a'\nlocal y=1\n")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{"--config-path", cfgPath, "main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("explicit config format: code=%d stderr=%q", code, stderr.String())
	}
	data, _ = os.ReadFile(mainPath)
	if want := "local s = 'a'\nlocal y = 1\n"; string(data) != want {
		t.Fatalf("explicit config output=%q want=%q", data, want)
	}
	// Range bytes select one complete statement only.
	writeCLIFile(t, mainPath, "local x=1\nlocal y=2\n")
	start := len("local x=1\n")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{"--range-start", "10", "main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("range format: code=%d stderr=%q", code, stderr.String())
	}
	data, _ = os.ReadFile(mainPath)
	if want := "local x=1\nlocal y = 2\n"; string(data) != want || start != 10 {
		t.Fatalf("range output=%q want=%q", data, want)
	}
}

func TestRunFormatTraversalGlobsAndIgnores(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeCLIFile(t, filepath.Join(dir, "a.lua"), "local a=1\n")
	writeCLIFile(t, filepath.Join(dir, "b.p8"), "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal b=1\n__gfx__\n  raw  \n")
	writeCLIFile(t, filepath.Join(dir, "ignored.lua"), "local i=1\n")
	writeCLIFile(t, filepath.Join(dir, "sub", "c.lua"), "local c=1\n")
	writeCLIFile(t, filepath.Join(dir, ".hidden.lua"), "local h=1\n")
	writeCLIFile(t, filepath.Join(dir, ".picolspignore"), "ignored.lua\nsub/\n")
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--check", "."}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("traversal check code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "Diff in a.lua:") || !strings.Contains(out, "Diff in b.p8:") {
		t.Fatalf("expected a.lua and b.p8 diffs: %q", out)
	}
	for _, excluded := range []string{"ignored.lua", "c.lua", ".hidden.lua"} {
		if strings.Contains(out, excluded) {
			t.Fatalf("traversal included %q: %q", excluded, out)
		}
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--glob", "**/*.lua", "."}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 || strings.Contains(stdout.String(), "b.p8") || !strings.Contains(stdout.String(), "a.lua") {
		t.Fatalf("glob filter: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--respect-ignores", "ignored.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 {
		t.Fatalf("respect ignores: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--allow-hidden", "."}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 || !strings.Contains(stdout.String(), ".hidden.lua") || strings.Contains(stdout.String(), "c.lua") {
		t.Fatalf("allow hidden: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRunFormatStdinCartAndErrors(t *testing.T) {
	cart := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nlocal x=1\r\n__gfx__\r\n  raw  \r\n"
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--stdin-filepath", "main.p8", "-"}, strings.NewReader(cart), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("stdin cart code=%d stderr=%q", code, stderr.String())
	}
	want := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\nlocal x = 1\r\n__gfx__\r\n  raw  \r\n"
	if stdout.String() != want {
		t.Fatalf("stdin cart output=%q want=%q", stdout.String(), want)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{}, "no files provided"},
		{[]string{"--output-format", "json", "main.lua"}, "requires --check"},
		{[]string{"--column-width", "nope", "main.lua"}, "invalid value"},
		{[]string{"--line-endings"}, "requires a value"},
		{[]string{"--config-path", "missing.json", "main.lua"}, "missing.json"},
	} {
		stdout.Reset()
		stderr.Reset()
		code := runFormat(tc.args, strings.NewReader(""), &stdout, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), tc.want) {
			t.Fatalf("args %v: code=%d stderr=%q, want %q", tc.args, code, stderr.String(), tc.want)
		}
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "main.p8.png")
	writeCLIFile(t, bin, "not a cart")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{bin}, strings.NewReader(""), &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "unsupported binary") {
		t.Fatalf("binary cart: code=%d stderr=%q", code, stderr.String())
	}
	missing := filepath.Join(dir, "missing.lua")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{missing}, strings.NewReader(""), &stdout, &stderr); code != 2 {
		t.Fatalf("missing file: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRunFormatStdinIgnoreAndSearchParents(t *testing.T) {
	dir := t.TempDir()
	writeCLIFile(t, filepath.Join(dir, ".picolspignore"), "ignored.lua\n")
	writeCLIFile(t, filepath.Join(dir, "ignored.lua"), "local x=1\n")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--respect-ignores", "--stdin-filepath", "ignored.lua", "-"}, strings.NewReader("local x=1\n"), &stdout, &stderr)
	if code != 0 || stdout.String() != "local x=1\n" {
		t.Fatalf("ignored stdin: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	// Duplicate stdin is a usage/data error.
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"-", "-"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "stdin can only be read once") {
		t.Fatalf("duplicate stdin: code=%d stderr=%q", code, stderr.String())
	}
	// Parent-directory config search crosses a .git boundary only when enabled.
	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(filepath.Join(inner, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeCLIFile(t, filepath.Join(outer, ".picolsp.json"), `{"formatter":{"quoteStyle":"forceSingle"}}`)
	file := filepath.Join(inner, "main.lua")
	writeCLIFile(t, file, "local s=\"x\"\n")
	t.Chdir(inner)
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{"main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("boundary format: code=%d stderr=%q", code, stderr.String())
	}
	got, _ := os.ReadFile(file)
	if string(got) != "local s = \"x\"\n" {
		t.Fatalf("config above git boundary should not apply: %q", got)
	}
	writeCLIFile(t, file, "local s=\"x\"\n")
	stdout.Reset()
	stderr.Reset()
	if code := runFormat([]string{"--search-parent-directories", "main.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("search parents format: code=%d stderr=%q", code, stderr.String())
	}
	got, _ = os.ReadFile(file)
	if string(got) != "local s = 'x'\n" {
		t.Fatalf("search-parent config not applied: %q", got)
	}
}

func TestRunFormatBudgetRefusal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.lua")
	// Formatting adds two spaces after '=' and pushes chars over the limit.
	content := "local x=1\n--" + strings.Repeat("x", counting.CharLimit-12)
	writeCLIFile(t, path, content)
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{path}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "formatting would exceed PICO-8 character limit") {
		t.Fatalf("budget refusal: code=%d stderr=%q", code, stderr.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != content {
		t.Fatalf("refused file changed: len=%d err=%v", len(data), err)
	}
}
