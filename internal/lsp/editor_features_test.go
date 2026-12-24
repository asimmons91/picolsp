package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPFormattingInertDocumentsReturnNoEdits(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["**/*.lua"]},"workspace":{"exclude":["vendor/**"]}}`)
	vendorPath := filepath.Join(root, "vendor", "x.lua")
	writeTestFile(t, vendorPath, "local x=1\n")
	hiddenPath := filepath.Join(root, ".hidden", "x.lua")
	writeTestFile(t, hiddenPath, "local y=1\n")
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	for _, path := range []string{vendorPath, hiddenPath} {
		docURI := source.FileURI(path)
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(docURI), LanguageID: "lua", Version: 1, Text: "local x=1\n",
		}}); err != nil {
			t.Fatal(err)
		}
		edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
		})
		if err != nil || len(edits) != 0 {
			t.Fatalf("formatting inert %s = %+v, %v", filepath.Base(path), edits, err)
		}
		redits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 0, Character: 9}},
			Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
		})
		if err != nil || len(redits) != 0 {
			t.Fatalf("range formatting inert %s = %+v, %v", filepath.Base(path), redits, err)
		}
	}
	// Unconfigured plain lua is likewise inert.
	plainRoot := t.TempDir()
	plainPath := filepath.Join(plainRoot, "plain.lua")
	writeTestFile(t, plainPath, "local z=1\n")
	s2 := startSession(t)
	defer s2.close()
	s2.initialize(plainRoot, nil, false, false, false)
	plainURI := source.FileURI(plainPath)
	if err := s2.srv.DidOpen(s2.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(plainURI), LanguageID: "lua", Version: 1, Text: "local z=1\n",
	}}); err != nil {
		t.Fatal(err)
	}
	edits, err := s2.srv.Formatting(s2.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(plainURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(edits) != 0 {
		t.Fatalf("formatting plain lua = %+v, %v", edits, err)
	}
	// Configured meta files remain formattable workspace documents.
	metaRoot := t.TempDir()
	writeTestFile(t, filepath.Join(metaRoot, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua"]}`)
	metaPath := filepath.Join(metaRoot, "types.meta.lua")
	metaText := "---@meta\nlocal   Foo={}\n"
	writeTestFile(t, metaPath, metaText)
	s3 := startSession(t)
	defer s3.close()
	s3.initialize(metaRoot, nil, false, false, false)
	metaURI := source.FileURI(metaPath)
	if err := s3.srv.DidOpen(s3.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(metaURI), LanguageID: "lua", Version: 1, Text: metaText,
	}}); err != nil {
		t.Fatal(err)
	}
	metaEdits, err := s3.srv.Formatting(s3.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(metaURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(metaEdits) == 0 {
		t.Fatalf("formatting configured meta file = %+v, %v", metaEdits, err)
	}
	if got := applyProtocolEdits(t, metaText, metaEdits, EncodingUTF16); got != "---@meta\nlocal Foo = {}\n" {
		t.Fatalf("formatted meta file = %q", got)
	}
}

func TestLSPRangeFormattingSkipsNoOpClippedEdits(t *testing.T) {
	root := t.TempDir()
	text := "if x then\n    local y = 2\nend\n"
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	docURI, _ := openLuaDoc(t, s, root, "range.lua", text)
	redits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 1, Character: 4}, End: protocol.Position{Line: 1, Character: 15}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(redits) != 0 {
		t.Fatalf("no-op clipped range edits = %+v, %v", redits, err)
	}
}

func TestLSPFormattingAndRange(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.lua")
	writeTestFile(t, path, "local x=1\nif x then\nlocal y=2+3\nend\n")
	docURI := source.FileURI(path)
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: "local x=1\nif x then\nlocal y=2+3\nend\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatalf("Formatting: %v", err)
	}
	if len(edits) == 0 {
		t.Fatal("no formatting edits")
	}
	text := "local x=1\nif x then\nlocal y=2+3\nend\n"
	got := applyProtocolEdits(t, text, edits, EncodingUTF16)
	want := "local x = 1\nif x then\n  local y = 2 + 3\nend\n"
	if got != want {
		t.Fatalf("formatted = %q, want %q", got, want)
	}
	// A partial statement selection returns no edits.
	redits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 2, Character: 0}, End: protocol.Position{Line: 2, Character: 4}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(redits) != 0 {
		t.Fatalf("partial range produced edits: %+v", redits)
	}
	// Range format only full line 2 statement.
	redits, err = s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 2, Character: 0}, End: protocol.Position{Line: 2, Character: 11}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	got = applyProtocolEdits(t, text, redits, EncodingUTF16)
	want = "local x=1\nif x then\n  local y = 2 + 3\nend\n"
	if got != want {
		t.Fatalf("range formatted = %q, want %q", got, want)
	}
	// Tabs option.
	tedits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 4, InsertSpaces: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	got = applyProtocolEdits(t, text, tedits, EncodingUTF16)
	want = "local x = 1\nif x then\n\tlocal y = 2 + 3\nend\n"
	if got != want {
		t.Fatalf("tab formatted = %q, want %q", got, want)
	}
}

type decodedSemanticToken struct {
	Line, Start, Length uint32
	Type                string
	Modifiers           []string
}

func decodeSemanticTokens(t *testing.T, data []uint32) []decodedSemanticToken {
	t.Helper()
	if len(data)%5 != 0 {
		t.Fatalf("bad semantic token data length %d", len(data))
	}
	var out []decodedSemanticToken
	var line, char uint32
	for i := 0; i < len(data); i += 5 {
		dl, ds, length, typ, mods := data[i], data[i+1], data[i+2], data[i+3], data[i+4]
		if dl != 0 {
			line += dl
			char = ds
		} else {
			char += ds
		}
		if int(typ) >= len(analysis.SemanticTokenTypes) {
			t.Fatalf("bad token type index %d", typ)
		}
		dt := decodedSemanticToken{Line: line, Start: char, Length: length, Type: analysis.SemanticTokenTypes[typ]}
		for mi, name := range analysis.SemanticTokenModifiers {
			if mods&(1<<uint(mi)) != 0 {
				dt.Modifiers = append(dt.Modifiers, name)
			}
		}
		out = append(out, dt)
	}
	return out
}

func TestLSPSemanticTokensInlayFolding(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.lua")
	code := `---@class Player
---@field hp number
local function add(a, b)
  return a + b
end
local x = 1
local p = {hp = 2}
add(x, p.hp)
`
	writeTestFile(t, path, code)
	docURI := source.FileURI(path)
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: code,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)
	st, err := s.srv.SemanticTokensFull(s.ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	if err != nil {
		t.Fatal(err)
	}
	toks := decodeSemanticTokens(t, st.Data)
	if len(toks) == 0 {
		t.Fatal("no semantic tokens")
	}
	findAt := func(line, start uint32) *decodedSemanticToken {
		for i := range toks {
			if toks[i].Line == line && toks[i].Start == start {
				return &toks[i]
			}
		}
		return nil
	}
	// `---@class` starts at line 0 col 0 comment, class name at col 10.
	if tok := findAt(0, 10); tok == nil || tok.Type != "class" {
		t.Fatalf("class token = %+v; all=%+v", tok, toks)
	}
	if tok := findAt(2, 15); tok == nil || tok.Type != "function" {
		// `local function add` => add starts col 15
		t.Fatalf("function token = %+v", tok)
	}
	// Range filters to line 5 only.
	rangeRes, err := s.srv.SemanticTokensRange(s.ctx, &protocol.SemanticTokensRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 5, Character: 0}, End: protocol.Position{Line: 5, Character: 20}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rtoks := decodeSemanticTokens(t, rangeRes.Data)
	if len(rtoks) == 0 {
		t.Fatal("no range semantic tokens")
	}
	for _, tok := range rtoks {
		if tok.Line != 5 {
			t.Fatalf("range token leaked line %d", tok.Line)
		}
	}

	hints, err := s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 8, Character: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hasHint := func(label string, kind protocol.InlayHintKind) *protocol.InlayHint {
		for i := range hints {
			if fmt.Sprint(hints[i].Label) == label && hints[i].Kind == kind {
				return &hints[i]
			}
		}
		return nil
	}
	if hasHint(": number", protocol.InlayHintKindType) == nil || hasHint(": table", protocol.InlayHintKindType) == nil && hasHint(": {hp: number}", protocol.InlayHintKindType) == nil {
		t.Fatalf("missing type hints: %+v", hints)
	}
	if hasHint("a:", protocol.InlayHintKindParameter) == nil || hasHint("b:", protocol.InlayHintKindParameter) == nil {
		t.Fatalf("missing parameter hints: %+v", hints)
	}

	folds, err := s.srv.FoldingRanges(s.ctx, &protocol.FoldingRangeParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	if err != nil {
		t.Fatal(err)
	}
	foundFunc := false
	for _, f := range folds {
		if f.StartLine == 2 && f.EndLine == 3 && f.Kind == protocol.FoldingRangeKindRegion {
			foundFunc = true
		}
	}
	if !foundFunc {
		t.Fatalf("function fold missing: %+v", folds)
	}
}

func TestLSPInlayConfigToggle(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"inlayHints":{"types":false,"parameterNames":true}}`)
	path := filepath.Join(root, "main.lua")
	writeTestFile(t, path, "local function f(a)\nend\nlocal x = 1\nf(x)\n")
	docURI := source.FileURI(path)
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: "local function f(a)\nend\nlocal x = 1\nf(x)\n",
	}})
	_ = s.waitDiagVersion(docURI, 1)
	hints, err := s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 4, Character: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == protocol.InlayHintKindType {
			t.Fatalf("type hint emitted while disabled: %+v", hints)
		}
	}
	if len(hints) == 0 {
		t.Fatalf("expected parameter hint: %+v", hints)
	}
	// Disable both and expect empty.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"inlayHints":{"types":false,"parameterNames":false}}`), protocol.LSPAny([]byte("null"))})
	// Use watched config reload path via file write + direct reload.
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte(`{"inlayHints":{"types":false,"parameterNames":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: uri.File(filepath.Join(root, ".picolsp.json")), Type: protocol.FileChangeTypeChanged}}}); err != nil {
		t.Fatal(err)
	}
	// Flush debounce with a DidOpen? Wait by polling a trivial handler.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hints, err = s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 4, Character: 0}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(hints) == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(hints) != 0 {
		t.Fatalf("hints after disabling both = %+v", hints)
	}
}

func TestLSPRangeFormattingByteSpanSemantics(t *testing.T) {
	root := t.TempDir()
	text := "local x=1\nlocal y=2\n"
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	docURI, _ := openLuaDoc(t, s, root, "range.lua", text)
	formatRange := func(start, end protocol.Position) []protocol.TextEdit {
		t.Helper()
		edits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Range:        protocol.Range{Start: start, End: end},
			Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
		})
		if err != nil {
			t.Fatalf("RangeFormatting: %v", err)
		}
		return edits
	}
	if edits := formatRange(protocol.Position{Line: 0, Character: 0}, protocol.Position{Line: 0, Character: 0}); len(edits) != 0 {
		t.Fatalf("empty selection produced edits: %+v", edits)
	}
	if edits := formatRange(protocol.Position{Line: 0, Character: 5}, protocol.Position{Line: 0, Character: 6}); len(edits) != 0 {
		t.Fatalf("whitespace-only selection produced edits: %+v", edits)
	}
	if edits := formatRange(protocol.Position{Line: 0, Character: 0}, protocol.Position{Line: 0, Character: 5}); len(edits) != 0 {
		t.Fatalf("partial statement selection produced edits: %+v", edits)
	}
	// Full first line statement.
	edits := formatRange(protocol.Position{Line: 0, Character: 0}, protocol.Position{Line: 0, Character: 9})
	if got := applyProtocolEdits(t, text, edits, EncodingUTF16); got != "local x = 1\nlocal y=2\n" {
		t.Fatalf("full-line byte range = %q", got)
	}
	// End at column 0 excludes the next line.
	edits = formatRange(protocol.Position{Line: 0, Character: 0}, protocol.Position{Line: 1, Character: 0})
	if got := applyProtocolEdits(t, text, edits, EncodingUTF16); got != "local x = 1\nlocal y=2\n" {
		t.Fatalf("end-column-0 range = %q", got)
	}
	// Full second line.
	edits = formatRange(protocol.Position{Line: 1, Character: 0}, protocol.Position{Line: 1, Character: 9})
	if got := applyProtocolEdits(t, text, edits, EncodingUTF16); got != "local x=1\nlocal y = 2\n" {
		t.Fatalf("second-line range = %q", got)
	}
	// Full document (end at column 0 of trailing empty line).
	edits = formatRange(protocol.Position{Line: 0, Character: 0}, protocol.Position{Line: 1, Character: 9})
	if got := applyProtocolEdits(t, text, edits, EncodingUTF16); got != "local x = 1\nlocal y = 2\n" {
		t.Fatalf("two-line range = %q", got)
	}

	// A statement selection beginning at its first token inside indentation
	// formats the statement and keeps the out-of-range indentation intact.
	nested := "if x then\n  local y=2+3\nend\n"
	nestedURI, _ := openLuaDoc(t, s, root, "nested.lua", nested)
	nestedEdits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(nestedURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 1, Character: 2}, End: protocol.Position{Line: 1, Character: 13}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyProtocolEdits(t, nested, nestedEdits, EncodingUTF16); got != "if x then\n  local y = 2 + 3\nend\n" {
		t.Fatalf("nested statement range = %q", got)
	}
}

func TestLSPFormattingOptionsTabSizeBounds(t *testing.T) {
	root := t.TempDir()
	code := "if x then\nlocal y=1\nend\n"
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	docURI, _ := openLuaDoc(t, s, root, "tabs.lua", code)
	format := func(tabSize uint32, insertSpaces bool) []protocol.TextEdit {
		t.Helper()
		edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Options:      protocol.FormattingOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
		})
		if err != nil {
			t.Fatalf("Formatting(tabSize=%d,insertSpaces=%v): %v", tabSize, insertSpaces, err)
		}
		return edits
	}
	// tabSize=0 with insertSpaces=false must still emit tabs.
	got := applyProtocolEdits(t, code, format(0, false), EncodingUTF16)
	if got != "if x then\n\tlocal y = 1\nend\n" {
		t.Fatalf("tabSize=0 insertSpaces=false = %q", got)
	}
	// Absurd tab sizes are clamped instead of allocating huge indentation.
	got = applyProtocolEdits(t, code, format(^uint32(0), true), EncodingUTF16)
	want := "if x then\n" + strings.Repeat(" ", maxFormatterTabSize) + "local y = 1\nend\n"
	if got != want {
		t.Fatalf("clamped tabSize = %q, want %q", got, want)
	}
	if got := applyProtocolEdits(t, code, format(32, true), EncodingUTF16); got != want {
		t.Fatalf("tabSize=32 clamp = %q, want %q", got, want)
	}
}
