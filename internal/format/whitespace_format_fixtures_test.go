package format

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/asimmons91/picolsp/internal/counting"
)

var formatFixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type formatFixtureMeta struct {
	SchemaVersion int            `json:"schemaVersion"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Tags          []string       `json:"tags"`
	Expected      map[string]any `json:"expected"`
	Notes         string         `json:"notes"`
}

type fixtureFormatOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

func lineEndings(text []byte) []string {
	var out []string
	for _, ln := range SplitLines(text) {
		if ln.End > ln.ContentEnd {
			out = append(out, string(text[ln.ContentEnd:ln.End]))
		}
	}
	return out
}

func TestWhitespaceFormattingFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "formatting")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			t.Fatal(err)
		}
		var meta formatFixtureMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		if meta.SchemaVersion != 1 || meta.Name != entry.Name() || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" || meta.Expected == nil {
			t.Fatalf("%s: incomplete fixture metadata", entry.Name())
		}
		if !formatFixtureSlugRE.MatchString(meta.Name) {
			t.Fatalf("%s: bad slug", meta.Name)
		}
		for _, tag := range meta.Tags {
			if !formatFixtureSlugRE.MatchString(tag) {
				t.Fatalf("%s: bad tag %q", meta.Name, tag)
			}
		}
		checked++
		opts := fixtureFormatOptions{TabSize: 2, InsertSpaces: true}
		if m, ok := meta.Expected["options"].(map[string]any); ok {
			b, _ := json.Marshal(m)
			if err := json.Unmarshal(b, &opts); err != nil {
				t.Fatalf("%s: options: %v", meta.Name, err)
			}
		}
		mainPath := filepath.Join(dir, "main.lua")
		isCart := false
		if _, err := os.Stat(mainPath); err != nil {
			mainPath = filepath.Join(dir, "main.p8")
			isCart = true
		}
		input, err := os.ReadFile(mainPath)
		if err != nil {
			t.Fatal(err)
		}
		res, err := FormatWhitespaceDocument(input, isCart, Options{TabSize: opts.TabSize, InsertSpaces: opts.InsertSpaces})
		if err != nil {
			t.Fatalf("%s: FormatWhitespaceDocument: %v", meta.Name, err)
		}
		if refused, _ := meta.Expected["refused"].(bool); refused {
			used := counting.CountChars(res.NewText)
			limit := counting.CharLimit
			if v, ok := meta.Expected["charLimit"].(float64); ok {
				limit = int(v)
			}
			if counting.CountChars(input) > limit {
				t.Fatalf("%s: refusal fixture already over limit", meta.Name)
			}
			if used <= limit {
				t.Fatalf("%s: refusal fixture formatted chars %d <= limit %d", meta.Name, used, limit)
			}
			wantErr, _ := meta.Expected["error"].(string)
			if got := BudgetError(used, limit).Error(); got != wantErr {
				t.Fatalf("%s: budget error = %q, want %q", meta.Name, got, wantErr)
			}
			continue
		}
		formatted := applyEdits(string(input), res.Edits)
		goldenPath, ok := meta.Expected["formatted"].(string)
		if !ok {
			t.Fatalf("%s: expected.formatted missing", meta.Name)
		}
		wantBytes, err := os.ReadFile(filepath.Join(dir, goldenPath))
		if err != nil {
			t.Fatal(err)
		}
		if formatted != string(wantBytes) {
			t.Errorf("%s formatted mismatch:\ngot  %q\nwant %q", meta.Name, formatted, wantBytes)
		}
		if !reflect.DeepEqual(lineEndings(input), lineEndings([]byte(formatted))) {
			t.Errorf("%s line endings changed: %v -> %v", meta.Name, lineEndings(input), lineEndings([]byte(formatted)))
		}
		if m, ok := meta.Expected["includedFormatting"].(map[string]any); ok {
			for rel, goldenRel := range m {
				gs, ok := goldenRel.(string)
				if !ok {
					t.Fatalf("%s: includedFormatting.%s not string", meta.Name, rel)
				}
				included, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
				if err != nil {
					t.Fatal(err)
				}
				r, err := FormatWhitespaceDocument(included, false, Options{TabSize: opts.TabSize, InsertSpaces: opts.InsertSpaces})
				if err != nil {
					t.Fatalf("%s/%s: %v", meta.Name, rel, err)
				}
				got := applyEdits(string(included), r.Edits)
				want, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(gs)))
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("%s/%s formatted mismatch:\ngot  %q\nwant %q", meta.Name, rel, got, want)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no formatting fixtures found")
	}
}
