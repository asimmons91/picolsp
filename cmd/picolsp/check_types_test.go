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

func TestCheckGlyphConstants(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "glyphs.lua")
	writeCLIFile(t, good, "btn(⬆️, 0)\nbtnp(🅾️)\nlocal h = ♥ + 1\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", good}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("glyph check exit = %d, stderr=%q stdout=%s", code, stderr.String(), stdout.String())
	}
	if strings.Contains(stdout.String(), "undefined-global") {
		t.Fatalf("glyph check produced undefined-global: %s", stdout.String())
	}
	bad := filepath.Join(dir, "bad_glyph.lua")
	writeCLIFile(t, bad, "x = ○\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", bad}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("unprobed glyph warning check exit = %d, stderr=%q stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "undefined-global") {
		t.Fatalf("unprobed glyph did not warn: %s", stdout.String())
	}
}

func TestCLIConfigUsesOutermostWorkspaceRoot(t *testing.T) {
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

func TestCLIMetaFileCheckedAsStub(t *testing.T) {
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

func TestCLIConfigWarningsPropagate(t *testing.T) {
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

func TestCLISymlinkRootAndMetaFile(t *testing.T) {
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

func TestCLIRootMetaFileCheckedAsStubAndMetaInclude(t *testing.T) {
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

func TestCLIBrokenMetaAndTokensConfigWarning(t *testing.T) {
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

func TestCLIConfigStopsAtGitRoot(t *testing.T) {
	outer := t.TempDir()
	writeCLIFile(t, filepath.Join(outer, ".picolsp.json"), `{"diagnostics":{"severities":{"assign-type-mismatch":"off"}}}`)
	repo := filepath.Join(outer, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cart := filepath.Join(repo, "sub", "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = 1\nx = \"bad\"\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 || !strings.Contains(stdout.String(), "assign-type-mismatch") {
		t.Fatalf("CLI config search escaped git root: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Repo-root config is still honored for files below it.
	writeCLIFile(t, filepath.Join(repo, ".picolsp.json"), `{"diagnostics":{"severities":{"assign-type-mismatch":"off"}}}`)
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || strings.Contains(stdout.String(), "assign-type-mismatch") {
		t.Fatalf("repo-root config not applied: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestCLIMetaDiscoveryFiltersAndSymlinkGuard(t *testing.T) {
	root := t.TempDir()
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua","links/*.lua"],"workspace":{"exclude":["vendor"]}}`)
	writeCLIFile(t, filepath.Join(root, "allowed.meta.lua"), "---@meta\n---@return string\nfunction ok()\nend\n")
	writeCLIFile(t, filepath.Join(root, "vendor", "stub.meta.lua"), "---@meta\n---@return string\nfunction bad()\nend\n")
	writeCLIFile(t, filepath.Join(root, ".hidden", "hidden.meta.lua"), "---@meta\n---@return string\nfunction hidden()\nend\n")
	writeCLIFile(t, filepath.Join(root, "real", "real.lua"), "function helper() return 1 end\n")
	writeCLIFile(t, filepath.Join(root, "main.p8"), "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n")
	link := filepath.Join(root, "links", "linked.meta.lua")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "real", "real.lua"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ctx := newCLIConfigContext(filepath.Join(root, "main.p8"))
	joined := strings.Join(ctx.metaPaths, ",")
	if !strings.Contains(joined, "allowed.meta.lua") || !strings.Contains(joined, "linked.meta.lua") {
		t.Fatalf("expected meta paths missing: %v", ctx.metaPaths)
	}
	if strings.Contains(joined, "vendor") || strings.Contains(joined, ".hidden") {
		t.Fatalf("excluded/hidden meta path discovered: %v", ctx.metaPaths)
	}
	// Vendor stub is excluded from metaFiles, so it is checked as ordinary Lua.
	var stdout, stderr bytes.Buffer
	vendorStub := filepath.Join(root, "vendor", "stub.meta.lua")
	code := runIO([]string{"check", "--json", vendorStub}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 || !strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("excluded vendor meta treated as stub: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Allowed configured stub is validated without body checks.
	stdout.Reset()
	stderr.Reset()
	allowed := filepath.Join(root, "allowed.meta.lua")
	code = runIO([]string{"check", "--json", allowed}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("allowed meta stub body checked: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Symlink-shaped include alias to a configured meta target is rejected.
	cart := filepath.Join(root, "include.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include real/real.lua\nlocal x = 1\n")
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 || !strings.Contains(stdout.String(), "include-unsupported") {
		t.Fatalf("symlink meta include not rejected: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "function helper") {
		t.Fatalf("meta body in CLI output: %s", stdout.String())
	}
}

func TestCLIConfigEffectiveWarnings(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".picolsp.json")
	writeCLIFile(t, cfgPath, `{"bogus":true}`)
	cart := filepath.Join(dir, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n")
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", cart}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("valid config warning changed exit: %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), cfgPath) || !strings.Contains(stderr.String(), `unknown configuration key "bogus"`) {
		t.Fatalf("effective config warning not propagated: %q", stderr.String())
	}
}

func TestCLISymlinkMetaIdentity(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	writeCLIFile(t, filepath.Join(realDir, "real.lua"), "---@meta\n---@return string\nfunction stub()\nend\n")
	alias := filepath.Join(root, "alias.lua")
	if err := os.Symlink(filepath.Join(realDir, "real.lua"), alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	cart := filepath.Join(root, "main.p8")
	writeCLIFile(t, cart, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n")
	// Configure the real path, check through the symlink alias.
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["real/real.lua"]}`)
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", alias}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("symlink alias to configured meta checked as ordinary Lua: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Configure the symlink path, check the resolved target.
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["alias.lua"]}`)
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"check", "--json", filepath.Join(realDir, "real.lua")}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 || strings.Contains(stdout.String(), "return-type-mismatch") {
		t.Fatalf("resolved target of symlink-configured meta checked as ordinary Lua: code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestCLISymlinkMetaDiagnosticRemap(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	realPath := filepath.Join(realDir, "real.lua")
	writeCLIFile(t, realPath, "---@meta\n---@param x\nfunction f(x) end\n")
	alias := filepath.Join(root, "alias.lua")
	if err := os.Symlink(realPath, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeCLIFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["alias.lua"]}`)
	var stdout, stderr bytes.Buffer
	code := runIO([]string{"check", "--json", realPath}, strings.NewReader(""), &stdout, &stderr)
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
		t.Fatalf("symlink-meta malformed diagnostic dropped (exit=%d): %s stderr=%s", code, stdout.String(), stderr.String())
	}
}
