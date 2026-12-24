package assembly

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

type mockFS struct {
	files map[string][]byte
	dirs  map[string]bool
}

// mockPathKey normalizes fixture paths so POSIX-style keys like
// "/cart/lib.lua" match filepath.Clean targets on Windows and vice versa.
func mockPathKey(p string) string {
	p = filepath.ToSlash(filepath.Clean(p))
	if len(p) >= 2 && p[1] == ':' {
		p = p[2:]
	}
	return p
}

func (m *mockFS) Stat(path string) (FileInfo, error) {
	want := mockPathKey(path)
	for k := range m.dirs {
		if mockPathKey(k) == want {
			return FileInfo{IsDir: true}, nil
		}
	}
	for k := range m.files {
		if mockPathKey(k) == want {
			return FileInfo{IsRegular: true}, nil
		}
	}
	return FileInfo{}, errors.New("missing")
}
func (m *mockFS) ReadFile(path string) ([]byte, error) {
	if d, ok := m.files[path]; ok {
		return d, nil
	}
	want := mockPathKey(path)
	for k, d := range m.files {
		if mockPathKey(k) == want {
			return d, nil
		}
	}
	return nil, errors.New("missing")
}
func (m *mockFS) URI(path string) string { return source.FileURI(path) }

func cartBytes(code string) []byte {
	return []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code)
}

func counts(a *Assembled) (int, int) {
	tree := parser.Parse(a.Text)
	return counting.CountTokens(tree.Tokens).Total, counting.CountChars(a.Text)
}

func TestBasicIncludeFixtureMatchesOracle(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "includes", "basic")
	data, err := os.ReadFile(filepath.Join(dir, "main.p8"))
	if err != nil {
		t.Fatal(err)
	}
	root := Root{Kind: RootCart, URI: source.FileURI(filepath.Join(dir, "main.p8")), Path: filepath.Join(dir, "main.p8"), Data: data}
	a := Assemble(root, OSResolver{})
	if len(a.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	tok, chars := counts(a)
	if tok != 43 || chars != 282 {
		t.Fatalf("counts = %d/%d, want 43/282; flat=%q", tok, chars, a.Text)
	}
	if len(a.Contributors) != 3 {
		t.Fatalf("contributors = %+v", a.Contributors)
	}
	if a.Contributors[1].Label != "Tab 2 (second tab)" || a.Contributors[2].Kind != "file" {
		t.Fatalf("contributors = %+v", a.Contributors)
	}
}

func TestPlaintextIncludeReplacementAndNormalization(t *testing.T) {
	cases := []struct {
		name    string
		main    string
		lib     string
		libPath string
		wantTok int
		wantCh  int
		wantSub string
	}{
		{"no-newline", "#include liba.lua\nb=2", "a=1", "/cart/liba.lua", 6, 9, "\na=1\n\nb=2"},
		{"with-newline", "#include liba.lua\nb=2", "a=1\n", "/cart/liba.lua", 6, 10, "\na=1\n\n\nb=2"},
		{"two-newlines", "#include liba.lua\nb=2", "a=1\n\n", "/cart/liba.lua", 6, 11, ""},
		{"empty", "#include liba.lua\nb=2", "", "/cart/liba.lua", 3, 6, "\n\n\nb=2"},
		{"leading-space", "  #include liba.lua\nb=2", "a=1", "/cart/liba.lua", 6, 9, ""},
		{"multiple-spaces", "#include   liba.lua\nb=2", "a=1", "/cart/liba.lua", 6, 9, ""},
		{"space-filename", "#include my lib.lua\nb=2", "a=1", "/cart/my lib.lua", 6, 9, ""},
		{"crlf-main", "#include liba.lua\r\nb=2\r\n", "a=1\n", "/cart/liba.lua", 6, 10, ""},
		{"crlf-lib", "#include liba.lua\nb=2\n", "a=1\r\n", "/cart/liba.lua", 6, 10, ""},
		{"trailing-lib", "#include liba.lua", "a=1", "/cart/liba.lua", 3, 6, "\na=1\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := &mockFS{files: map[string][]byte{tc.libPath: []byte(tc.lib)}}
			a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(tc.main)}, fs)
			if len(a.Diagnostics) != 0 {
				t.Fatalf("diagnostics = %+v", a.Diagnostics)
			}
			tok, ch := counts(a)
			if tok != tc.wantTok || ch != tc.wantCh {
				t.Fatalf("counts = %d/%d, want %d/%d flat=%q", tok, ch, tc.wantTok, tc.wantCh, a.Text)
			}
			if tc.wantSub != "" && string(a.Text) != tc.wantSub {
				t.Fatalf("flat = %q, want %q", a.Text, tc.wantSub)
			}
		})
	}
}

func TestP8IncludeTabSelectionAndMarkers(t *testing.T) {
	target := string(cartBytes("a=1\n-->8\nb=2\n"))
	cases := []struct {
		sel     string
		wantTok int
		wantCh  int
		want    string
	}{
		{"all", 6, 7, "a=1b=2\n"},
		{"0", 3, 4, "a=1\n"},
		{"1", 3, 4, "b=2\n"},
	}
	for _, tc := range cases {
		fs := &mockFS{files: map[string][]byte{"/cart/tabs.p8": []byte(target)}}
		sel := "tabs.p8"
		if tc.sel != "all" {
			sel += ":" + tc.sel
		}
		a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include " + sel + "\n")}, fs)
		tok, ch := counts(a)
		if tok != tc.wantTok || ch != tc.wantCh {
			t.Fatalf("%s counts = %d/%d, want %d/%d flat=%q diags=%+v", tc.sel, tok, ch, tc.wantTok, tc.wantCh, a.Text, a.Diagnostics)
		}
		if string(a.Text) != tc.want {
			t.Errorf("%s flat = %q, want %q", tc.sel, a.Text, tc.want)
		}
	}
	fs := &mockFS{files: map[string][]byte{"/cart/tabs.p8": []byte(target)}}
	a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include tabs.p8:3\n")}, fs)
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-invalid-tab" || a.Diagnostics[0].Severity != source.SeverityError {
		t.Fatalf("invalid tab diagnostics = %+v", a.Diagnostics)
	}
	if len(a.Text) != 0 {
		t.Fatalf("invalid tab produced flat bytes %q", a.Text)
	}
}

func TestIncludeErrorsNestedRepeatedSelfAndUnsupported(t *testing.T) {
	fs := &mockFS{
		files: map[string][]byte{
			"/cart/lib.lua":    []byte("a=1\n#include other.lua\nb=2"),
			"/cart/other.lua":  []byte("c=3"),
			"/cart/bin.p8.png": []byte("binary"),
			"/cart/tabs.p8":    cartBytes("a=1\n-->8\nb=2\n"),
		},
		dirs: map[string]bool{"/cart/adir": true},
	}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include missing.lua\n#include lib.lua\n#include lib.lua\n#include bin.p8.png\n#include adir\n#include tabs.p8:abc\n")}
	a := Assemble(root, fs)
	codes := map[string]int{}
	for _, d := range a.Diagnostics {
		codes[d.Code]++
	}
	want := map[string]int{"include-not-found": 1, "include-nested": 2, "include-unsupported": 2, "include-invalid-tab": 1}
	for k, v := range want {
		if codes[k] != v {
			t.Errorf("diagnostic %s count = %d, want %d; all=%+v", k, codes[k], v, a.Diagnostics)
		}
	}
	// lib.lua repeated expands both times; nested include stays verbatim and
	// produces two suppressed syntax spans.
	if !strings.Contains(string(a.Text), "a=1\n#include other.lua\nb=2") {
		t.Fatalf("flat = %q, missing repeated lib", a.Text)
	}
	if len(a.SuppressedSyntaxSpans) != 2 {
		t.Fatalf("suppressed spans = %+v, want 2", a.SuppressedSyntaxSpans)
	}
	// Two lib diagnostics point at included file origin.
	nestedURI := source.FileURI("/cart/lib.lua")
	found := 0
	for _, d := range a.Diagnostics {
		if d.Code == "include-nested" && d.URI == nestedURI {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("nested diagnostics on lib URI = %d, want 2", found)
	}
	// Contributors aggregate lib.lua once.
	var fileURIs []string
	for _, c := range a.Contributors {
		if c.Kind == "file" {
			fileURIs = append(fileURIs, filepath.Base(c.URI))
		}
	}
	if len(fileURIs) != 1 || fileURIs[0] != "lib.lua" {
		t.Fatalf("file contributors = %v, want lib.lua", fileURIs)
	}
	// Self-include expands once and its copied directive is diagnosed/left.
	selfRoot := Root{Kind: RootCart, URI: "file:///cart/self.p8", Path: "/cart/self.p8", Data: cartBytes("#include self.p8\n")}
	fs.files["/cart/self.p8"] = selfRoot.Data
	self := Assemble(selfRoot, fs)
	if len(self.Diagnostics) != 1 || self.Diagnostics[0].Code != "include-nested" || self.Diagnostics[0].URI != source.FileURI("/cart/self.p8") {
		t.Fatalf("self diagnostics = %+v", self.Diagnostics)
	}
	if !strings.Contains(string(self.Text), "#include self.p8") || len(self.SuppressedSyntaxSpans) != 1 {
		t.Fatalf("self flat/suppress = %q %+v", self.Text, self.SuppressedSyntaxSpans)
	}
}

func TestLuaRootExpandsIncludesAndBareCRForbiddenTargets(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/proj/lib.lua": []byte("a=1\n")}}
	a := Assemble(Root{Kind: RootStandalone, URI: "file:///proj/main.lua", Path: "/proj/main.lua", Data: []byte("b=2\n#include lib.lua\n")}, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	if !strings.Contains(string(a.Text), "a=1") {
		t.Fatalf("flat = %q, include not expanded", a.Text)
	}
}

func TestSourceMapRoundTripsSegmentsAndBoundaries(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("x=1")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("a=0\n#include lib.lua\nb=2")}
	a := Assemble(root, fs)
	m := a.Map
	if len(a.Text) == 0 || len(m.Segments) == 0 {
		t.Fatal("expected non-empty assembly")
	}
	// Segments contiguous partition.
	pos := 0
	for i, seg := range m.Segments {
		if seg.FlatStart != pos || seg.FlatEnd < seg.FlatStart {
			t.Fatalf("segment %d not contiguous: %+v (want start %d)", i, seg, pos)
		}
		if seg.Kind != SegmentSynthetic {
			if seg.FlatEnd-seg.FlatStart != seg.OriginEnd-seg.OriginStart {
				t.Fatalf("non-synthetic segment not verbatim: %+v", seg)
			}
		}
		pos = seg.FlatEnd
	}
	if pos != len(a.Text) {
		t.Fatalf("segments end %d != flat len %d", pos, len(a.Text))
	}
	for off := 0; off < len(a.Text); off++ {
		if p, ok := m.FlatToOrigin(off); ok {
			backs := m.OriginToFlat(p.URI, p.Offset)
			found := false
			for _, b := range backs {
				if b.Offset == off {
					found = true
				}
			}
			if !found {
				t.Errorf("flat %d -> %s:%d not in OriginToFlat %+v", off, p.URI, p.Offset, backs)
			}
		}
	}
	if _, ok := m.FlatToOrigin(-1); ok {
		t.Error("negative offset mapped")
	}
	if _, ok := m.FlatToOrigin(len(a.Text)); ok {
		t.Error("EOF offset mapped")
	}
	libURI := source.FileURI("/cart/lib.lua")
	if segs := m.SegmentsForOrigin(libURI); len(segs) != 1 {
		t.Fatalf("lib segments = %+v", segs)
	}
	// Span mapping stays within segment and handles zero-width at EOF.
	libSeg := m.SegmentsForOrigin(libURI)[0]
	uri, sp, ok := m.MapSpan(source.Span{Start: libSeg.FlatStart, End: libSeg.FlatEnd})
	if !ok || uri != libURI || sp.Start != libSeg.OriginStart || sp.End != libSeg.OriginEnd {
		t.Fatalf("MapSpan = %s %+v %v, want %s %d..%d", uri, sp, ok, libURI, libSeg.OriginStart, libSeg.OriginEnd)
	}
	if _, _, ok := m.MapSpan(source.Span{Start: len(a.Text), End: len(a.Text)}); !ok {
		t.Fatal("zero-width EOF span did not map")
	}
}

func TestNestedIncludeSyntaxSuppressionInParser(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("#include other.lua\n")}}
	a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include lib.lua\n")}, fs)
	if len(a.SuppressedSyntaxSpans) != 1 {
		t.Fatalf("suppression spans = %+v", a.SuppressedSyntaxSpans)
	}
	tree := parser.Parse(a.Text)
	if len(tree.Diagnostics) == 0 {
		t.Fatal("expected raw parser diagnostics on nested #include line")
	}
	supp := a.SuppressedSyntaxSpans[0]
	for _, d := range tree.Diagnostics {
		if !(d.Span.Start >= supp.Start && d.Span.End <= supp.End) {
			t.Errorf("parser diagnostic %+v lies outside suppression span %+v", d, supp)
		}
	}
}

func TestIncludeTargetPathForms(t *testing.T) {
	if got := parseIncludeTarget("tabs.p8:2"); !got.isP8 || !got.hasTab || got.tabSuffix != "2" || got.path != "tabs.p8" {
		t.Fatalf("parseIncludeTarget = %+v", got)
	}
	if got := parseIncludeTarget("a.p8.png"); !got.unsupported {
		t.Fatalf("binary target not unsupported: %+v", got)
	}
	// Unicode case lowering must not shift byte indexes in selector slicing.
	if got := parseIncludeTarget("İ.p8:"); got.path != "İ.p8" || got.tabSuffix != "" || !got.isP8 || !got.hasTab {
		t.Fatalf("unicode target = %+v", got)
	}
	// .p8: selector must be a trailing component; earlier path colons and a
	// trailing .p8 extension remain plain paths/carts.
	if got := parseIncludeTarget("dir.p8:1/lib.lua"); got.isP8 || got.hasTab || got.path != "dir.p8:1/lib.lua" {
		t.Fatalf("path-component colon misclassified: %+v", got)
	}
	if got := parseIncludeTarget("notes.p8:1.p8"); !got.isP8 || got.hasTab || got.path != "notes.p8:1.p8" {
		t.Fatalf("p8 suffix path misclassified: %+v", got)
	}
	if _, ok := parseDirectiveLine([]byte("#include lib.lua")); !ok {
		t.Fatal("lowercase directive rejected")
	}
	for _, line := range []string{"#INCLUDE lib.lua", "#include\tlib.lua", "# include lib.lua", "#includelib.lua", "#include   "} {
		if fn, ok := parseDirectiveLine([]byte(line)); ok {
			t.Errorf("parseDirectiveLine(%q) = %q, want rejected", line, fn)
		}
	}
	if fn, ok := parseDirectiveLine([]byte(" \t#INCLUDE no")); ok {
		t.Errorf("uppercase directive accepted: %q", fn)
	}
}

var _ = fmt.Sprintf

type countCase struct {
	name   string
	files  map[string]string
	main   string
	tokens int
	chars  int
}

func TestProbedIncludeAndTabOracleCounts(t *testing.T) {
	rootMain := func(code string) string { return string(cartBytes(code)) }
	targetCart := func(code string) string { return string(cartBytes(code)) }
	cases := []countCase{
		// Probe info2: plaintext replacement/newline/CRLF and .p8 basic cases.
		{"base", nil, `a=1` + "\n" + `b=2`, 6, 7},
		{"lib-no-nl", map[string]string{"/cart/liba.lua": "a=1"}, `#include liba.lua` + "\n" + `b=2`, 6, 9},
		{"lib-nl", map[string]string{"/cart/libb.lua": "a=1\n"}, `#include libb.lua` + "\n" + `b=2`, 6, 10},
		{"lib-2nl", map[string]string{"/cart/libc.lua": "a=1\n\n"}, `#include libc.lua` + "\n" + `b=2`, 6, 11},
		{"lib-empty", map[string]string{"/cart/libd.lua": ""}, `#include libd.lua` + "\n" + `b=2`, 3, 6},
		{"lib-only", map[string]string{"/cart/libe.lua": "a=1"}, `#include libe.lua`, 3, 6},
		{"lib-only-nl", map[string]string{"/cart/libf.lua": "a=1\n"}, `#include libf.lua` + "\n", 3, 7},
		{"crlf-main", map[string]string{"/cart/libg.lua": "a=1\n"}, "#include libg.lua\r\nb=2\r\n", 6, 10},
		{"crlf-lib", map[string]string{"/cart/libh.lua": "a=1\r\n"}, "#include libh.lua\nb=2\n", 6, 10},
		{"crlf-both", map[string]string{"/cart/libi.lua": "a=1\r\n"}, "#include libi.lua\r\nb=2\r\n", 6, 10},
		{"p8-all-tabs", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `#include tabsa.p8`, 6, 7},
		{"p8-tab0", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `#include tabsa.p8:0`, 3, 4},
		{"p8-tab1", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `#include tabsa.p8:1`, 3, 4},
		{"p8-multi-lua", map[string]string{"/cart/multia.p8": targetCart("a=1\n") + "__lua__\nb=2\n"}, `#include multia.p8`, 6, 8},
		{"leading-space", map[string]string{"/cart/liba.lua": "a=1"}, "  #include liba.lua\nb=2", 6, 9},
		{"multi-space", map[string]string{"/cart/liba.lua": "a=1"}, "#include   liba.lua\nb=2", 6, 9},
		{"tab-separator-not-directive", map[string]string{"/cart/liba.lua": "a=1"}, "#include\tliba.lua\nb=2", 7, 21},
		{"uppercase-not-directive", map[string]string{"/cart/liba.lua": "a=1"}, "#INCLUDE liba.lua\nb=2", 7, 21},
		{"duplicate-lua", nil, "", 6, 7},
		{"marker-exact", nil, "printh(\"T0\")\n-->8\nprinth(\"T1\")\n", 6, 30},
		{"marker-lead-not-exact", nil, "printh(\"T0\")\n -->8\nprinth(\"T1\")\n", 6, 31},
		{"marker-suffix-not-exact", nil, "printh(\"T0\")\n-->8 extra\nprinth(\"T1\")\n", 6, 36},

		// Probe info3: pre/post lines around includes.
		{"pre-post", nil, `m=0` + "\na=1\nb=2", 9, 11},
		{"lib-pre-post", map[string]string{"/cart/liba.lua": "x=1"}, `m=0` + "\n#include liba.lua\nb=2", 9, 13},
		{"lib-pre-post-nl", map[string]string{"/cart/liba.lua": "x=1"}, `m=0` + "\n#include liba.lua\nb=2\n", 9, 13},
		{"lib-pre-post-libnl", map[string]string{"/cart/libnl.lua": "x=1\n"}, `m=0` + "\n#include libnl.lua\nb=2", 9, 14},
		{"lib-empty-mid", map[string]string{"/cart/empty.lua": ""}, `m=0` + "\n#include empty.lua\nb=2", 6, 10},
		{"p8-pre-post", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `m=0` + "\n#include tabsa.p8\nn=3", 12, 14},
		{"p8-pre-post-nl", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `m=0` + "\n#include tabsa.p8\nn=3\n", 12, 14},
		{"p8-no-final-target", map[string]string{"/cart/tabsb.p8": targetCart("a=1\n-->8\nb=2")}, `#include tabsb.p8`, 6, 7},
		{"p8-t0-no-final-target", map[string]string{"/cart/tabsb.p8": targetCart("a=1\n-->8\nb=2")}, `#include tabsb.p8:0`, 3, 4},
		{"p8-t1-no-final-target", map[string]string{"/cart/tabsb.p8": targetCart("a=1\n-->8\nb=2")}, `#include tabsb.p8:1`, 3, 4},
		{"p8-crlf", map[string]string{"/cart/tabsc.p8": targetCart("a=1\r\n-->8\r\nb=2\r\n")}, `#include tabsc.p8`, 6, 7},
		{"p8-t0-crlf", map[string]string{"/cart/tabsc.p8": targetCart("a=1\r\n-->8\r\nb=2\r\n")}, `#include tabsc.p8:0`, 3, 4},
		{"p8-multi", map[string]string{"/cart/multi.p8": targetCart("a=1\n") + "__lua__\nb=2\n"}, `#include multi.p8`, 6, 8},
		{"p8-multi-post", map[string]string{"/cart/multi.p8": targetCart("a=1\n") + "__lua__\nb=2\n"}, `#include multi.p8` + "\n" + `n=3`, 9, 11},

		// Probe info4: selected tabs with code after include.
		{"t0-post", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `#include tabsa.p8:0` + "\n" + `n=3`, 6, 7},
		{"t1-post", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `#include tabsa.p8:1` + "\n" + `n=3`, 6, 7},
		{"pre-t0-post", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `m=0` + "\n#include tabsa.p8:0\nn=3", 9, 11},
		{"pre-t1-post", map[string]string{"/cart/tabsa.p8": targetCart("a=1\n-->8\nb=2\n")}, `m=0` + "\n#include tabsa.p8:1\nn=3", 9, 11},
		{"tabs2-all", map[string]string{"/cart/tabs2.p8": targetCart("a=1\nc=3\n-->8\nb=2\n")}, `#include tabs2.p8`, 9, 11},
		{"tabs2-t0", map[string]string{"/cart/tabs2.p8": targetCart("a=1\nc=3\n-->8\nb=2\n")}, `#include tabs2.p8:0`, 6, 8},
		{"tabs2-t1", map[string]string{"/cart/tabs2.p8": targetCart("a=1\nc=3\n-->8\nb=2\n")}, `#include tabs2.p8:1`, 3, 4},
		{"tabs2-t0-post", map[string]string{"/cart/tabs2.p8": targetCart("a=1\nc=3\n-->8\nb=2\n")}, `#include tabs2.p8:0` + "\n" + `n=3`, 9, 11},

		// Probe info5 + edge probes: leading/trailing/consecutive markers.
		{"one-all", map[string]string{"/cart/one.p8": targetCart("a=1")}, `#include one.p8`, 3, 4},
		{"one-t0", map[string]string{"/cart/one.p8": targetCart("a=1")}, `#include one.p8:0`, 3, 4},
		{"onenl-t0", map[string]string{"/cart/onenl.p8": targetCart("a=1\n")}, `#include onenl.p8:0`, 3, 4},
		{"two-all", map[string]string{"/cart/two.p8": targetCart("a=1\nb=2")}, `#include two.p8`, 6, 8},
		{"twonl-t0", map[string]string{"/cart/twonl.p8": targetCart("a=1\nb=2\n")}, `#include twonl.p8:0`, 6, 8},
		{"mark0-t0", map[string]string{"/cart/mark0.p8": targetCart("-->8\nb=2\n")}, `#include mark0.p8:0`, 3, 9},
		{"mark1-t0", map[string]string{"/cart/mark1.p8": targetCart("a=1\n-->8\n")}, `#include mark1.p8:0`, 3, 9},
		{"mark2-t0", map[string]string{"/cart/mark2.p8": targetCart("a=1\n-->8\nb=2\nc=3\n")}, `#include mark2.p8:0`, 3, 4},
		{"mark2-t1", map[string]string{"/cart/mark2.p8": targetCart("a=1\n-->8\nb=2\nc=3\n")}, `#include mark2.p8:1`, 6, 8},
		{"mark2-all", map[string]string{"/cart/mark2.p8": targetCart("a=1\n-->8\nb=2\nc=3\n")}, `#include mark2.p8`, 9, 11},
		{"mark2-t1-post", map[string]string{"/cart/mark2.p8": targetCart("a=1\n-->8\nb=2\nc=3\n")}, `#include mark2.p8:1` + "\n" + `n=3`, 9, 11},
		{"mark2-all-post", map[string]string{"/cart/mark2.p8": targetCart("a=1\n-->8\nb=2\nc=3\n")}, `#include mark2.p8` + "\n" + `n=3`, 12, 14},
		{"blank-lead-t0", map[string]string{"/cart/blank.p8": targetCart("\n-->8\nb=2\n")}, `#include blank.p8:0`, 0, 1},
		{"blank-lead-t1", map[string]string{"/cart/blank.p8": targetCart("\n-->8\nb=2\n")}, `#include blank.p8:1`, 3, 4},
		{"blank-lead-all", map[string]string{"/cart/blank.p8": targetCart("\n-->8\nb=2\n")}, `#include blank.p8`, 3, 4},
		{"only-marker-all", map[string]string{"/cart/only.p8": targetCart("-->8\n")}, `#include only.p8`, 0, 5},
		{"empty-middle-t0", map[string]string{"/cart/empty2.p8": targetCart("a=1\n-->8\n-->8\nb=2\n")}, `#include empty2.p8:0`, 3, 4},
		{"empty-middle-t1", map[string]string{"/cart/empty2.p8": targetCart("a=1\n-->8\n-->8\nb=2\n")}, `#include empty2.p8:1`, 3, 9},
		{"empty-middle-all", map[string]string{"/cart/empty2.p8": targetCart("a=1\n-->8\n-->8\nb=2\n")}, `#include empty2.p8`, 6, 12},
		{"trailing-blank-t1", map[string]string{"/cart/t1.p8": targetCart("a=1\n-->8\n\n")}, `#include t1.p8:1`, 0, 1},
		{"trailing-blank-all", map[string]string{"/cart/t1.p8": targetCart("a=1\n-->8\n\n")}, `#include t1.p8`, 3, 4},
		{"trailing-no-nl-t0", map[string]string{"/cart/t3.p8": targetCart("a=1\n-->8")}, `#include t3.p8:0`, 3, 9},
		{"comment-tab", map[string]string{"/cart/t7.p8": targetCart("a=1\n-->8\n-- c\n")}, `#include t7.p8:1`, 0, 5},
		{"blank-around-t0", map[string]string{"/cart/t8.p8": targetCart("a=1\n\n-->8\n\nb=2\n")}, `#include t8.p8:0`, 3, 5},
		{"blank-around-all", map[string]string{"/cart/t8.p8": targetCart("a=1\n\n-->8\n\nb=2\n")}, `#include t8.p8`, 6, 9},
		{"double-leading-t0", map[string]string{"/cart/t9.p8": targetCart("-->8\n-->8\nb=2\n")}, `#include t9.p8:0`, 0, 5},
		{"double-leading-t1", map[string]string{"/cart/t9.p8": targetCart("-->8\n-->8\nb=2\n")}, `#include t9.p8:1`, 3, 4},
		{"double-leading-all", map[string]string{"/cart/t9.p8": targetCart("-->8\n-->8\nb=2\n")}, `#include t9.p8`, 0, 8},
		{"leading-blank-blank-t0", map[string]string{"/cart/t6.p8": targetCart("\n\n-->8\nb=2\n")}, `#include t6.p8:0`, 0, 2},
		{"leading-blank-blank-all", map[string]string{"/cart/t6.p8": targetCart("\n\n-->8\nb=2\n")}, `#include t6.p8`, 3, 5},
		{"comment-space-t1", map[string]string{"/cart/t2.p8": targetCart("a=1\n-->8\n \n")}, `#include t2.p8:1`, 0, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string][]byte{}
			for p, v := range tc.files {
				files[p] = []byte(v)
			}
			fs := &mockFS{files: files}
			main := tc.main
			if tc.name == "duplicate-lua" {
				// Build duplicate __lua__ cart directly.
				main = "a=1\n"
				root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8",
					Data: []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + main + "__lua__\nb=2\n")}
				a := Assemble(root, fs)
				tok, ch := counts(a)
				if tok != tc.tokens || ch != tc.chars {
					t.Fatalf("counts = %d/%d, want %d/%d flat=%q", tok, ch, tc.tokens, tc.chars, a.Text)
				}
				return
			}
			root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: []byte(rootMain(main))}
			a := Assemble(root, fs)
			tok, ch := counts(a)
			if tok != tc.tokens || ch != tc.chars {
				t.Fatalf("counts = %d/%d, want %d/%d flat=%q diags=%+v", tok, ch, tc.tokens, tc.chars, a.Text, a.Diagnostics)
			}
		})
	}
}

func TestQuirksLoaderFixturesMatchOracleCounts(t *testing.T) {
	cases := []struct {
		path   string
		tokens int
		chars  int
	}{
		{"testdata/quirks/loader-crlf/main.p8", 6, 7},
		{"testdata/quirks/loader-bare-cr/main.p8", 4, 5},
		{"testdata/quirks/loader-trailing-newline/main.p8", 3, 4},
		{"testdata/quirks/loader-nul/main.p8", 6, 12},
		{"testdata/quirks/id-case/main.p8", 3, 5},
		{"testdata/includes/basic/main.p8", 43, 282},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			abs, err := filepath.Abs(filepath.Join("..", "..", tc.path))
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				t.Fatal(err)
			}
			a := Assemble(Root{Kind: RootCart, URI: source.FileURI(abs), Path: abs, Data: data}, OSResolver{})
			tok, ch := counts(a)
			if tok != tc.tokens || ch != tc.chars {
				t.Fatalf("counts = %d/%d, want %d/%d flat=%q diags=%+v", tok, ch, tc.tokens, tc.chars, a.Text, a.Diagnostics)
			}
		})
	}
}

func TestRepeatedIncludesAndSyntheticMapRules(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/a.lua": []byte("x=1")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include a.lua\n#include a.lua\nb=2")}
	a := Assemble(root, fs)
	// Flat: \nx=1\n\n\nx=1\n\nb=2
	if string(a.Text) != "\nx=1\n\n\nx=1\n\nb=2" {
		t.Fatalf("flat = %q", a.Text)
	}
	if len(a.Contributors) != 2 {
		t.Fatalf("contributors = %+v", a.Contributors)
	}
	rootTab, fileContrib := a.Contributors[0], a.Contributors[1]
	if len(rootTab.Spans) != 1 || string(rootTab.Spans[0].Slice(a.Text)) != "b=2" {
		t.Errorf("root contributor spans = %+v", rootTab.Spans)
	}
	if len(fileContrib.Spans) != 1 || string(fileContrib.Spans[0].Slice(a.Text)) != "\nx=1\n\n\nx=1\n\n" {
		t.Fatalf("repeated include merged spans = %+v", fileContrib.Spans)
	}
	// Synthetic prefix is not mapped; mapped origin offsets round trip to both
	// repeated include occurrences sorted by flat offset.
	if _, ok := a.Map.FlatToOrigin(0); ok {
		t.Error("synthetic offset mapped to origin")
	}
	libURI := source.FileURI("/cart/a.lua")
	if pos, ok := a.Map.FlatToOrigin(1); !ok || pos.URI != libURI || pos.Offset != 0 {
		t.Fatalf("FlatToOrigin(1) = %+v, %v", pos, ok)
	}
	flats := a.Map.OriginToFlat(libURI, 0)
	if len(flats) != 2 || flats[0].Offset != 1 || flats[1].Offset != 7 {
		t.Fatalf("OriginToFlat(a,0) = %+v", flats)
	}
	for _, p := range flats {
		if pos, ok := a.Map.FlatToOrigin(p.Offset); !ok || pos.Offset != 0 {
			t.Errorf("round trip flat %d -> %+v %v", p.Offset, pos, ok)
		}
	}
	// Segment boundary ends map to their origin end.
	for i, seg := range a.Map.Segments {
		if seg.Kind == SegmentSynthetic {
			continue
		}
		uri, sp, ok := a.Map.MapSpan(source.Span{Start: seg.FlatStart, End: seg.FlatEnd})
		if !ok || uri != seg.OriginURI || sp.Start != seg.OriginStart || sp.End != seg.OriginEnd {
			t.Errorf("segment %d map = %s %+v %v", i, uri, sp, ok)
		}
	}
	// Origin end boundary results include range ends and sort deterministically.
	ends := a.Map.OriginToFlat(libURI, 3)
	if len(ends) < 2 || ends[0].Offset >= ends[1].Offset {
		t.Errorf("origin end boundary flats = %+v", ends)
	}
	if _, ok := a.Map.FlatToOrigin(-1); ok {
		t.Error("negative offset mapped")
	}
	if _, ok := a.Map.FlatToOrigin(len(a.Text)); ok {
		t.Error("EOF offset mapped")
	}
}

type fuzzResolver struct{}

func (fuzzResolver) Stat(string) (FileInfo, error)   { return FileInfo{IsRegular: true}, nil }
func (fuzzResolver) ReadFile(string) ([]byte, error) { return []byte("x=1\n-->8\ny=2\n"), nil }
func (fuzzResolver) URI(path string) string          { return source.FileURI(path) }

func FuzzAssembly(f *testing.F) {
	f.Add([]byte("a=1\n#include lib.lua\nb=2"))
	f.Add([]byte("#include tabs.p8:1\n"))
	f.Add([]byte("s=[[\n#include x\n]]\n"))
	f.Fuzz(func(t *testing.T, code []byte) {
		root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(string(code))}
		a := Assemble(root, fuzzResolver{})
		if a.Map == nil || a.AssembledLenMismatch() {
			t.Fatal("assembled map length mismatch")
		}
		pos := 0
		for i, seg := range a.Map.Segments {
			if seg.FlatStart != pos || seg.FlatEnd < seg.FlatStart || seg.FlatEnd > len(a.Text) {
				t.Fatalf("segment %d not contiguous: %+v (want start %d, len %d)", i, seg, pos, len(a.Text))
			}
			if seg.Kind != SegmentSynthetic {
				if seg.FlatEnd-seg.FlatStart != seg.OriginEnd-seg.OriginStart {
					t.Fatalf("non-synthetic segment not verbatim: %+v", seg)
				}
			}
			pos = seg.FlatEnd
		}
		if pos != len(a.Text) {
			t.Fatalf("segments end %d != flat len %d", pos, len(a.Text))
		}
		for off := 0; off < len(a.Text); off++ {
			if p, ok := a.Map.FlatToOrigin(off); ok {
				backs := a.Map.OriginToFlat(p.URI, p.Offset)
				found := false
				for _, b := range backs {
					if b.Offset == off {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("flat %d -> %+v missing from OriginToFlat %+v", off, p, backs)
				}
			}
		}
		for _, d := range a.Diagnostics {
			if d.Span.Start < 0 || d.Span.End < d.Span.Start {
				t.Fatalf("invalid include diagnostic span: %+v", d)
			}
		}
	})
}

func TestMapSpanAcrossSyntheticRepeatedIncludeClampsToOriginSegment(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("--[[")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include lib.lua\n#include lib.lua\nb=2")}
	a := Assemble(root, fs)
	// Flat starts with synthetic newline, then both copies of lib, wrappers, b=2.
	libURI := source.FileURI("/cart/lib.lua")
	segs := a.Map.SegmentsForOrigin(libURI)
	if len(segs) != 2 {
		t.Fatalf("lib segments = %+v", segs)
	}
	first := segs[0]
	uri, sp, ok := a.Map.MapSpan(source.Span{Start: first.FlatStart, End: len(a.Text)})
	if !ok || uri != libURI || sp.Start != first.OriginStart || sp.End != first.OriginEnd || sp.End <= sp.Start {
		t.Fatalf("crossing span map = %s %+v %v, want %s %d..%d", uri, sp, ok, libURI, first.OriginStart, first.OriginEnd)
	}
}

func TestIncludeRejectsNonRegularFilesAndEmptyP8Tab(t *testing.T) {
	// A resolver reporting a non-regular file yields include-not-found.
	bad := nonRegularResolver{}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include pipe")}
	a := Assemble(root, bad)
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-not-found" || !strings.Contains(a.Diagnostics[0].Message, "not a regular file") {
		t.Fatalf("non-regular diagnostics = %+v", a.Diagnostics)
	}
	// A .p8 target with an existing empty __lua__ section has tab 0, which
	// selects empty content rather than an invalid-tab diagnostic.
	fs := &mockFS{files: map[string][]byte{"/cart/empty.p8": cartBytes("")}}
	root = Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include empty.p8:0")}
	a = Assemble(root, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("empty tab diagnostics = %+v", a.Diagnostics)
	}
	if len(a.Text) != 0 {
		t.Fatalf("empty tab flat = %q, want empty", a.Text)
	}
}

type nonRegularResolver struct{}

func (nonRegularResolver) Stat(string) (FileInfo, error) { return FileInfo{}, nil }
func (nonRegularResolver) ReadFile(string) ([]byte, error) {
	return nil, errors.New("should not read non-regular file")
}
func (nonRegularResolver) URI(path string) string { return source.FileURI(path) }

func TestDirectiveScanningTracksLuaLexicalContext(t *testing.T) {
	code := strings.Join([]string{
		`s=[[`,
		`#include nope.lua`,
		`]]`,
		`--[[`,
		`#include nope.lua`,
		`]]`,
		`--[==[`,
		`#include nope.lua`,
		`]==]`,
		`-- #include nope.lua`,
		`// #include nope.lua`,
		`ls=[=[`,
		`#include nope.lua`,
		`]=]`,
		`q="\"" .. '#include nope.lua'`,
		`#include lib.lua`,
		`a=1`,
	}, "\n")
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("y=1\n")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(code)}
	a := Assemble(root, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	if len(a.Contributors) != 2 || a.Contributors[1].URI != source.FileURI("/cart/lib.lua") {
		t.Fatalf("contributors = %+v, want only lib.lua external", a.Contributors)
	}
	if !strings.Contains(string(a.Text), "\ny=1\n\n") {
		t.Fatalf("valid directive after strings/comments was not expanded: %q", a.Text)
	}
	if strings.Contains(string(a.Text), "#include lib.lua") {
		t.Fatalf("directive line remained in flat output: %q", a.Text)
	}
	// A directive-like line inside included content gets nested diagnostics
	// only in normal lexical context, not while inside a long string.
	fs = &mockFS{files: map[string][]byte{
		"/cart/inner.lua": []byte("--[[\n#include nope.lua\n]]\n#include real.lua\n"),
	}}
	root = Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include inner.lua\n")}
	a = Assemble(root, fs)
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-nested" {
		t.Fatalf("nested diagnostics = %+v, want one include-nested for real.lua line", a.Diagnostics)
	}
}

func TestDirectiveScannerHandlesZStringContinuation(t *testing.T) {
	code := "s=\"x\\z\n#include nope.lua\n\"\na=1\n#include lib.lua\n"
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("y=2\n")}}
	a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(code)}, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	if len(a.Contributors) != 2 || a.Contributors[1].URI != source.FileURI("/cart/lib.lua") {
		t.Fatalf("contributors = %+v", a.Contributors)
	}
	if !strings.Contains(string(a.Text), "#include nope.lua") {
		t.Fatalf("directive inside \\z string was expanded: %q", a.Text)
	}
	if !strings.Contains(string(a.Text), "\ny=2\n\n") {
		t.Fatalf("real directive after string was not expanded: %q", a.Text)
	}
}

func TestP8AllTabsNestedDirectiveDiagnosticsUseOriginalLines(t *testing.T) {
	files := map[string][]byte{
		"/cart/later.p8":   cartBytes("a=1\n-->8\n#include other.lua\nb=2\n"),
		"/cart/earlier.p8": cartBytes("#include other.lua\n-->8\nb=2\n"),
	}
	fs := &mockFS{files: files}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include later.p8\n#include earlier.p8\nx=1")}
	a := Assemble(root, fs)
	var nested []OriginDiagnostic
	for _, d := range a.Diagnostics {
		if d.Code == "include-nested" {
			nested = append(nested, d)
		}
	}
	if len(nested) != 2 {
		t.Fatalf("nested diagnostics = %+v, want 2", a.Diagnostics)
	}
	laterURI := source.FileURI("/cart/later.p8")
	earlierURI := source.FileURI("/cart/earlier.p8")
	for _, d := range nested {
		switch d.URI {
		case laterURI:
			if !strings.Contains(d.Message, "'other.lua'") {
				t.Errorf("later nested message = %q", d.Message)
			}
		case earlierURI:
			if !strings.Contains(d.Message, "'other.lua'") {
				t.Errorf("earlier nested message = %q", d.Message)
			}
		default:
			t.Errorf("unexpected nested URI %s", d.URI)
		}
	}
	if len(a.SuppressedSyntaxSpans) != 2 {
		t.Fatalf("suppressed syntax spans = %+v, want 2", a.SuppressedSyntaxSpans)
	}
	for _, d := range nested {
		raw := string(fs.files[map[string]string{laterURI: "/cart/later.p8", earlierURI: "/cart/earlier.p8"}[d.URI]])
		start := strings.Index(raw, "#include other.lua")
		if d.Span != (source.Span{Start: start, End: start + len("#include other.lua")}) {
			t.Errorf("nested span for %s = %+v, want %d..%d", d.URI, d.Span, start, start+len("#include other.lua"))
		}
	}
	for _, sp := range a.SuppressedSyntaxSpans {
		if string(sp.Slice(a.Text)) != "#include other.lua" {
			t.Errorf("suppressed flat span = %q, want nested directive line", sp.Slice(a.Text))
		}
	}
	if !strings.Contains(string(a.Text), "a=1#include other.lua\nb=2\n#include other.luab=2\nx=1") {
		t.Fatalf("all-tabs flat text = %q", a.Text)
	}
}

func TestMapSpanExtendsAcrossNormalizedLineEndings(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/crlf.lua": []byte("x=[[\r\na\r\nb")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include crlf.lua")}
	a := Assemble(root, fs)
	libURI := source.FileURI("/cart/crlf.lua")
	segs := a.Map.SegmentsForOrigin(libURI)
	if len(segs) == 0 {
		t.Fatal("no lib segments")
	}
	start := segs[0].FlatStart
	end := segs[len(segs)-1].FlatEnd
	uri, sp, ok := a.Map.MapSpan(source.Span{Start: start, End: end})
	if !ok || uri != libURI || sp.Start != 0 || sp.End != len("x=[[\r\na\r\nb") {
		t.Fatalf("normalized span map = %s %+v %v, want %s 0..%d", uri, sp, ok, libURI, len("x=[[\r\na\r\nb"))
	}
}

func TestDirectiveScannerHandlesZWhitespaceAndUnmatchedLongComment(t *testing.T) {
	// \v and \f are whitespace skipped by \z in the lexer/parser.
	for _, ws := range []string{"\v", "\f", "  \v"} {
		code := "s=\"x\\z" + ws + "\n#include nope.lua\"\na=1\n#include lib.lua\n"
		fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("y=2\n")}}
		a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(code)}, fs)
		if len(a.Diagnostics) != 0 {
			t.Fatalf("ws=%q diagnostics = %+v", ws, a.Diagnostics)
		}
		if strings.Contains(string(a.Text), "\ny=2\n\n") == false || !strings.Contains(string(a.Text), "#include nope.lua") {
			t.Fatalf("ws=%q flat = %q", ws, a.Text)
		}
	}
	// Unmatched long comment opener falls back to a line comment (TOK-010).
	code := "--[[\n#include lib.lua\na=1\n"
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("y=2\n")}}
	a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(code)}, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("unmatched comment diagnostics = %+v", a.Diagnostics)
	}
	if !strings.Contains(string(a.Text), "\ny=2\n\n") {
		t.Fatalf("directive after unmatched long comment not expanded: %q", a.Text)
	}
}

func TestMapSpanWithSyntheticSuffixMapsLastOriginEnd(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/crlf.lua": []byte("x=[[\r\na\r\nb")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include crlf.lua")}
	a := Assemble(root, fs)
	libURI := source.FileURI("/cart/crlf.lua")
	segs := a.Map.SegmentsForOrigin(libURI)
	if len(segs) == 0 {
		t.Fatal("no lib segments")
	}
	// Span covers from the lib content start through the synthetic include
	// suffix at EOF; end must map to the raw lib file EOF, not first line end.
	uri, sp, ok := a.Map.MapSpan(source.Span{Start: segs[0].FlatStart, End: len(a.Text)})
	if !ok || uri != libURI || sp.Start != 0 || sp.End != len("x=[[\r\na\r\nb") {
		t.Fatalf("synthetic-suffix span map = %s %+v %v, want %s 0..%d", uri, sp, ok, libURI, len("x=[[\r\na\r\nb"))
	}
}

func TestP8SelectedTabNestedDirectiveDiagnostics(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{
		"/cart/tabs.p8": cartBytes("a=1\n-->8\n#include other.lua\nb=2\n"),
	}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include tabs.p8:1\n")}
	a := Assemble(root, fs)
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-nested" ||
		a.Diagnostics[0].URI != source.FileURI("/cart/tabs.p8") || !strings.Contains(a.Diagnostics[0].Message, "'other.lua'") {
		t.Fatalf("selected-tab nested diagnostics = %+v", a.Diagnostics)
	}
	wantStart := strings.Index(string(fs.files["/cart/tabs.p8"]), "#include other.lua")
	if a.Diagnostics[0].Span != (source.Span{Start: wantStart, End: wantStart + len("#include other.lua")}) {
		t.Fatalf("selected-tab nested span = %+v, want %d..%d", a.Diagnostics[0].Span, wantStart, wantStart+len("#include other.lua"))
	}
	if len(a.SuppressedSyntaxSpans) != 1 {
		t.Fatalf("selected-tab suppressed spans = %+v", a.SuppressedSyntaxSpans)
	}
}

func TestDirectiveScannerHandlesZWhitespaceOnlyContinuationLines(t *testing.T) {
	code := "s=\"x\\z\n\n   \t\n#include nope.lua\"\na=1\n#include lib.lua\n"
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": []byte("y=2\n")}}
	a := Assemble(Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes(code)}, fs)
	if len(a.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	if !strings.Contains(string(a.Text), "#include nope.lua") || !strings.Contains(string(a.Text), "\ny=2\n\n") {
		t.Fatalf("flat = %q", a.Text)
	}
}

func TestFailedIncludeReplacementBytesAndAttribution(t *testing.T) {
	fs := &mockFS{
		files: map[string][]byte{
			"/cart/empty.lua":     {},
			"/cart/binary.p8.png": []byte("bin"),
		},
		dirs: map[string]bool{"/cart/dir": true},
	}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8",
		Data: cartBytes("#include missing.lua\n#include dir\n#include binary.p8.png\n#include empty.lua\na=1")}
	a := Assemble(root, fs)
	want := strings.Repeat("\n", 9) + "a=1"
	if string(a.Text) != want {
		t.Fatalf("flat = %q, want %q", a.Text, want)
	}
	if len(a.Contributors) != 2 || a.Contributors[1].URI != source.FileURI("/cart/empty.lua") {
		t.Fatalf("contributors = %+v", a.Contributors)
	}
	codes := map[string]int{}
	for _, d := range a.Diagnostics {
		codes[d.Code]++
	}
	if codes["include-not-found"] != 1 || codes["include-unsupported"] != 2 {
		t.Fatalf("diagnostics = %+v", a.Diagnostics)
	}
	spans := a.Contributors[1].Spans
	if len(spans) != 1 || string(spans[0].Slice(a.Text)) != "\n\n\n" {
		t.Fatalf("empty include synthetic spans = %+v", spans)
	}
	rootSpans := a.Contributors[0].Spans
	if len(rootSpans) != 2 || string(rootSpans[0].Slice(a.Text)) != "\n\n\n\n\n\n" || string(rootSpans[1].Slice(a.Text)) != "a=1" {
		t.Fatalf("root synthetic/own spans = %+v", rootSpans)
	}
}

func TestIncludeRejectsP8RomTarget(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{"/cart/game.p8.rom": []byte("rom")}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include game.p8.rom")}
	a := Assemble(root, fs)
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-unsupported" {
		t.Fatalf(".p8.rom diagnostics = %+v", a.Diagnostics)
	}
}

func TestCRLFSourceMapSegmentsAreVerbatimAndOffsetsDoNotAliasNextLine(t *testing.T) {
	raw := []byte("a=1\r\nb=2\r\n")
	fs := &mockFS{files: map[string][]byte{"/cart/lib.lua": raw}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include lib.lua")}
	a := Assemble(root, fs)
	libURI := source.FileURI("/cart/lib.lua")
	for _, seg := range a.Map.SegmentsForOrigin(libURI) {
		flat := a.Text[seg.FlatStart:seg.FlatEnd]
		orig := raw[seg.OriginStart:seg.OriginEnd]
		if !bytes.Equal(flat, orig) {
			t.Errorf("non-synthetic segment not verbatim: flat=%q origin=%q seg=%+v", flat, orig, seg)
		}
	}
	lf4 := a.Map.OriginToFlat(libURI, 4) // raw LF of first CRLF
	lf5 := a.Map.OriginToFlat(libURI, 5) // 'b' of next line
	if len(lf4) == 0 || len(lf5) == 0 || lf4[0].Offset == lf5[0].Offset {
		t.Fatalf("LF and next-line offsets alias: lf=%+v b=%+v", lf4, lf5)
	}
	// A span from file start through EOF maps to the full raw file length.
	segs := a.Map.SegmentsForOrigin(libURI)
	uri, sp, ok := a.Map.MapSpan(source.Span{Start: segs[0].FlatStart, End: len(a.Text)})
	if !ok || uri != libURI || sp.Start != 0 || sp.End != len(raw) {
		t.Fatalf("CRLF EOF span map = %s %+v %v, want 0..%d", uri, sp, ok, len(raw))
	}
}

type failingReadResolver struct{}

func (failingReadResolver) Stat(string) (FileInfo, error) { return FileInfo{IsRegular: true}, nil }
func (failingReadResolver) ReadFile(string) ([]byte, error) {
	return nil, errors.New("permission denied")
}
func (failingReadResolver) URI(path string) string { return source.FileURI(path) }

func TestFailedP8IncludeDoesNotRetainSource(t *testing.T) {
	fs := &mockFS{files: map[string][]byte{
		"/cart/tabs.p8": []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n"),
	}}
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include tabs.p8:9")}
	a := Assemble(root, fs)
	if len(a.Diagnostics) == 0 || a.Diagnostics[0].Code != "include-invalid-tab" {
		t.Fatalf("invalid tab diagnostics = %+v", a.Diagnostics)
	}
	tabsURI := source.FileURI("/cart/tabs.p8")
	if _, ok := a.Sources[tabsURI]; ok {
		t.Fatalf("failed p8 include retained source for %s", tabsURI)
	}
}

func TestIncludeReadErrorAfterStatProducesNotFoundAndReplacement(t *testing.T) {
	root := Root{Kind: RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartBytes("#include secret.lua\na=1")}
	a := Assemble(root, failingReadResolver{})
	if len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "include-not-found" {
		t.Fatalf("read error diagnostics = %+v", a.Diagnostics)
	}
	if string(a.Text) != "\n\n\na=1" {
		t.Fatalf("read error flat = %q, want three synthetic newlines + a=1", a.Text)
	}
}
