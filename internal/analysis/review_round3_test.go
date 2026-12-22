package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound3InlineTypeHoverNotDuplicated(t *testing.T) {
	uri := source.FileURI("/cart/dup.lua")
	code := "---@class Foo\n---@field x number\n---@type Foo\nlocal f = {x = 1}\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "---@type Foo") + len("---@type ")
	h := u.HoverAt(uri, off)
	if h == nil {
		t.Fatal("inline Foo hover nil")
	}
	if got := strings.Count(h.Markdown, "**Class**"); got != 1 {
		t.Fatalf("inline type hover class block count = %d: %s", got, h.Markdown)
	}
	if got := strings.Count(h.Markdown, "**Fields**"); got != 1 {
		t.Fatalf("inline type hover fields block count = %d: %s", got, h.Markdown)
	}
}

func TestRound3CastAndPrimitiveCompletionSuppressed(t *testing.T) {
	uri := source.FileURI("/cart/comp3.lua")
	for _, code := range []string{
		"local t = {a = 1}\n---@cast t unknown\nt.\n",
		"local t = {a = 1}\n---@cast t any\nt.\n",
		"---@type number\nlocal t = {a = 1}\nt.\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code)-1)
		if len(r.Items) != 0 {
			t.Fatalf("suppressed receiver offered members for %q: %+v", code, r.Items)
		}
	}
}

func TestRound3AnnotationRefOffsets(t *testing.T) {
	uri := source.FileURI("/cart/refs3.lua")
	code := "---@class Base\n---@generic BaseBox: Base\n---@param x BaseBox\nlocal function f(x) end\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	constraintOff := strings.Index(code, "BaseBox: Base") + len("BaseBox: ")
	defs := u.DefinitionsAt(uri, constraintOff)
	if len(defs) == 0 || defs[0].Span.Start != strings.Index(code, "---@class Base")+len("---@class ") {
		t.Fatalf("generic constraint definition = %+v", defs)
	}
	paramNameOff := strings.Index(code, "BaseBox: Base")
	// The generic parameter name itself must not resolve to the Base class.
	for _, d := range u.DefinitionsAt(uri, paramNameOff) {
		if d.Span.Start == strings.Index(code, "---@class Base")+len("---@class ") {
			t.Fatalf("generic parameter name falsely resolved to Base: %+v", d)
		}
	}
	// Indexer key with visibility prefix.
	code2 := "---@class i\n---@class C\n---@field private [i] number\nlocal marker = 1\n"
	u2 := analyzeSource(t, uri, []byte(code2), nil)
	keyOff := strings.Index(code2, "[i]") + 1
	defs = u2.DefinitionsAt(uri, keyOff)
	if len(defs) == 0 || defs[0].Span.Start != strings.Index(code2, "---@class i")+len("---@class ") {
		t.Fatalf("indexer key private visibility definition = %+v", defs)
	}
	// Generic class parent after a constraint containing a colon.
	code3 := "---@class Base\n---@class Box<T: Base>: Base\nlocal marker = 1\n"
	u3 := analyzeSource(t, uri, []byte(code3), nil)
	parentOff := strings.LastIndex(code3, "Base")
	defs = u3.DefinitionsAt(uri, parentOff)
	if len(defs) == 0 || defs[0].Span.Start != strings.Index(code3, "---@class Base")+len("---@class ") {
		t.Fatalf("class parent offset after generic constraint = %+v", defs)
	}
}

func TestRound3MethodDeclarationSignatureHelpNil(t *testing.T) {
	uri := source.FileURI("/cart/declsig.lua")
	for _, code := range []string{
		"---@class C\n---@param x number\nfunction C:m(x) end\n",
		"local t = {}\n---@param x number\nfunction t:m(x) end\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		off := strings.Index(code, "function") + len("function")
		if idx := strings.Index(code[off:], ":m("); idx >= 0 {
			off = off + idx + len(":m(")
		} else {
			off = len(code)
		}
		if sh := u.SignatureHelpAt(uri, off); sh != nil {
			t.Fatalf("method declaration head got signature help for %q: %+v", code, sh)
		}
	}
}

func TestRound3RelatedInformationMapsMetaParam(t *testing.T) {
	metaURI := source.FileURI("/proj/link.meta.lua")
	metaSrc := "---@meta\n---@param x number\nfunction show(x) end\n"
	code := `show("bad")`
	unit, _, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	found := false
	for _, d := range unit.Diagnostics {
		if d.Code == "param-type-mismatch" {
			found = true
			if len(d.Related) == 0 || d.Related[0].URI != metaURI {
				t.Fatalf("related info = %+v", d.Related)
			}
		}
	}
	if !found {
		t.Fatalf("param-type-mismatch missing: %+v", unit.Diagnostics)
	}
	// Included-file diagnostic related span maps back to included URI.
	unit2, _ := analyzeCartWithFiles(t, "#include lib.lua\n", map[string][]byte{
		"/cart/lib.lua": []byte("---@type number\nlocal x = 1\nx = \"bad\"\n"),
	})
	libURI := source.FileURI("/cart/lib.lua")
	found = false
	for _, d := range unit2.Diagnostics {
		if d.Code == "assign-type-mismatch" && d.URI == libURI {
			found = true
			if len(d.Related) == 0 || d.Related[0].URI != libURI {
				t.Fatalf("included related info = %+v", d.Related)
			}
		}
	}
	if !found {
		t.Fatalf("included assign mismatch missing: %+v", unit2.Diagnostics)
	}
}

func TestRound3IndexerDocHoverAndUserStringSugarSignature(t *testing.T) {
	uri := source.FileURI("/cart/indexhover.lua")
	code := "---@field [string] number\n---@field name string\nlocal g = {}\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "local g") + len("local ")
	h := u.HoverAt(uri, off)
	if h == nil || !strings.Contains(h.Markdown, "[string]") {
		t.Fatalf("indexer doc hover = %+v", h)
	}
	sigCode := "---@param s string\nlocal function f(s) end\nf \"hi\""
	su := analyzeSource(t, uri, []byte(sigCode), nil)
	caret := strings.Index(sigCode, "\"hi\"") + 2
	sh := su.SignatureHelpAt(uri, caret)
	if sh == nil || len(sh.Signatures) == 0 || !strings.Contains(sh.Signatures[0].Label, "f(s: string)") {
		t.Fatalf("user string-call sugar signature help = %+v", sh)
	}
}
