package editing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/format"
)

type fixturePosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type fixtureEdit struct {
	StartLine      int    `json:"startLine"`
	StartCharacter int    `json:"startCharacter"`
	EndLine        int    `json:"endLine"`
	EndCharacter   int    `json:"endCharacter"`
	NewText        string `json:"newText"`
}

type fixtureExpected struct {
	Status      string          `json:"status"`
	Edits       []fixtureEdit   `json:"edits"`
	Cursor      fixturePosition `json:"cursor"`
	IndentAfter *string         `json:"indentAfter"`
}

type fixtureCase struct {
	Name         string          `json:"name"`
	Tags         []string        `json:"tags"`
	Text         string          `json:"text"`
	Line         int             `json:"line"`
	Character    int             `json:"character"`
	TabSize      int             `json:"tabSize"`
	InsertSpaces bool            `json:"insertSpaces"`
	IsCart       bool            `json:"isCart"`
	Expected     fixtureExpected `json:"expected"`
}

func loadFixtures(t *testing.T) []fixtureCase {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "editing", "enter_cases.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SchemaVersion int           `json:"schemaVersion"`
		Description   string        `json:"description"`
		Cases         []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if fixture.SchemaVersion != 1 || fixture.Description == "" || len(fixture.Cases) == 0 {
		t.Fatalf("incomplete editing fixture file")
	}
	return fixture.Cases
}

func offsetForPosition(t *testing.T, text string, line, char int) int {
	t.Helper()
	lines := format.SplitLines([]byte(text))
	if line < 0 || line >= len(lines) {
		t.Fatalf("line %d out of range for text %q", line, text)
	}
	ln := lines[line]
	if char < 0 || char > ln.ContentEnd-ln.Start {
		t.Fatalf("character %d out of range for line %q", char, string([]byte(text)[ln.Start:ln.ContentEnd]))
	}
	return ln.Start + char
}

func positionForOffset(t *testing.T, text []byte, offset int) fixturePosition {
	t.Helper()
	lines := format.SplitLines(text)
	if offset < 0 || offset > len(text) {
		t.Fatalf("offset %d out of range", offset)
	}
	for i, ln := range lines {
		if offset >= ln.Start && offset <= ln.ContentEnd {
			return fixturePosition{Line: i, Character: offset - ln.Start}
		}
	}
	t.Fatalf("offset %d not in any line content", offset)
	return fixturePosition{}
}

func applyPlan(text []byte, edits []Edit) []byte {
	out := make([]byte, 0, len(text))
	pos := 0
	for _, e := range edits {
		if e.Span.Start < pos || e.Span.End > len(text) || e.Span.Start > e.Span.End {
			panic("invalid edit ordering")
		}
		out = append(out, text[pos:e.Span.Start]...)
		out = append(out, e.NewText...)
		pos = e.Span.End
	}
	out = append(out, text[pos:]...)
	return out
}

func TestEnterFixtures(t *testing.T) {
	for _, tc := range loadFixtures(t) {
		t.Run(tc.Name, func(t *testing.T) {
			text := []byte(tc.Text)
			offset := offsetForPosition(t, tc.Text, tc.Line, tc.Character)
			opts := Options{TabSize: tc.TabSize, InsertSpaces: tc.InsertSpaces}
			plan := PlanEnter(text, tc.IsCart, offset, opts)
			gotStatus := "pass"
			if plan.Apply {
				gotStatus = "apply"
			}
			if gotStatus != tc.Expected.Status {
				t.Fatalf("status = %q, want %q (plan=%+v)", gotStatus, tc.Expected.Status, plan)
			}
			if plan.Apply {
				if len(plan.Edits) != len(tc.Expected.Edits) {
					t.Fatalf("edits = %+v, want %+v", plan.Edits, tc.Expected.Edits)
				}
				for i, want := range tc.Expected.Edits {
					got := plan.Edits[i]
					start := positionForOffset(t, text, got.Span.Start)
					end := positionForOffset(t, text, got.Span.End)
					if start.Line != want.StartLine || start.Character != want.StartCharacter ||
						end.Line != want.EndLine || end.Character != want.EndCharacter || got.NewText != want.NewText {
						t.Fatalf("edit[%d] = %+v (%+v..%+v), want %+v", i, got, start, end, want)
					}
				}
				post := applyPlan(text, plan.Edits)
				cursor := positionForOffset(t, post, plan.Cursor)
				if cursor != tc.Expected.Cursor {
					t.Fatalf("cursor = %+v, want %+v (post=%q)", cursor, tc.Expected.Cursor, post)
				}
			} else if len(plan.Edits) != 0 || plan.Cursor != 0 {
				t.Fatalf("pass plan has edits/cursor: %+v", plan)
			}
			if tc.Expected.IndentAfter != nil {
				gotIndent, ok := IndentAfterLine(text, tc.IsCart, tc.Line, opts)
				if !ok || gotIndent != *tc.Expected.IndentAfter {
					t.Fatalf("IndentAfterLine = %q,%v want %q,true", gotIndent, ok, *tc.Expected.IndentAfter)
				}
			}
		})
	}
}

func TestPlanEnterPreservesBOM(t *testing.T) {
	bom := "\xef\xbb\xbf"
	for _, tc := range []struct {
		name       string
		text       string
		offset     int
		wantNew    string
		wantIndent string
	}{
		{name: "col0", text: bom + "if x then\n", offset: len(bom) + 9, wantNew: "\n  \nend", wantIndent: "  "},
		{name: "indented", text: bom + "  if x then\n", offset: len(bom) + 11, wantNew: "\n    \n  end", wantIndent: "    "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := []byte(tc.text)
			plan := PlanEnter(text, false, tc.offset, Options{TabSize: 2, InsertSpaces: true})
			if !plan.Apply || len(plan.Edits) != 1 || plan.Edits[0].NewText != tc.wantNew {
				t.Fatalf("plan = %+v, want edit %q", plan, tc.wantNew)
			}
			if plan.Edits[0].Span.Start != tc.offset || plan.Edits[0].Span.End != len(tc.text)-1 {
				t.Fatalf("edit span = %+v", plan.Edits[0].Span)
			}
			gotIndent, ok := IndentAfterLine(text, false, 0, Options{TabSize: 2, InsertSpaces: true})
			if !ok || gotIndent != tc.wantIndent {
				t.Fatalf("IndentAfterLine = %q,%v want %q,true", gotIndent, ok, tc.wantIndent)
			}
		})
	}
}

func TestPlanEnterMalformedInputsAndBounds(t *testing.T) {
	for _, src := range []string{
		"",
		"\xef\xbb\xbfif x then",
		"if (x) print(\"then\")",
		"if x then\r\n",
		"function f(a,\n b)",
		"if (true) for i=1,2 do a=1 end",
		"if (true) do a=1 end",
	} {
		text := []byte(src)
		for _, off := range []int{-1, 0, len(text), len(text) + 1} {
			_ = PlanEnter(text, strings.Contains(src, "\r"), off, Options{TabSize: 64})
		}
	}
	// Inputs must not panic on arbitrary bytes or options.
	raw := []byte{0xff, 0x00, 0xfe, '\n', 'i', 'f'}
	PlanEnter(raw, true, len(raw), Options{})
	PlanEnter(raw, false, 0, Options{TabSize: -1, InsertSpaces: false})
}

func FuzzPlanEnter(f *testing.F) {
	if raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "editing", "enter_cases.json")); err == nil {
		var fixture struct {
			Cases []fixtureCase `json:"cases"`
		}
		if json.Unmarshal(raw, &fixture) == nil {
			for _, tc := range fixture.Cases {
				f.Add([]byte(tc.Text), tc.IsCart, tc.Line, tc.Character, tc.TabSize, tc.InsertSpaces)
			}
		}
	}
	f.Add([]byte("if x then\n"), false, 0, 9, 2, true)
	f.Fuzz(func(t *testing.T, text []byte, isCart bool, line, char, tabSize int, insertSpaces bool) {
		lines := format.SplitLines(text)
		if len(lines) == 0 || line < 0 || line >= len(lines) {
			return
		}
		ln := lines[line]
		if char < 0 || char > ln.ContentEnd-ln.Start {
			return
		}
		_ = PlanEnter(text, isCart, ln.Start+char, Options{TabSize: tabSize, InsertSpaces: insertSpaces})
		_, _ = IndentAfterLine(text, isCart, line, Options{TabSize: tabSize, InsertSpaces: insertSpaces})
	})
}
