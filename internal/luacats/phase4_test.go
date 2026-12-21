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
