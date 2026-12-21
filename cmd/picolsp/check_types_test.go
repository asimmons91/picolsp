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
