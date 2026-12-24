package analysis

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestFalsePositiveCorpusValidFixtures(t *testing.T) {
	categories := []string{"carts", "includes"}
	checked := 0
	for _, category := range categories {
		root := filepath.Join("..", "..", "testdata", category)
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dir := filepath.Join(root, entry.Name())
			goldenPath := filepath.Join(dir, "diagnostics.golden.json")
			goldenRaw, err := os.ReadFile(goldenPath)
			if err != nil {
				continue
			}
			var golden []map[string]any
			if err := json.Unmarshal(goldenRaw, &golden); err != nil {
				t.Fatalf("%s: %v", goldenPath, err)
			}
			if len(golden) != 0 {
				continue
			}
			absDir, _ := filepath.Abs(dir)
			mainPath := filepath.Join(absDir, "main.p8")
			kind := assembly.RootCart
			if _, err := os.Stat(mainPath); err != nil {
				mainPath = filepath.Join(absDir, "main.lua")
				kind = assembly.RootStandalone
			}
			data, err := os.ReadFile(mainPath)
			if err != nil {
				t.Fatal(err)
			}
			unit := Analyze(assembly.Root{
				Kind: kind, URI: source.FileURI(mainPath), Path: mainPath, Data: data,
			}, assembly.OSResolver{}, testConfigNoLint())
			checked++
			if len(unit.Diagnostics) != 0 {
				t.Errorf("%s/%s: false-positive diagnostics on valid fixture: %+v", category, entry.Name(), unit.Diagnostics)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no valid corpus fixtures found")
	}
}

func TestFalsePositiveDynamicPatterns(t *testing.T) {
	code := `function _init()
  local t = {}
  for i = 1, 10 do
    t[i] = { value = i }
  end
  for k, v in pairs(t) do
    if v and v.value then
      print(v.value)
    end
  end
  local mt = { __index = function(tbl, key) return rawget(tbl, key) end }
  local obj = setmetatable({ x = 1 }, mt)
  local dyn = obj.unknown
  rawset(obj, "extra", 2)
  obj.other = 3
  local y = obj.other + 1
end

function _update()
  local n = 0
  while n < 5 do
    n += 1
  end
  if (n > 0) ? "ok"
end

function _draw()
  cls()
  local s = "score: "
  print(s .. 12, 4, 4, 7)
end
`
	path := "/cart/dynamic.lua"
	uri := source.FileURI(path)
	u := Analyze(assembly.Root{
		Kind: assembly.RootStandalone, URI: uri, Path: path, Data: []byte(code),
	}, assembly.OSResolver{}, config.Default())
	for _, d := range u.Diagnostics {
		if d.Severity == "error" || d.Code == "undefined-global" {
			t.Errorf("unexpected diagnostic on dynamic PICO-8 pattern: %+v", d)
		}
	}
	// Keep strings import used in case future assertions inspect messages.
	_ = strings.TrimSpace
}
