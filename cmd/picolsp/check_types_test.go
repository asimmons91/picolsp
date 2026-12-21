package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckTypeDiagnosticsAndMetaConfig(t *testing.T) {
	dir := t.TempDir()
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeCLIFile(t, filepath.Join(dir, "game.meta.lua"), `---@meta
---@class Player
---@field hp number
---@param p Player
---@return string
function describe(p) end
`)
	cart := filepath.Join(dir, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@type Player\nlocal p = { hp = 10 }\nlocal text = describe(p)\nlocal bad = text + 1\nlocal missing = p.nope\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit = %d, stderr=%q stdout=%s", code, stderr.String(), stdout.String())
	}
	var out struct {
		Files []struct {
			Diagnostics []struct {
				Code     string `json:"code"`
				Severity string `json:"severity"`
				URI      string `json:"uri"`
			} `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	codes := map[string]string{}
	for _, d := range out.Files[0].Diagnostics {
		codes[d.Code] = d.Severity
	}
	if codes["operator-type-mismatch"] != "error" || codes["unknown-field"] != "warning" {
		t.Fatalf("type diagnostics = %+v", out.Files[0].Diagnostics)
	}
	for _, d := range out.Files[0].Diagnostics {
		if strings.HasSuffix(d.URI, "game.meta.lua") {
			t.Fatalf("meta diagnostic copied onto cart CLI result: %+v", d)
		}
	}
	// Config severity overrides apply to CLI type diagnostics.
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"metaFiles":["*.meta.lua"],"diagnostics":{"severities":{"unknown-field":"off","operator-type-mismatch":"warning"}}}`)
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("warning-only check exit = %d, stderr=%q stdout=%s", code, stderr.String(), stdout.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	foundWarning := false
	for _, d := range out.Files[0].Diagnostics {
		if d.Code == "unknown-field" {
			t.Fatalf("unknown-field not disabled: %+v", d)
		}
		if d.Code == "operator-type-mismatch" && d.Severity == "warning" {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("override diagnostic missing: %+v", out.Files[0].Diagnostics)
	}
	_ = os.Remove(cart)
}

func TestReviewCLIConfigUsesOutermostWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"diagnostics":{"severities":{"assign-type-mismatch":"off"}}}`)
	// A nested config would leave assign-type-mismatch at its error default;
	// the outermost workspace-root config must win and disable it.
	writeCLIFile(t, filepath.Join(root, "sub", ".picolsp.json"), `{}`)
	cart := filepath.Join(root, "sub", "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = 1\nx = \"bad\"\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("workspace-root config not applied: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "assign-type-mismatch") {
		t.Fatalf("root config severity override missing: %s", stdout.String())
	}
}

func TestReviewCLIMetaFileCheckedAsStub(t *testing.T) {
	dir := t.TempDir()
	writeCLIFile(t, filepath.Join(dir, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	stub := filepath.Join(dir, "stub.meta.lua")
	writeCLIFile(t, stub, "---@meta\n---@return string\nfunction f()\nend\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", stub}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("meta stub body checked: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("meta stub emitted body diagnostic: %s", stdout.String())
	}
	bad := filepath.Join(dir, "bad.meta.lua")
	writeCLIFile(t, bad, "---@meta\n---@param x\nfunction f(x) end\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", bad}, strings.NewReader(""), &stdout, &stderr)
	var out struct {
		Files []struct {
			Diagnostics []struct {
				Code string `json:"code"`
			} `json:"diagnostics"`
		} `json:"files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	found := false
	for _, d := range out.Files[0].Diagnostics {
		if d.Code == "malformed-annotation" {
			found = true
		}
	}
	if !found {
		t.Fatalf("configured meta file diagnostics missing (exit=%d): %s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestReviewCLIConfigWarningsPropagate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".picolsp.json")
	writeCLIFile(t, cfgPath, "{invalid")
	cart := filepath.Join(dir, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("invalid config warning changed exit code: %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), cfgPath) || !strings.Contains(stderr.String(), "picolsp:") {
		t.Fatalf("config warning not propagated: stderr=%q", stderr.String())
	}
}

func TestReviewCLISymlinkRootAndMetaFile(t *testing.T) {
	real := t.TempDir()
	writeCLIFile(t, filepath.Join(real, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeCLIFile(t, filepath.Join(real, "game.meta.lua"), "---@meta\n---@class Player\n---@field hp number\n")
	cart := filepath.Join(real, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@type Player\nlocal p = {hp = 1}\nlocal bad = p.nope\n")
	link := filepath.Join(t.TempDir(), "rootlink")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	run := func(path string) string {
		var stdout, stderr bytes.Buffer
		code := runIO([]string{"check", "--json", path}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("check %s exit=%d stdout=%s stderr=%s", path, code, stdout.String(), stderr.String())
		}
		return stdout.String()
	}
	out := run(filepath.Join(link, "main.p8"))
	if !strings.Contains(out, "unknown-field") || !strings.Contains(out, "nope") {
		t.Fatalf("symlink root config/meta not applied: %s", out)
	}
	if strings.Contains(out, "malformed-annotation") {
		t.Fatalf("meta class unresolved through symlink root: %s", out)
	}

	// Symlinked meta file itself.
	root2 := t.TempDir()
	external := filepath.Join(t.TempDir(), "external.meta.lua")
	writeCLIFile(t, external, "---@meta\n---@class SymType\n---@field value number\n")
	if err := os.Symlink(external, filepath.Join(root2, "linked.meta.lua")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeCLIFile(t, filepath.Join(root2, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	cart2 := filepath.Join(root2, "main.p8")
	writeCLIFile(t, cart2, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@type SymType\nlocal s = {value = 1}\nlocal bad = s.other\n")
	out = run(cart2)
	if !strings.Contains(out, "unknown-field") || strings.Contains(out, "malformed-annotation") {
		t.Fatalf("symlink meta class not loaded (want unknown-field only): %s", out)
	}
}

func TestReviewCLIRootMetaFileCheckedAsStubAndMetaInclude(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["meta/*.lua","*.meta.lua"]}`)
	stub := filepath.Join(root, "meta", "a.lua")
	writeCLIFile(t, stub, "---@meta\n---@return string\nfunction f()\nend\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", stub}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("nested configured meta file checked as Lua body: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("meta stub body diagnostic emitted: %s", stdout.String())
	}
	// Standalone Lua uses the root config meta environment.
	solo := filepath.Join(root, "solo.lua")
	writeCLIFile(t, solo, "---@type Player\nlocal p = {hp = 1}\nlocal bad = p.nope\n")
	writeCLIFile(t, filepath.Join(root, "game.meta.lua"), "---@meta\n---@class Player\n---@field hp number\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", solo}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "unknown-field") {
		t.Fatalf("standalone CLI meta context failed: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Meta files can never be included into cart code.
	cart := filepath.Join(root, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include game.meta.lua\nlocal x = 1\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 || !strings.Contains(stdout.String(), "include-unsupported") {
		t.Fatalf("CLI meta include not rejected: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "game.meta.lua\",\"kind\":\"file") {
		t.Fatalf("meta file included in CLI breakdown: %s", stdout.String())
	}
}

func TestReviewCLIBrokenMetaAndTokensConfigWarning(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	meta := filepath.Join(root, "broken.meta.lua")
	writeCLIFile(t, meta, "---@meta\nfunction f(\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", meta}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 || !strings.Contains(stdout.String(), "syntax-error") {
		t.Fatalf("broken meta syntax error missing: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Invalid config warning emitted once for cart tokens command.
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), "{invalid")
	cart := filepath.Join(root, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"tokens", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("tokens invalid config failed: %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Count(stderr.String(), "picolsp:") != 1 {
		t.Fatalf("tokens config warning count = %d stderr=%q", strings.Count(stderr.String(), "picolsp:"), stderr.String())
	}
}
