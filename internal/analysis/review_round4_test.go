package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestReviewRound4SymbolDocStartsLineGuard(t *testing.T) {
	uri := source.FileURI("/cart/doc4.lua")
	code := "local x = 1 ---@class Ghost\nlocal y = 2\n  ---@class Indented\nlocal z = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	if findDocumentSymbol(syms, "Ghost") != nil {
		t.Fatalf("trailing doc created symbol: %+v", syms)
	}
	if findDocumentSymbol(syms, "Indented") == nil {
		t.Fatalf("indented doc symbol missing: %+v", syms)
	}
	// Hover on y must not gain Ghost class doc from the trailing line.
	if h := u.HoverAt(uri, strings.Index(code, "local y")+len("local ")); h != nil && strings.Contains(h.Markdown, "Ghost") {
		t.Fatalf("trailing doc attached to following symbol: %+v", h)
	}
}

func TestReviewRound4IndexerVarargAndQuotedParentRefs(t *testing.T) {
	uri := source.FileURI("/cart/refs4.lua")
	code := "---@class Elem\n---@class C\n---@field [string[]] Elem\n---@field [\"a]b\"] Elem\nlocal marker = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	elemDecl := strings.Index(code, "---@class Elem") + len("---@class ")
	for _, needle := range []string{"[string[]] Elem", `["a]b"] Elem`} {
		off := strings.Index(code, needle) + len(needle) - len("Elem") + 1
		defs := u.DefinitionsAt(uri, off)
		if len(defs) != 1 || defs[0].Span.Start != elemDecl {
			t.Fatalf("indexer field value ref %q = %+v, want %d", needle, defs, elemDecl)
		}
	}
	parentCode := "---@class Base\n---@class Box<T: \"a>:b\">: Base\nlocal marker = 1\n"
	pu := analyzeSource(t, uri, []byte(parentCode), nil)
	baseDecl := strings.Index(parentCode, "---@class Base") + len("---@class ")
	parentOff := strings.LastIndex(parentCode, "Base")
	defs := pu.DefinitionsAt(uri, parentOff)
	if len(defs) != 1 || defs[0].Span.Start != baseDecl {
		t.Fatalf("quoted generic constraint parent ref = %+v, want %d", defs, baseDecl)
	}
	varargCode := "---@class Base\n---@vararg Base\nlocal function f(...) end\n"
	vu := analyzeSource(t, uri, []byte(varargCode), nil)
	baseDecl = strings.Index(varargCode, "---@class Base") + len("---@class ")
	varargOff := strings.Index(varargCode, "---@vararg Base") + len("---@vararg ")
	defs = vu.DefinitionsAt(uri, varargOff)
	if len(defs) != 1 || defs[0].Span.Start != baseDecl {
		t.Fatalf("vararg type ref = %+v, want %d", defs, baseDecl)
	}
	badVararg := "---@vararg Missing\n---@return number\nlocal function f(...) end\n"
	bu := analyzeSource(t, uri, []byte(badVararg), nil)
	found := false
	for _, d := range bu.Diagnostics {
		if d.Code == "malformed-annotation" && strings.Contains(d.Message, "Missing") {
			found = true
			got := badVararg[d.Span.Start:d.Span.End]
			if !strings.Contains(got, "---@vararg Missing") || strings.Contains(got, "---@return") {
				t.Fatalf("vararg malformed span = %q", got)
			}
		}
	}
	if !found {
		t.Fatalf("vararg malformed diagnostic missing: %+v", bu.Diagnostics)
	}
}

func TestReviewRound4MetaEnumDefinitionAndCompletionOrigin(t *testing.T) {
	metaURI := source.FileURI("/proj/state.meta.lua")
	metaSrc := "---@meta\n---@enum State\nState = {idle = 0, run = 1}\n"
	code := "local x = State.idle\nState.\n"
	u, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	useOff := strings.Index(code, "State.idle") + len("State.") + 1
	defs := u.DefinitionsAt(uri, useOff)
	if len(defs) != 1 || defs[0].URI != metaURI {
		t.Fatalf("meta enum member definition = %+v", defs)
	}
	if got := metaSrc[defs[0].Span.Start:defs[0].Span.End]; got != "idle" {
		t.Fatalf("meta enum definition span = %q, want idle", got)
	}
	h := u.HoverAt(uri, useOff)
	if h == nil || !strings.Contains(h.Markdown, "defined at") {
		t.Fatalf("meta enum member hover = %+v", h)
	}
	comp := u.CompleteAt(uri, strings.LastIndex(code, "State.")+len("State."))
	item := findCompletion(comp.Items, "idle")
	if item == nil {
		t.Fatalf("meta enum completion missing idle: %+v", comp.Items)
	}
	if item.Documentation == "" {
		t.Fatalf("meta enum completion has no definition origin: %+v", *item)
	}
}

func TestReviewRound4MethodBranchMergeKeepsMethodTokenInfo(t *testing.T) {
	uri := source.FileURI("/cart/methodbranch.lua")
	code := "---@class A\nfunction A:foo(c)\n  if c then local y = 1 end\n  return 1\nend\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	fooOff := strings.Index(code, "foo")
	h := u.HoverAt(uri, fooOff)
	if h == nil {
		t.Fatal("method hover missing")
	}
	if strings.Contains(h.Markdown, "(parameter) self") {
		t.Fatalf("method token overwritten by implicit self after branch: %+v", h.Markdown)
	}
	if !strings.Contains(h.Markdown, "foo") {
		t.Fatalf("method hover lost declaration: %+v", h.Markdown)
	}
}
