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
