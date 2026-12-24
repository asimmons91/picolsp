package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestLintFixAllMultiUnitIntersection(t *testing.T) {
	docURI := uri.URI("file:///tmp/shared.lua")
	text := []byte("local x=1\nx=x+1\nprint(x)\n")
	codec := NewPositionCodec(text, EncodingUTF16)
	editsA := []lint.Edit{
		{URI: string(docURI), Span: source.Span{Start: 6, End: 7}, NewText: "_x"},
		{URI: string(docURI), Span: source.Span{Start: 10, End: 15}, NewText: "x += 1"},
	}
	units := []*analysis.Unit{
		{LintFixAll: map[string]*lint.Fix{string(docURI): {
			Title: "Fix all auto-fixable lint issues", Edits: editsA, EditDeltas: []int{-1, -2},
		}}},
		{LintFixAll: map[string]*lint.Fix{string(docURI): {
			Title: "Fix all auto-fixable lint issues", Edits: editsA[:1], EditDeltas: []int{-1},
		}}},
	}
	action := lintFixAllActionFor(nil, nil, units, string(docURI), text, codec)
	if action == nil {
		t.Fatal("multi-unit fixAll action missing")
	}
	if !strings.Contains(action.Title, "1 fixes") || !strings.Contains(action.Title, "saves 1 token") {
		t.Fatalf("unexpected multi-unit title = %q", action.Title)
	}
	if action.Edit == nil || len(action.Edit.Changes[docURI]) != 1 {
		t.Fatalf("expected only common edit, got %+v", action.Edit)
	}
	if action.Edit.Changes[docURI][0].NewText != "_x" {
		t.Fatalf("expected shared edit _x, got %+v", action.Edit.Changes[docURI][0])
	}

	// If one affected parent context has no verified fix set, do not leak edits
	// offered only by another parent context.
	units = append(units, &analysis.Unit{LintFixAll: map[string]*lint.Fix{}})
	if got := lintFixAllActionFor(nil, nil, units, string(docURI), text, codec); got != nil {
		t.Fatalf("expected no action when a parent context has no fix set, got %+v", got)
	}
}
