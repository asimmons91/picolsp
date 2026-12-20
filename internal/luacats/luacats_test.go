package luacats

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestParseTypes(t *testing.T) {
	cases := []struct {
		src  string
		kind TypeKind
	}{
		{"number", TypeNamed},
		{"string?", TypeOptional},
		{"number|string|nil", TypeUnion},
		{"number[]", TypeArray},
		{"pico8.color", TypeNamed},
		{"{a: number, b?: string}", TypeTable},
		{"{[string]: number}", TypeTable},
		{"fun(a: number, b?: string, ...: any): boolean, number", TypeFunction},
		{"table<string, number>", TypeNamed},
		{"0x11.4000|0b1001.1|-1|1.5", TypeUnion},
		{`"pause"|"reset"`, TypeUnion},
	}
	for _, tc := range cases {
		expr, err := ParseType(tc.src)
		if err != nil {
			t.Errorf("ParseType(%q): %v", tc.src, err)
			continue
		}
		if expr.Kind != tc.kind {
			t.Errorf("ParseType(%q) kind = %v, want %v", tc.src, expr.Kind, tc.kind)
		}
	}
	if _, err := ParseType("number|"); err == nil {
		t.Error("trailing union accepted")
	}
	if _, err := ParseType("1e2"); err == nil {
		t.Error("exponent literal accepted")
	}
	if _, err := ParseType("fun(a: number):"); err == nil {
		t.Error("missing return type accepted")
	}
	expr, rest, err := ParseTypePrefix("number Sprite index (0..255).")
	if err != nil || rest != "Sprite index (0..255)." {
		t.Fatalf("ParseTypePrefix rest = %q, err=%v", rest, err)
	}
	if expr.Raw != "number" {
		t.Errorf("raw = %q", expr.Raw)
	}
	ft, err := ParseType("fun(a: number, b?: string, ...: any): boolean")
	if err != nil {
		t.Fatal(err)
	}
	if len(ft.Params) != 3 || !ft.Params[1].Optional || !ft.Params[2].Vararg || len(ft.Returns) != 1 {
		t.Fatalf("function type = %+v", ft)
	}
	refs := NamedTypeRefs(ft)
	if len(refs) == 0 || refs[0].Name != "number" || refs[0].Start != 7 || refs[0].End != 13 {
		t.Errorf("NamedTypeRefs = %+v", refs)
	}
	// Generic outer type span covers only the outer identifier; nested args
	// retain their own name spans.
	gen, err := ParseType("Outer<Inner, table<string, number>>")
	if err != nil {
		t.Fatal(err)
	}
	genRefs := NamedTypeRefs(gen)
	if len(genRefs) != 5 || genRefs[0].Name != "Outer" || genRefs[0].Start != 0 || genRefs[0].End != 5 ||
		genRefs[1].Name != "Inner" || genRefs[1].Start != 6 || genRefs[1].End != 11 ||
		genRefs[2].Name != "table" || genRefs[2].Start != 13 || genRefs[2].End != 18 ||
		genRefs[3].Name != "string" || genRefs[4].Name != "number" {
		t.Errorf("generic refs = %+v", genRefs)
	}
	if expr, rest, err := ParseTypePrefix("(number) Description"); err != nil || expr.Raw != "(number)" || rest != "Description" {
		t.Errorf("parenthesized prefix = %+v rest=%q err=%v", expr, rest, err)
	}
	tbl, err := ParseType("{a: number, b?: string, [string]: boolean}")
	if err != nil || len(tbl.Fields) != 3 || tbl.Fields[0].Name != "a" || tbl.Fields[1].Name != "b" ||
		!tbl.Fields[1].Optional || !tbl.Fields[2].Indexer || tbl.Fields[2].Key.Name != "string" {
		t.Errorf("table type = %+v err=%v", tbl, err)
	}
	gen2, err := ParseType("table<string, number>")
	if err != nil || len(gen2.GenericArgs) != 2 || gen2.GenericArgs[0].Name != "string" || gen2.GenericArgs[1].Name != "number" {
		t.Errorf("generic args = %+v err=%v", gen2, err)
	}
	litUnion, err := ParseType(`0x1.8|-2|"a"|true`)
	if err != nil || len(litUnion.Members) != 4 || litUnion.Members[0].Literal != "0x1.8" || litUnion.Members[3].Literal != "true" {
		t.Errorf("literal union = %+v err=%v", litUnion, err)
	}
	for _, bad := range []string{"{a:}", "{a number}", "fun(a:): number", "{[string]:}", "Outer<Inner"} {
		if _, err := ParseType(bad); err == nil {
			t.Errorf("malformed type %q accepted", bad)
		}
	}
}

func TestDocTagsAndDefinitions(t *testing.T) {
	raw := `---@meta

--- Adds two values.
---@param a number First.
---@param b? number Second.
---@param ... number Extra.
---@return number Sum.
---@overload fun(a: number, b: number): number
function add(a, b, ...) end

---@class Vec
---@field x number
---@field public y? number Optional y.

---@alias pico8.color 0|1|2

---@enum State
---@field idle number
`
	file, err := ParseDefinitionFile("test.lua", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !file.Meta || len(file.Definitions) != 4 {
		t.Fatalf("file = %+v", file)
	}
	fn := file.Definitions[0]
	if fn.Kind != DefFunction || fn.Name != "add" || len(fn.Params) != 3 || !fn.Vararg {
		t.Fatalf("func def = %+v", fn)
	}
	summary := fn.Doc.Summary()
	if summary != "Adds two values." {
		t.Errorf("summary = %q", summary)
	}
	paramTag, _ := fn.Doc.Tag("param")
	pa, err := ParseParamTag(paramTag)
	if err != nil || pa.Name != "a" || pa.TypeText != "number" || pa.Description != "First." {
		t.Errorf("param tag = %+v, err=%v", pa, err)
	}
	secondTag := fn.Doc.TagsNamed("param")[1]
	pa2, err := ParseParamTag(secondTag)
	if err != nil || !pa2.Optional || pa2.Name != "b" {
		t.Errorf("optional param = %+v, err=%v", pa2, err)
	}
	ovTag := fn.Doc.TagsNamed("overload")[0]
	ov, err := ParseOverloadTag(ovTag)
	if err != nil || ov.Kind != TypeFunction || len(ov.Params) != 2 || len(ov.Returns) != 1 {
		t.Errorf("overload = %+v, err=%v", ov, err)
	}
	if _, err := ParseOverloadTag(DocTag{Args: "number"}); err == nil {
		t.Error("non-function overload accepted")
	}
	// Optional names/type parsing forms.
	if ann, err := ParseParamTag(DocTag{Args: "[x] number desc"}); err != nil || !ann.Optional || ann.Name != "x" {
		t.Errorf("[x] param = %+v, %v", ann, err)
	}
	if ann, err := ParseParamTag(DocTag{Args: "x number? desc"}); err != nil || ann.Type.Raw != "number?" {
		t.Errorf("type-optional param = %+v, %v", ann, err)
	}
	for _, tc := range []struct{ args, name, parent string }{
		{"Child:Parent", "Child", "Parent"},
		{"Child: Parent", "Child", "Parent"},
		{"Child : Parent", "Child", "Parent"},
		{"Child<T> : Parent", "Child", "Parent"},
	} {
		ca, err := ParseClassTag(DocTag{Args: tc.args})
		if err != nil || ca.Name != tc.name || ca.Parent != tc.parent {
			t.Errorf("ParseClassTag(%q) = %+v, %v", tc.args, ca, err)
		}
	}
	if _, err := ParseClassTag(DocTag{Args: "Child:"}); err == nil {
		t.Error("class tag with empty parent accepted")
	}
	// Class/field/alias/enum tags.
	classTag, _ := file.Definitions[1].Doc.Tag("class")
	ca, err := ParseClassTag(classTag)
	if err != nil || ca.Name != "Vec" {
		t.Errorf("class = %+v, %v", ca, err)
	}
	if len(file.Definitions[1].Fields) != 2 || file.Definitions[1].Fields[0].Name != "x" ||
		file.Definitions[1].Fields[1].Name != "y" || !file.Definitions[1].Fields[1].Optional {
		t.Errorf("fields = %+v", file.Definitions[1].Fields)
	}
	if file.Definitions[2].Kind != DefAlias || file.Definitions[2].Alias.Name != "pico8.color" || file.Definitions[2].Alias.Type.Kind != TypeUnion {
		t.Errorf("alias def = %+v", file.Definitions[2])
	}
	if file.Definitions[3].Kind != DefEnum || file.Definitions[3].Enum.Name != "State" {
		t.Errorf("enum def = %+v", file.Definitions[3])
	}
	methodFile, err := ParseDefinitionFile("methods.lua", []byte(`---@meta

--- A method.
function Foo:bar(a, b) end
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(methodFile.Definitions) != 1 {
		t.Fatalf("method definitions = %+v", methodFile.Definitions)
	}
	md := methodFile.Definitions[0]
	if md.Kind != DefMethod || md.Name != "bar" || md.ClassName != "Foo" || len(md.Params) != 2 || md.Params[0] != "a" {
		t.Errorf("method definition = %+v", md)
	}
}

func TestDocBlockOffsetsAndUnknownTags(t *testing.T) {
	lines := []string{"--- Summary", "---@param x number Desc", "---@unknown thing"}
	dl := []DocLine{NewDocLine(lines[0], 10), NewDocLine(lines[1], 30), NewDocLine(lines[2], 60)}
	doc := ParseDocLines(dl, source.Span{Start: 10, End: 80})
	if doc.Summary() != "Summary" || len(doc.Tags) != 2 {
		t.Fatalf("doc = %+v", doc)
	}
	param := doc.Tags[0]
	if param.Offset != 30+3 || param.ArgsOffset != 30+3+len("@param ") {
		t.Errorf("offsets = %+v", param)
	}
	if !strings.HasPrefix(param.Raw, "@param") {
		t.Errorf("raw = %q", param.Raw)
	}
}

func TestParseTypeMalformedNumbersAndFunctionCommas(t *testing.T) {
	for _, bad := range []string{
		"0x",
		"1.2.3",
		"0b2",
		"-",
		"fun(a: number b: string)",
		"fun(a number)",
		"fun(,a: number)",
	} {
		if expr, err := ParseType(bad); err == nil {
			t.Errorf("ParseType(%q) = %+v, want error", bad, expr)
		}
	}
	for _, good := range []string{"-.5", "fun(a: number, b?: string, ...: any): boolean"} {
		if _, err := ParseType(good); err != nil {
			t.Errorf("ParseType(%q) error: %v", good, err)
		}
	}
}

func TestParseTypeTableSeparatorsAndMalformedDeclarations(t *testing.T) {
	for _, bad := range []string{
		"{a: number b: string}",
		"{,a: number}",
		"{a: number,,b: string}",
	} {
		if expr, err := ParseType(bad); err == nil {
			t.Errorf("ParseType(%q) = %+v, want error", bad, expr)
		}
	}
	if expr, err := ParseType("{a: number; b?: string, [string]: boolean}"); err != nil || len(expr.Fields) != 3 {
		t.Errorf("valid table type = %+v err=%v", expr, err)
	}
	for _, bad := range []string{
		"function bad(a b) end",
		"function bad(a,,b) end",
		"function bad(a,) end",
	} {
		src := "---@meta\n\n--- Bad.\n---@param a number\n---@param b number\n" + bad + "\n"
		if _, err := ParseDefinitionFile("bad.lua", []byte(src)); err == nil {
			t.Errorf("malformed declaration %q accepted", bad)
		}
	}
	if _, err := ParseDefinitionFile("good.lua", []byte("---@meta\n\n--- Good.\nfunction good(a, b) end\n")); err != nil {
		t.Errorf("valid declaration rejected: %v", err)
	}
}
