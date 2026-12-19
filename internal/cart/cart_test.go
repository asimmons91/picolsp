package cart

import (
	"bytes"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestParseLosslessSectionsAndTabs(t *testing.T) {
	src := []byte("junk pico-8 cartridge junk\r\nversion 99\r\n__lua__ extra\r\n-- tab one\r\n-->8\r\n-- second tab\r\nprint(1)\r\n__gfx__\r\n0123\r\n__meta:title__\r\nT\r\n__lua__\r\na=1\r\n__foo__\r\nb=2\r\n")
	c := Parse(src)
	if !c.HeaderPresent || !c.VersionParsed || c.FormatVersion != 99 {
		t.Fatalf("header/version = %+v %+v %d", c.HeaderPresent, c.VersionParsed, c.FormatVersion)
	}
	if len(c.Sections) != 4 {
		t.Fatalf("sections = %d, want 4: %+v", len(c.Sections), c.Sections)
	}
	if c.Sections[2].Kind != "__meta:title__" {
		t.Fatalf("meta section kind = %q", c.Sections[2].Kind)
	}
	if len(c.CodeRegions) != 2 {
		t.Fatalf("code regions = %d, want 2", len(c.CodeRegions))
	}
	if got := string(c.RootCode()); got != "-- tab one\r\n-->8\r\n-- second tab\r\nprint(1)\r\na=1\r\n__foo__\r\nb=2\r\n" {
		t.Fatalf("root code = %q", got)
	}
	if len(c.Tabs) != 2 {
		t.Fatalf("tabs = %d, want 2: %+v", len(c.Tabs), c.Tabs)
	}
	if c.Tabs[0].Label() != "Tab 1" || c.Tabs[1].Label() != "Tab 2 (second tab)" {
		t.Fatalf("labels = %q, %q", c.Tabs[0].Label(), c.Tabs[1].Label())
	}
	var findings []string
	for _, f := range c.Findings {
		findings = append(findings, f.Code)
	}
	if len(findings) != 1 || findings[0] != "cart-future-version" {
		t.Fatalf("findings = %v, want only cart-future-version", findings)
	}
	// Lossless edit helper changes code payload only.
	newSrc, err := c.ReplaceCodeRegion(1, []byte("changed"))
	if err != nil {
		t.Fatal(err)
	}
	want := append(append(append([]byte(nil), src[:c.CodeRegions[1].PayloadSpan.Start]...), []byte("changed")...), src[c.CodeRegions[1].PayloadSpan.End:]...)
	if !bytes.Equal(newSrc, want) {
		t.Fatalf("replace result = %q, want %q", newSrc, want)
	}
	if _, err := c.ReplaceCodeRegion(9, nil); err == nil {
		t.Fatal("out-of-range replace succeeded")
	}
}

func TestParseStructuralDiagnosticsAndMarkerExactness(t *testing.T) {
	empty := Parse(nil)
	if len(empty.Findings) != 2 || empty.Findings[0].Code != "cart-header-missing" || empty.Findings[1].Code != "cart-missing-lua" {
		t.Fatalf("empty findings = %+v", empty.Findings)
	}
	if empty.Findings[0].Span != (source.Span{}) || empty.Findings[1].Span != (source.Span{}) {
		t.Fatalf("empty finding spans = %+v", empty.Findings)
	}
	src := []byte("no header\nversion nope\n__lua__\na=1\n-->8 extra\nb=2\n -->8\nc=3\n-->8   \nd=4\n-->8\n-- tab name\n-->8\n")
	c := Parse(src)
	if c.HeaderPresent {
		t.Fatal("header recognized without marker")
	}
	if c.VersionParsed {
		t.Fatal("version parsed from invalid line")
	}
	var header *Finding
	for i := range c.Findings {
		if c.Findings[i].Code == "cart-header-missing" {
			header = &c.Findings[i]
		}
	}
	if header == nil || header.Severity != source.SeverityWarning || header.Span != (source.Span{Start: 0, End: 9}) {
		t.Fatalf("header finding = %+v", header)
	}
	if len(c.Tabs) != 2 {
		t.Fatalf("markers should be exact and interior only; tabs = %+v", c.Tabs)
	}
	if c.Tabs[1].Name != "tab name" {
		t.Fatalf("second tab name = %q", c.Tabs[1].Name)
	}
	// Leading, trailing, and consecutive-separator markers follow probed rules.
	for _, tc := range []struct {
		name string
		src  string
		tabs int
	}{
		{"leading-ignored", "pico-8 cartridge\nversion 43\n__lua__\n-->8\nb=2\n", 1},
		{"trailing-ignored", "pico-8 cartridge\nversion 43\n__lua__\na=1\n-->8\n", 1},
		{"consecutive-collapsed", "pico-8 cartridge\nversion 43\n__lua__\na=1\n-->8\n-->8\nb=2\n", 2},
	} {
		m := Parse([]byte(tc.src))
		if len(m.Tabs) != tc.tabs {
			t.Errorf("%s tabs = %d, want %d: %+v", tc.name, len(m.Tabs), tc.tabs, m.Tabs)
		}
	}
}

func TestParseSectionPayloadBoundsAndUnknownMeta(t *testing.T) {
	src := []byte("pico-8 cartridge\nversion 43\n__lua__\na=1\n__meta:x__\nvalue\n__change_mask__\nmask\n__gff__\n00\n")
	c := Parse(src)
	if len(c.Sections) != 4 {
		t.Fatalf("sections = %+v", c.Sections)
	}
	for i, sec := range c.Sections {
		if sec.PayloadSpan.End != len(src) && i == len(c.Sections)-1 {
			t.Fatalf("last payload end = %d, want %d", sec.PayloadSpan.End, len(src))
		}
	}
	if string(c.CodeRegions[0].PayloadSpan.Slice(src)) != "a=1\n" {
		t.Fatalf("lua payload = %q", c.CodeRegions[0].PayloadSpan.Slice(src))
	}
}

func FuzzCartParse(f *testing.F) {
	f.Add([]byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n-->8\nb=2\n"))
	f.Add([]byte("no header\n__gfx__\n0\n__lua__\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, src []byte) {
		c := Parse(src)
		if len(c.Source) != len(src) || !bytes.Equal(c.Source, src) {
			t.Fatal("cart parse did not preserve raw source bytes")
		}
		for _, sec := range c.Sections {
			if sec.DelimiterSpan.Start < 0 || sec.PayloadSpan.Start < sec.DelimiterSpan.End || sec.PayloadSpan.End > len(src) {
				t.Fatalf("invalid section spans: %+v", sec)
			}
		}
		for _, r := range c.CodeRegions {
			if r.PayloadSpan.Start < 0 || r.PayloadSpan.End > len(src) || r.PayloadSpan.End < r.PayloadSpan.Start {
				t.Fatalf("invalid code region span: %+v", r)
			}
		}
		for _, fnd := range c.Findings {
			if fnd.Span.Start < 0 || fnd.Span.End > len(src) || fnd.Span.End < fnd.Span.Start {
				t.Fatalf("invalid finding span: %+v", fnd)
			}
		}
		root := c.RootCode()
		for i := 0; i < len(c.CodeRegions); i++ {
			if _, err := c.ReplaceCodeRegion(i, nil); err != nil {
				t.Fatalf("ReplaceCodeRegion(%d): %v", i, err)
			}
		}
		_ = root
	})
}

func TestMetaDelimiterRequiresClosingUnderscoresAndLongCommentNotTabName(t *testing.T) {
	src := []byte("pico-8 cartridge\nversion 43\n__lua__\n__meta:foo()\na=1\n__meta:title__ extra\nT\n")
	c := Parse(src)
	if len(c.CodeRegions) != 1 || string(c.CodeRegions[0].PayloadSpan.Slice(src)) != "__meta:foo()\na=1\n" {
		t.Fatalf("__meta:foo() wrongly treated as delimiter: regions=%+v sections=%+v", c.CodeRegions, c.Sections)
	}
	metaFound := false
	for _, sec := range c.Sections {
		if sec.Kind == "__meta:title__" {
			metaFound = true
		}
	}
	if !metaFound {
		t.Fatalf("closing __ meta section not recognized: %+v", c.Sections)
	}
	for _, nameLine := range []string{"--[[ note ]]", "--[=[ note ]=]", "  --[==[ note ]==]"} {
		tabSrc := []byte("pico-8 cartridge\nversion 43\n__lua__\na=1\n-->8\n" + nameLine + "\nb=2\n")
		tc := Parse(tabSrc)
		if len(tc.Tabs) != 2 || tc.Tabs[1].Name != "" || tc.Tabs[1].Label() != "Tab 2" {
			t.Fatalf("long comment %q became tab name: %+v labels=%q", nameLine, tc.Tabs, tc.Tabs[1].Label())
		}
	}
	// A line comment with leading indentation still names the tab.
	indented := Parse([]byte("pico-8 cartridge\nversion 43\n__lua__\na=1\n-->8\n  -- second tab\nb=2\n"))
	if len(indented.Tabs) != 2 || indented.Tabs[1].Name != "second tab" {
		t.Fatalf("indented tab name = %+v", indented.Tabs)
	}
}

func TestCartSpansPartitionLosslessly(t *testing.T) {
	src := []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__gfx__\n0123\n__lua__\na=1\n-->8\n-- second tab\nb=2\n__foo__ = 3\n__meta:title__\nT\n__lua__\nc=3\n")
	c := Parse(src)
	if len(c.Sections) != 4 {
		t.Fatalf("sections = %+v", c.Sections)
	}
	// Sections are ordered, non-overlapping, and cover [first delimiter, EOF)
	// exactly; payload spans abut the next delimiter or EOF.
	pos := c.Sections[0].DelimiterSpan.Start
	for i, sec := range c.Sections {
		if sec.DelimiterSpan.Start != pos {
			t.Errorf("section %d delimiter start = %d, want %d", i, sec.DelimiterSpan.Start, pos)
		}
		if sec.PayloadSpan.Start != sec.DelimiterSpan.End+1 { // newline after delimiter line
			// delimiter may end before CR too; use actual line end scanning
			if sec.PayloadSpan.Start < sec.DelimiterSpan.End {
				t.Errorf("section %d payload overlaps delimiter: %+v", i, sec)
			}
		}
		if sec.PayloadSpan.End < sec.PayloadSpan.Start || sec.PayloadSpan.End > len(src) {
			t.Errorf("section %d payload out of bounds: %+v", i, sec)
		}
		pos = sec.PayloadSpan.End
	}
	if pos != len(src) {
		t.Errorf("sections end %d, want EOF %d", pos, len(src))
	}
	// Including ignored header bytes, delimiter line endings, and section bytes
	// reconstructs source exactly.
	var exact []byte
	cursor := 0
	for _, sec := range c.Sections {
		exact = append(exact, src[cursor:sec.DelimiterSpan.Start]...)
		exact = append(exact, sec.DelimiterSpan.Slice(src)...)
		exact = append(exact, src[sec.DelimiterSpan.End:sec.PayloadSpan.Start]...)
		exact = append(exact, sec.PayloadSpan.Slice(src)...)
		cursor = sec.PayloadSpan.End
	}
	exact = append(exact, src[cursor:]...)
	if !bytes.Equal(exact, src) {
		t.Fatalf("section span partition does not reconstruct source: %q vs %q", exact, src)
	}
	if len(c.RootCode()) == 0 || len(c.Tabs) != 2 || c.Tabs[1].Name != "second tab" {
		t.Fatalf("tabs = %+v", c.Tabs)
	}
	rootLen := len(c.RootCode())
	if c.Tabs[0].CodeSpan.Start != 0 || c.Tabs[1].CodeSpan.End != rootLen || c.Tabs[0].CodeSpan.End != c.Tabs[1].CodeSpan.Start {
		t.Fatalf("tab spans do not partition root code: %+v rootLen=%d", c.Tabs, rootLen)
	}
	markerOrigin := bytes.Index(src, []byte("-->8"))
	if c.Tabs[1].AnchorSpan.Start != markerOrigin || c.Tabs[1].AnchorSpan.End != markerOrigin+4 {
		t.Fatalf("marker anchor = %+v, want %d..%d", c.Tabs[1].AnchorSpan, markerOrigin, markerOrigin+4)
	}
}

func TestTabsUseLoaderNormalizedMarkerLines(t *testing.T) {
	// NUL truncates a marker line in the loader, so "-->8\0junk" is a marker.
	src := []byte("pico-8 cartridge\nversion 43\n__lua__\na=1\n-->8\x00junk\nb=2\n")
	c := Parse(src)
	if len(c.Tabs) != 2 {
		t.Fatalf("NUL-truncated marker tabs = %+v, want 2", c.Tabs)
	}
	if c.Tabs[1].AnchorSpan.Start != int(bytes.Index(src, []byte("-->8"))) {
		t.Fatalf("marker anchor = %+v", c.Tabs[1].AnchorSpan)
	}
	if !bytes.Contains(c.RootCode(), []byte("b=2")) {
		t.Fatal("second tab code missing")
	}
	// Bare-CR loader handling consumes the following byte in both root tabs
	// and include assembly, so "-->8" after a bare CR is not a marker.
	cr := Parse([]byte("pico-8 cartridge\nversion 43\n__lua__\na=1\r-->8\rb=2"))
	if len(cr.Tabs) != 1 {
		t.Fatalf("bare-CR marker should not split tabs: %+v", cr.Tabs)
	}
}
