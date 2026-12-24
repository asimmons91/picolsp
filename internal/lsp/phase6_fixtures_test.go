package lsp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/source"
)

var lspFixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type lspFixtureMeta struct {
	SchemaVersion int            `json:"schemaVersion"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Tags          []string       `json:"tags"`
	Expected      map[string]any `json:"expected"`
	Notes         string         `json:"notes"`
}

func loadLSPFixtureMeta(t *testing.T, dir, slug string) lspFixtureMeta {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta lspFixtureMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	if meta.SchemaVersion != 1 || meta.Name != slug || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" || meta.Expected == nil {
		t.Fatalf("%s: incomplete fixture metadata", slug)
	}
	if !lspFixtureSlugRE.MatchString(meta.Name) {
		t.Fatalf("%s: bad slug", meta.Name)
	}
	for _, tag := range meta.Tags {
		if !lspFixtureSlugRE.MatchString(tag) {
			t.Fatalf("%s: bad tag %q", slug, tag)
		}
	}
	return meta
}

type fixtureFormatOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

type goldenActionEdit struct {
	StartLine      uint32 `json:"startLine"`
	StartCharacter uint32 `json:"startCharacter"`
	EndLine        uint32 `json:"endLine"`
	EndCharacter   uint32 `json:"endCharacter"`
	NewText        string `json:"newText"`
}

type goldenAction struct {
	Title          string             `json:"title"`
	Kind           string             `json:"kind"`
	IsPreferred    *bool              `json:"isPreferred,omitempty"`
	DiagnosticCode string             `json:"diagnosticCode"`
	Edits          []goldenActionEdit `json:"edits"`
}

func collectFixtureActions(t *testing.T, s *testSession, docURI string, diag *protocol.PublishDiagnosticsParams) []goldenAction {
	t.Helper()
	text, _ := os.ReadFile(mustPath(docURI))
	codec := NewPositionCodec(text, EncodingUTF16)
	fullRange := codec.RangeForSpan(0, len(text))
	res, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        fullRange,
		Context: protocol.CodeActionContext{
			Diagnostics: diag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatalf("CodeAction: %v", err)
	}
	out := make([]goldenAction, 0, len(res))
	for _, item := range codeActionsFrom(t, res) {
		ga := goldenAction{Title: item.Title}
		if item.Kind != nil {
			ga.Kind = string(*item.Kind)
		}
		if item.IsPreferred != nil {
			v := *item.IsPreferred
			ga.IsPreferred = &v
		}
		if len(item.Diagnostics) > 0 {
			ga.DiagnosticCode = protocolDiagnosticCodeString(item.Diagnostics[0])
		}
		if lint.IsLintCode(ga.DiagnosticCode) {
			continue
		}
		if item.Edit != nil {
			for _, e := range item.Edit.Changes[uri.URI(docURI)] {
				ga.Edits = append(ga.Edits, goldenActionEdit{
					StartLine: e.Range.Start.Line, StartCharacter: e.Range.Start.Character,
					EndLine: e.Range.End.Line, EndCharacter: e.Range.End.Character,
					NewText: e.NewText,
				})
			}
		}
		if ga.Edits == nil {
			ga.Edits = []goldenActionEdit{}
		}
		out = append(out, ga)
	}
	return out
}

func mustPath(docURI string) string {
	p, _ := source.URIToPath(docURI)
	return p
}

func TestPhase6CodeActionFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "code-actions")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir, err := filepath.Abs(filepath.Join(base, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		meta := loadLSPFixtureMeta(t, dir, entry.Name())
		goldenName, ok := meta.Expected["actions"].(string)
		if !ok {
			t.Fatalf("%s: expected.actions missing", entry.Name())
		}
		checked++
		mainPath := filepath.Join(dir, "main.lua")
		lang := "pico8-lua"
		if _, err := os.Stat(mainPath); err != nil {
			mainPath = filepath.Join(dir, "main.p8")
			lang = "pico8"
		}
		data, err := os.ReadFile(mainPath)
		if err != nil {
			t.Fatal(err)
		}
		docURI := source.FileURI(mainPath)
		s := startSession(t)
		s.initialize(dir, nil, false, false, false)
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(docURI), LanguageID: protocol.LanguageKind(lang), Version: 1, Text: string(data),
		}}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiagVersion(docURI, 1)
		got := collectFixtureActions(t, s, docURI, diag)
		if got == nil {
			got = []goldenAction{}
		}
		raw, err := os.ReadFile(filepath.Join(dir, goldenName))
		if err != nil {
			t.Fatal(err)
		}
		var want []goldenAction
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("%s/%s: %v", entry.Name(), goldenName, err)
		}
		if want == nil {
			want = []goldenAction{}
		}
		for i := range want {
			if want[i].Edits == nil {
				want[i].Edits = []goldenActionEdit{}
			}
		}
		if !reflect.DeepEqual(got, want) {
			gb, _ := json.MarshalIndent(got, "", "  ")
			t.Errorf("%s code actions mismatch:\ngot  %s\nwant %s", entry.Name(), gb, raw)
		}
		_ = s.close()
	}
	if checked == 0 {
		t.Fatal("no code-action fixtures found")
	}
}

func TestPhase6ByteInvariantFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "byte-invariants")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir, err := filepath.Abs(filepath.Join(base, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		meta := loadLSPFixtureMeta(t, dir, entry.Name())
		checked++
		formattedGolden, ok1 := meta.Expected["formatted"].(string)
		suppressedGolden, ok2 := meta.Expected["suppressed"].(string)
		if !ok1 || !ok2 {
			t.Fatalf("%s: expected.formatted/suppressed missing", entry.Name())
		}
		options := fixtureFormatOptions{}
		if m, ok := meta.Expected["options"].(map[string]any); ok {
			b, _ := json.Marshal(m)
			_ = json.Unmarshal(b, &options)
		}
		mainPath := filepath.Join(dir, "main.p8")
		original, err := os.ReadFile(mainPath)
		if err != nil {
			t.Fatal(err)
		}
		before := append([]byte(nil), original...)
		docURI := source.FileURI(mainPath)
		s := startSession(t)
		s.initialize(dir, nil, false, false, false)
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(docURI), LanguageID: "pico8", Version: 1, Text: string(original),
		}}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiagVersion(docURI, 1)
		// Formatting preserves header and non-code sections.
		edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Options:      protocol.FormattingOptions{TabSize: uint32(options.TabSize), InsertSpaces: options.InsertSpaces},
		})
		if err != nil {
			t.Fatalf("%s: Formatting: %v", entry.Name(), err)
		}
		formatText := applyProtocolEdits(t, string(original), edits, EncodingUTF16)
		formatWant, err := os.ReadFile(filepath.Join(dir, formattedGolden))
		if err != nil {
			t.Fatal(err)
		}
		if formatText != string(formatWant) {
			t.Errorf("%s formatted bytes mismatch:\ngot  %q\nwant %q", entry.Name(), formatText, formatWant)
		}
		if !sameNonCodeCartBytes(original, []byte(formatText)) {
			t.Errorf("%s formatting changed non-code/header bytes", entry.Name())
		}
		if !reflect.DeepEqual(cartLineEndings(original), cartLineEndings([]byte(formatText))) {
			t.Errorf("%s formatting changed line endings", entry.Name())
		}
		// Quick-fix suppression preserves header and non-code sections.
		suppressCode := meta.Expected["suppressCode"].(string)
		actions := codeActionsFrom(t, mustCodeActions(t, s, docURI, diag, original))
		var suppress *protocol.CodeAction
		for _, a := range actions {
			if a.Title == "Suppress "+suppressCode+" with ---@diagnostic" {
				suppress = a
				break
			}
		}
		if suppress == nil {
			t.Fatalf("%s: suppress action for %s missing in %+v", entry.Name(), suppressCode, actions)
		}
		suppressedText := applyCodeAction(t, string(original), suppress, docURI, EncodingUTF16)
		suppressWant, err := os.ReadFile(filepath.Join(dir, suppressedGolden))
		if err != nil {
			t.Fatal(err)
		}
		if suppressedText != string(suppressWant) {
			t.Errorf("%s suppressed bytes mismatch:\ngot  %q\nwant %q", entry.Name(), suppressedText, suppressWant)
		}
		if !sameNonCodeCartBytes(original, []byte(suppressedText)) {
			t.Errorf("%s quick fix changed non-code/header bytes", entry.Name())
		}
		for _, eol := range cartLineEndings([]byte(suppressedText)) {
			if eol != "\r\n" {
				t.Errorf("%s quick fix changed line ending to %q", entry.Name(), eol)
			}
		}
		if !reflect.DeepEqual(before, original) {
			t.Fatal("fixture input mutated")
		}
		_ = s.close()
	}
	if checked == 0 {
		t.Fatal("no byte-invariant fixtures found")
	}
}

func mustCodeActions(t *testing.T, s *testSession, docURI string, diag *protocol.PublishDiagnosticsParams, text []byte) []protocol.CommandOrCodeAction {
	t.Helper()
	codec := NewPositionCodec(text, EncodingUTF16)
	res, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        codec.RangeForSpan(0, len(text)),
		Context: protocol.CodeActionContext{
			Diagnostics: diag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatalf("CodeAction: %v", err)
	}
	return res
}

func cartLineEndings(text []byte) []string {
	var out []string
	for _, ln := range format.SplitLines(text) {
		if ln.End > ln.ContentEnd {
			out = append(out, string(text[ln.ContentEnd:ln.End]))
		}
	}
	return out
}

func sameNonCodeCartBytes(a, b []byte) bool {
	if !reflect.DeepEqual(cartNonCodeSegments(a), cartNonCodeSegments(b)) {
		return false
	}
	return true
}

// cartNonCodeSegments returns header/version lines and all bytes from the
// first non-__lua__ section delimiter onward, plus line-ending bytes on code
// lines (comparison ignores only editable line content).
func cartNonCodeSegments(text []byte) []string {
	lines := format.SplitLines(text)
	var out []string
	inLua := false
	for _, ln := range lines {
		content := string(text[ln.Start:ln.ContentEnd])
		if strings.HasPrefix(content, "__lua__") {
			if inLua {
				out = append(out, "delimiter:"+content)
			}
			inLua = true
			out = append(out, "lua-delim:"+content)
			continue
		}
		if inLua && strings.HasPrefix(content, "__") && strings.HasSuffix(content, "__") {
			inLua = false
		}
		if !inLua {
			out = append(out, "raw:"+string(text[ln.Start:ln.End]))
		} else if strings.HasPrefix(content, "__lua__") {
			out = append(out, "raw:"+string(text[ln.Start:ln.End]))
		}
	}
	return out
}

func TestPhase6FormattingBudgetRefusalFixture(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "formatting", "budget-refusal"))
	if err != nil {
		t.Fatal(err)
	}
	meta := loadLSPFixtureMeta(t, dir, "budget-refusal")
	wantErr, _ := meta.Expected["error"].(string)
	if wantErr == "" {
		t.Fatal("fixture missing expected error")
	}
	data, err := os.ReadFile(filepath.Join(dir, "main.lua"))
	if err != nil {
		t.Fatal(err)
	}
	docURI := source.FileURI(filepath.Join(dir, "main.lua"))
	s := startSession(t)
	defer s.close()
	s.initialize(dir, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: string(data),
	}}); err != nil {
		t.Fatal(err)
	}
	options := meta.Expected["options"].(map[string]any)
	tabSize := uint32(2)
	insertSpaces := true
	if v, ok := options["tabSize"].(float64); ok {
		tabSize = uint32(v)
	}
	if v, ok := options["insertSpaces"].(bool); ok {
		insertSpaces = v
	}
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	})
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) {
		t.Fatalf("budget-refusal error = %v", err)
	}
	if rpcErr.Message != wantErr {
		t.Fatalf("budget-refusal message = %q, want %q", rpcErr.Message, wantErr)
	}
	if len(edits) != 0 {
		t.Fatalf("budget refusal returned edits: %+v", edits)
	}
}
