package luacats

import (
	"strings"
	"testing"
)

func TestPhase4Annotations(t *testing.T) {
	// @generic with constraints and multiple parameters.
	gps, err := ParseGenericTag(DocTag{Args: "T: number, U"})
	if err != nil || len(gps) != 2 || gps[0].Name != "T" || gps[0].Constraint == nil || gps[0].ConstraintText != "number" || gps[1].Name != "U" {
		t.Fatalf("generic = %+v, err=%v", gps, err)
	}
	for _, bad := range []string{"", "T:", "T: }", ",T"} {
		if _, err := ParseGenericTag(DocTag{Args: bad}); err == nil {
			t.Errorf("malformed @generic %q accepted", bad)
		}
	}
	// @cast
	cast, err := ParseCastTag(DocTag{Args: "x string?"})
	if err != nil || cast.Name != "x" || cast.TypeText != "string?" {
		t.Fatalf("cast = %+v err=%v", cast, err)
	}
	if _, err := ParseCastTag(DocTag{Args: "x"}); err == nil {
		t.Error("cast missing type accepted")
	}
	// @vararg
	va, err := ParseVarargTag(DocTag{Args: "number Extra values"})
	if err != nil || !va.Vararg || va.Name != "..." || va.TypeText != "number" || va.Description != "Extra values" {
		t.Fatalf("vararg = %+v err=%v", va, err)
	}
	// @field indexers
	fs, err := ParseFieldTag(DocTag{Args: "[string] number Values"})
	if err != nil || !fs.Indexer || fs.Key == nil || fs.Key.Name != "string" || fs.TypeText != "number" || fs.Description != "Values" {
		t.Fatalf("indexer field = %+v err=%v", fs, err)
	}
	if fs2, err := ParseFieldTag(DocTag{Args: "public x? number Desc"}); err != nil || fs2.Name != "x" || !fs2.Optional || fs2.TypeText != "number" {
		t.Fatalf("field = %+v err=%v", fs2, err)
	}
	// @enum optional value type
	en, err := ParseEnumTag(DocTag{Args: "Color number"})
	if err != nil || en.Name != "Color" || en.ValueType == nil || en.ValueTypeText != "number" {
		t.Fatalf("enum = %+v err=%v", en, err)
	}
	// @diagnostic directives
	dir, err := ParseDiagnosticTag(DocTag{Args: "disable-next-line: assign-type-mismatch, unknown-field"})
	if err != nil || dir.Kind != "disable-next-line" || len(dir.Codes) != 2 || dir.All {
		t.Fatalf("diagnostic = %+v err=%v", dir, err)
	}
	dir, err = ParseDiagnosticTag(DocTag{Args: "disable: all"})
	if err != nil || !dir.All {
		t.Fatalf("diagnostic all = %+v err=%v", dir, err)
	}
	for _, bad := range []string{"", "disable", "bogus: all", "disable:", "disable: all, x", "disable: Bad_Code"} {
		if _, err := ParseDiagnosticTag(DocTag{Args: bad}); err == nil {
			t.Errorf("malformed @diagnostic %q accepted", bad)
		}
	}
	// Class tag generics.
	cl, err := ParseClassTag(DocTag{Args: "Box<T, U>: Base"})
	if err != nil || cl.Name != "Box" || cl.Parent != "Base" || strings.Join(cl.Generics, ",") != "T,U" {
		t.Fatalf("class generics = %+v err=%v", cl, err)
	}
}

func TestPhase4DocTagSpansAndAttachment(t *testing.T) {
	raw := "---@param x number Desc\n---@diagnostic disable-next-line: undefined-global\nfunction f(x) end"
	// Use ParseDefinitionFile to ensure tag line spans exist after line parsing.
	file, err := ParseDefinitionFile("test.lua", []byte("---@meta\n\n--- Doc.\n"+raw+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Definitions) != 1 {
		t.Fatalf("definitions = %+v", file.Definitions)
	}
	doc := file.Definitions[0].Doc
	for _, tag := range doc.Tags {
		if tag.LineEnd <= tag.LineStart {
			t.Errorf("tag %s missing line span: %+v", tag.Name, tag)
		}
	}
}

func TestReviewClassTagStrictnessAndNestedGenerics(t *testing.T) {
	for _, bad := range []string{
		"",
		"Name<T",
		"Name<>",
		"Name<T,>",
		"Name<T:>",
		"Name extra",
		"Name:",
	} {
		tag := DocTag{Name: "class", Args: bad}
		if ann, err := ParseClassTag(tag); err == nil {
			t.Errorf("ParseClassTag(%q) accepted: %+v", bad, ann)
		}
	}
	ann, err := ParseClassTag(DocTag{Name: "class", Args: "Box<T: table<string, number>, U: fun(a: number, b: string): boolean> : Base"})
	if err != nil {
		t.Fatalf("nested generic @class rejected: %v", err)
	}
	if ann.Name != "Box" || ann.Parent != "Base" || len(ann.Generics) != 2 || ann.Generics[0] != "T" || ann.Generics[1] != "U" {
		t.Fatalf("parsed class = %+v", ann)
	}
	gps, err := ParseGenericTag(DocTag{Name: "generic", Args: "T: table<string, number>, U: fun(a: number, b: string): boolean"})
	if err != nil {
		t.Fatalf("nested generic tag rejected: %v", err)
	}
	if len(gps) != 2 || gps[0].Name != "T" || gps[0].Constraint == nil || gps[1].Name != "U" || gps[1].Constraint == nil {
		t.Fatalf("parsed generics = %+v", gps)
	}
}

func TestRound2MalformedAnnotationsAndStringDelimiters(t *testing.T) {
	// String literals containing delimiter characters must not split tags.
	fs, err := ParseFieldTag(DocTag{Args: `["a]b"] number`})
	if err != nil || !fs.Indexer || fs.Key == nil || fs.Key.Kind != TypeLiteral || fs.Key.Literal != `"a]b"` {
		t.Fatalf("quoted indexer key = %+v err=%v", fs, err)
	}
	gps, err := ParseGenericTag(DocTag{Args: `T: "a,b"`})
	if err != nil || len(gps) != 1 || gps[0].Name != "T" || gps[0].Constraint == nil || gps[0].ConstraintText != `"a,b"` {
		t.Fatalf("quoted generic constraint = %+v err=%v", gps, err)
	}
	cl, err := ParseClassTag(DocTag{Args: `Box<T: "a,b">`})
	if err != nil || len(cl.GenericDefs) != 1 || cl.GenericDefs[0].Constraint == nil || cl.GenericDefs[0].ConstraintText != `"a,b"` {
		t.Fatalf("quoted class constraint = %+v err=%v", cl, err)
	}
	// Malformed parser branches.
	if _, err := ParseFieldTag(DocTag{Args: "[string number"}); err == nil {
		t.Error("unterminated indexer accepted")
	}
	if _, err := ParseClassTag(DocTag{Args: "Box<T: }>"}); err == nil {
		t.Error("malformed class constraint accepted")
	}
	if _, err := ParseEnumTag(DocTag{Args: "E ???"}); err == nil {
		t.Error("malformed enum value type accepted")
	}
	if _, err := ParseVarargTag(DocTag{Args: ""}); err == nil {
		t.Error("empty @vararg accepted")
	}
	if _, err := ParseCastTag(DocTag{Args: "n ???"}); err == nil {
		t.Error("malformed @cast type accepted")
	}
	if _, err := ParseTypeTag(DocTag{Args: "number trailing"}); err == nil {
		t.Error("@type trailing text accepted")
	}
	for _, bad := range []string{"T U", "T?", "1T"} {
		if _, err := ParseGenericTag(DocTag{Args: bad}); err == nil {
			t.Errorf("invalid generic name %q accepted", bad)
		}
		if _, err := ParseClassTag(DocTag{Args: "Box<" + bad + ">"}); err == nil {
			t.Errorf("invalid class generic name %q accepted", bad)
		}
	}
}

func TestRound3TypeNestingDepthGuard(t *testing.T) {
	deep := strings.Repeat("(", 1000) + "number" + strings.Repeat(")", 1000)
	if _, err := ParseType(deep); err == nil {
		t.Fatal("excessive type nesting accepted")
	}
	ok := strings.Repeat("(", 20) + "number" + strings.Repeat(")", 20)
	if _, err := ParseType(ok); err != nil {
		t.Fatalf("reasonable nested type rejected: %v", err)
	}
}

func TestRound4GenericConstraintFunctionReturnLists(t *testing.T) {
	gps, err := ParseGenericTag(DocTag{Name: "generic", Args: `T: fun(): number, string`})
	if err != nil {
		t.Fatalf("generic function constraint parse: %v", err)
	}
	if len(gps) != 1 || gps[0].Name != "T" || gps[0].Constraint == nil || gps[0].Constraint.Kind != TypeFunction || len(gps[0].Constraint.Returns) != 2 {
		t.Fatalf("generic function constraint parsing = %+v", gps)
	}
	gps, err = ParseGenericTag(DocTag{Name: "generic", Args: `T: fun(): number, string, U: boolean`})
	if err != nil || len(gps) != 2 || gps[0].Name != "T" || len(gps[0].Constraint.Returns) != 2 || gps[1].Name != "U" || gps[1].Constraint == nil {
		t.Fatalf("mixed generic function + second generic parsing = %+v err=%v", gps, err)
	}
	cls, err := ParseClassTag(DocTag{Name: "class", Args: `Box<T: fun(): number, string>`})
	if err != nil {
		t.Fatalf("class generic function constraint parse: %v", err)
	}
	if len(cls.GenericDefs) != 1 || cls.GenericDefs[0].Constraint == nil || cls.GenericDefs[0].Constraint.Kind != TypeFunction || len(cls.GenericDefs[0].Constraint.Returns) != 2 {
		t.Fatalf("class generic function constraint parsing = %+v", cls.GenericDefs)
	}
}

func TestReviewRound5BareGenericAfterFunctionConstraint(t *testing.T) {
	gps, err := ParseGenericTag(DocTag{Name: "generic", Args: `T: fun(): number, U`})
	if err != nil {
		t.Fatalf("generic function + bare param parse: %v", err)
	}
	if len(gps) != 2 || gps[0].Name != "T" || gps[0].Constraint == nil || len(gps[0].Constraint.Returns) != 1 || gps[1].Name != "U" {
		t.Fatalf("bare generic after function constraint = %+v", gps)
	}
	cls, err := ParseClassTag(DocTag{Name: "class", Args: `Box<T: fun(): number, U>`})
	if err != nil || len(cls.GenericDefs) != 2 || cls.GenericDefs[1].Name != "U" {
		t.Fatalf("class bare generic after function constraint = %+v err=%v", cls.GenericDefs, err)
	}
	typ, err := ParseType(`[[x]]`)
	if err != nil || typ.Kind != TypeLiteral || typ.Literal != `[[x]]` {
		t.Fatalf("long-string type literal = %+v err=%v", typ, err)
	}
}
