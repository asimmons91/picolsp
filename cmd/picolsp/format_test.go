package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/config"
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

func TestDiffTextLinesCorrectAndBoundedMemory(t *testing.T) {
	mk := func(lines ...string) []textDiffLine {
		out := make([]textDiffLine, len(lines))
		for i, line := range lines {
			out[i] = textDiffLine{full: line, content: line}
		}
		return out
	}
	lcsLen := func(a, b []textDiffLine) int {
		dp := make([][]int, len(a)+1)
		for i := range dp {
			dp[i] = make([]int, len(b)+1)
		}
		for i := 1; i <= len(a); i++ {
			for j := 1; j <= len(b); j++ {
				if a[i-1].full == b[j-1].full {
					dp[i][j] = dp[i-1][j-1] + 1
				} else if dp[i-1][j] > dp[i][j-1] {
					dp[i][j] = dp[i-1][j]
				} else {
					dp[i][j] = dp[i][j-1]
				}
			}
		}
		return dp[len(a)][len(b)]
	}
	lines := []string{"a", "b", "c"}
	for seed := 0; seed < 200; seed++ {
		v := seed
		next := func() string {
			v = (v*1103515245 + 12345) & 0x7fffffff
			return lines[v%len(lines)]
		}
		var as, bs []string
		for i := 0; i < v%7; i++ {
			as = append(as, next())
		}
		for i := 0; i < (v/7)%7; i++ {
			bs = append(bs, next())
		}
		a, b := mk(as...), mk(bs...)
		ops := diffTextLines(a, b)
		var gotA, gotB []string
		changes := 0
		for _, op := range ops {
			switch op.kind {
			case ' ':
				gotA = append(gotA, op.line.full)
				gotB = append(gotB, op.line.full)
			case '-':
				gotA = append(gotA, op.line.full)
				changes++
			case '+':
				gotB = append(gotB, op.line.full)
				changes++
			default:
				t.Fatalf("invalid diff op %q", op.kind)
			}
		}
		if strings.Join(gotA, "\n") != strings.Join(as, "\n") || strings.Join(gotB, "\n") != strings.Join(bs, "\n") {
			t.Fatalf("diff ops do not reconstruct inputs: a=%v b=%v ops=%v", as, bs, ops)
		}
		wantChanges := len(a) + len(b) - 2*lcsLen(a, b)
		if changes != wantChanges {
			t.Fatalf("non-minimal diff for a=%v b=%v: changes=%d want=%d", as, bs, changes, wantChanges)
		}
	}
	// 4000 entirely different lines must not build a quadratic trace.
	var as, bs []string
	for i := 0; i < 4000; i++ {
		as = append(as, fmt.Sprintf("old%04d", i))
		bs = append(bs, fmt.Sprintf("new%04d", i))
	}
	ops := diffTextLines(mk(as...), mk(bs...))
	if len(ops) != 8000 {
		t.Fatalf("large diff returned %d ops, want 8000", len(ops))
	}
}

func TestRunFormatSortRequiresRespectsIgnoreDirectives(t *testing.T) {
	in := "-- picolsp: ignore\nlocal Z=require(\"z\")\nlocal A=require(\"a\")\n"
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--sort-requires", "-"}, strings.NewReader(in), &stdout, &stderr)
	want := "-- picolsp: ignore\nlocal Z=require(\"z\")\nlocal A = require \"a\"\n"
	if code != 0 || stdout.String() != want {
		t.Fatalf("sort requires with ignore: code=%d stdout=%q stderr=%q want=%q", code, stdout.String(), stderr.String(), want)
	}
}

func TestRunFormatStdinFilepathBudgetIncludes(t *testing.T) {
	root := t.TempDir()
	mainPath := filepath.Join(root, "main.p8")
	libPath := filepath.Join(root, "lib.lua")
	mainData := []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x=1\n__gfx__\n")
	writeCLIFile(t, mainPath, string(mainData))
	cfg := config.Default()
	pad := 0
	for i := 0; i < 6; i++ {
		writeCLIFile(t, libPath, "--"+strings.Repeat("x", pad)+"\n")
		_, chars, err := analyzeFormatCounts(mainPath, false, mainData, cfg)
		if err != nil {
			t.Fatalf("analyze counts: %v", err)
		}
		diff := counting.CharLimit - 1 - chars
		if diff == 0 {
			break
		}
		pad += diff
		if pad < 0 {
			pad = 0
		}
	}
	if _, chars, _ := analyzeFormatCounts(mainPath, false, mainData, cfg); chars != counting.CharLimit-1 {
		t.Fatalf("fixture chars = %d, want %d", chars, counting.CharLimit-1)
	}
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--stdin-filepath", mainPath, "-"}, bytes.NewReader(mainData), &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "formatting would exceed PICO-8 character limit") {
		t.Fatalf("stdin-filepath budget: code=%d stderr=%q", code, stderr.String())
	}
}

func TestRunFormatRangeStartPreservesOutsideBytes(t *testing.T) {
	in := "if x then\n\t\tlocal y=2\nend\n"
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--range-start", "11", "--range-end", "20", "-"}, strings.NewReader(in), &stdout, &stderr)
	want := "if x then\n\tlocal y = 2\nend\n"
	if code != 0 || stdout.String() != want {
		t.Fatalf("range clip: code=%d stdout=%q stderr=%q want=%q", code, stdout.String(), stderr.String(), want)
	}
}

func TestRunFormatNestedIgnoreRulesDoNotExcludeOwnDirectory(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeCLIFile(t, filepath.Join(root, "other.lua"), "local x=1\n")
	writeCLIFile(t, filepath.Join(root, "sub", "keep.lua"), "local k=1\n")
	writeCLIFile(t, filepath.Join(root, "sub", "drop.lua"), "local d=1\n")
	writeCLIFile(t, filepath.Join(root, "sub", ".picolspignore"), "*\n!keep.lua\n")
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--check", "--output-format", "summary", "."}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("nested ignore traversal code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "other.lua\n") || !strings.Contains(out, "sub/keep.lua\n") || strings.Contains(out, "drop.lua") {
		t.Fatalf("nested ignore summary = %q", out)
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--respect-ignores", "sub/keep.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 || !strings.Contains(stdout.String(), "Diff in sub/keep.lua:") {
		t.Fatalf("explicit kept file: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--respect-ignores", "sub/drop.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 {
		t.Fatalf("explicit ignored file: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRunFormatEditorConfigUnsetClearsInheritedValues(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeCLIFile(t, filepath.Join(root, "sub", "a.lua"), "if x then\nlocal s='x'\nend\n")
	writeCLIFile(t, filepath.Join(root, ".editorconfig"), "root = true\n\n[*.lua]\nindent_style = tab\nindent_size = 4\npicolsp_quote_style = forcesingle\n")
	writeCLIFile(t, filepath.Join(root, "sub", ".editorconfig"), "[*.lua]\nindent_style = unset\nindent_size = unset\npicolsp_quote_style = unset\n")
	var stdout, stderr bytes.Buffer
	if code := runFormat([]string{"sub/a.lua"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("editorconfig unset format: code=%d stderr=%q", code, stderr.String())
	}
	data, _ := os.ReadFile(filepath.Join(root, "sub", "a.lua"))
	want := "if x then\n  local s = \"x\"\nend\n"
	if string(data) != want {
		t.Fatalf("editorconfig unset output=%q want=%q", data, want)
	}
}

func TestRunFormatExplicitSymlinkDirectory(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeCLIFile(t, filepath.Join(root, "real", "a.lua"), "local x=1\n")
	if err := os.Symlink("real", filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := runFormat([]string{"linkdir"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("symlink dir format: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	data, _ := os.ReadFile(filepath.Join(root, "real", "a.lua"))
	if string(data) != "local x = 1\n" {
		t.Fatalf("symlink dir did not format target: %q", data)
	}
}

func TestRunFormatSymlinkDirectoryUsesLogicalPatterns(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeCLIFile(t, filepath.Join(root, "real", "a.lua"), "local x=1\n")
	if err := os.Symlink("real", filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeCLIFile(t, filepath.Join(root, ".picolspignore"), "linkdir/\n")
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--check", "--respect-ignores", "--output-format", "summary", "linkdir"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 {
		t.Fatalf("logical ignore for symlink dir: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if err := os.Remove(filepath.Join(root, ".picolspignore")); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--glob", "linkdir/**/*.lua", "--output-format", "summary", "linkdir"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 || !strings.Contains(stdout.String(), "linkdir/a.lua") {
		t.Fatalf("logical glob for symlink dir: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--glob", "real/**/*.lua", "linkdir"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || stdout.Len() != 0 {
		t.Fatalf("physical glob should not match logical symlink: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestRunFormatDeduplicatesSymlinkAliases(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeCLIFile(t, filepath.Join(root, "real", "a.lua"), "local x=1\n")
	if err := os.Symlink("real", filepath.Join(root, "link1")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink("real", filepath.Join(root, "link2")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--check", "--output-format", "summary", "link1", "link2"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("alias check code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	lines := strings.Fields(strings.TrimSpace(stdout.String()))
	if len(lines) != 1 || lines[0] != "link1/a.lua" {
		t.Fatalf("alias summary = %q, want single link1/a.lua", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runFormat([]string{"--check", "--output-format", "summary", "link1/a.lua", "real/a.lua"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("explicit alias check code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	lines = strings.Fields(strings.TrimSpace(stdout.String()))
	if len(lines) != 1 || lines[0] != "link1/a.lua" {
		t.Fatalf("explicit alias summary = %q, want single link1/a.lua", stdout.String())
	}
}

func TestRunFormatDeduplicatesDanglingSymlinkAliases(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.lua", filepath.Join(root, "real", "broken.lua")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink("real", filepath.Join(root, "link1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "link2")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runFormat([]string{"--check", "--output-format", "summary", "link1", "link2"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("broken alias code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if strings.Count(stderr.String(), "picolsp:") != 1 || !strings.Contains(stderr.String(), "link1/broken.lua") {
		t.Fatalf("broken alias report = %q, want one link1/broken.lua error", stderr.String())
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
