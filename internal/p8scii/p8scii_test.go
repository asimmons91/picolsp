package p8scii

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

var (
	aliasPattern = regexp.MustCompile(`^p8-[a-z0-9-]+$`)
	glyphLine    = regexp.MustCompile(`(?m)^\s*"((?:[^"\\]|\\.)*)",\s*// P8SCII chr\((\d+)\)`)
)

func TestCatalogInvariants(t *testing.T) {
	all := All()
	if len(all) != 45 {
		t.Fatalf("glyph count = %d, want 45", len(all))
	}
	aliases := map[string]bool{}
	texts := map[string]bool{}
	codes := map[int]bool{}
	buttons := map[int]Glyph{}
	for _, g := range all {
		if !aliasPattern.MatchString(g.Alias) {
			t.Errorf("alias %q does not match %s", g.Alias, aliasPattern)
		}
		if aliases[g.Alias] {
			t.Errorf("duplicate alias %q", g.Alias)
		}
		aliases[g.Alias] = true
		if g.Name == "" {
			t.Errorf("glyph %q has empty name", g.Alias)
		}
		if g.Text == "" || !strings.ContainsFunc(g.Text, func(r rune) bool { return r >= 0x80 }) {
			t.Errorf("glyph %q text %q is not a multibyte P8SCII glyph", g.Alias, g.Text)
		}
		for _, r := range g.Text {
			if unicode.IsControl(r) {
				t.Errorf("glyph %q contains control rune %U", g.Alias, r)
			}
		}
		if strings.ContainsAny(g.Text, "$\\}") {
			t.Errorf("glyph %q text %q contains snippet metacharacters", g.Alias, g.Text)
		}
		if texts[g.Text] {
			t.Errorf("duplicate glyph text %q", g.Text)
		}
		texts[g.Text] = true
		if g.Code < 0 || g.Code > 255 {
			t.Errorf("glyph %q code %d out of range", g.Alias, g.Code)
		}
		if codes[g.Code] {
			t.Errorf("duplicate P8SCII code %d", g.Code)
		}
		codes[g.Code] = true
		if g.Button == NoButton {
			continue
		}
		if g.Button < 0 || g.Button > 5 {
			t.Errorf("glyph %q button %d out of range", g.Alias, g.Button)
		}
		if _, exists := buttons[g.Button]; exists {
			t.Errorf("duplicate button id %d", g.Button)
		}
		buttons[g.Button] = g
	}
	if len(buttons) != 6 {
		t.Fatalf("button glyph count = %d, want 6", len(buttons))
	}
	constants := ConstantGlyphs()
	if len(constants) != 26 {
		t.Fatalf("constant glyph count = %d, want 26", len(constants))
	}
	for _, g := range constants {
		if _, err := strconv.ParseFloat(g.Constant, 64); err != nil {
			t.Errorf("constant glyph %q value %q is not numeric: %v", g.Alias, g.Constant, err)
		}
		if g.Button != NoButton && g.Constant != strconv.Itoa(g.Button) {
			t.Errorf("button glyph %q constant = %q, want %d", g.Alias, g.Constant, g.Button)
		}
	}
	if g, ok := LookupAlias("p8-heart"); !ok || g.Constant != "20927.5" {
		t.Fatalf("p8-heart constant = %+v, %v", g, ok)
	}
	if g, ok := LookupAlias("p8-circ-hollow"); !ok || g.Constant != "" {
		t.Fatalf("unverified p8-circ-hollow constant = %+v, %v", g, ok)
	}
	wantButtons := []string{"p8-left", "p8-right", "p8-up", "p8-down", "p8-o", "p8-x-key"}
	for id, alias := range wantButtons {
		g, ok := buttons[id]
		if !ok {
			t.Errorf("missing button %d (%s)", id, alias)
			continue
		}
		if g.Alias != alias {
			t.Errorf("button %d alias = %q, want %q", id, g.Alias, alias)
		}
	}
	ordered := ButtonGlyphs()
	if len(ordered) != 6 {
		t.Fatalf("ButtonGlyphs len = %d, want 6", len(ordered))
	}
	for i, g := range ordered {
		if g.Button != i {
			t.Errorf("ButtonGlyphs[%d] button = %d, want %d", i, g.Button, i)
		}
	}
}

func TestCatalogMatchesCountingOracle(t *testing.T) {
	raw, err := os.ReadFile("../counting/glyphs.go")
	if err != nil {
		t.Fatal(err)
	}
	oracle := map[int]string{}
	for _, m := range glyphLine.FindAllStringSubmatch(string(raw), -1) {
		text, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil {
			t.Fatalf("unquote counting glyph %q: %v", m[1], err)
		}
		code, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatalf("parse counting glyph code: %v", err)
		}
		if prev, ok := oracle[code]; ok {
			t.Fatalf("duplicate counting oracle code %d: %q and %q", code, prev, text)
		}
		oracle[code] = text
	}
	if len(oracle) != 157 {
		t.Fatalf("counting oracle glyph count = %d, want 157", len(oracle))
	}
	for _, g := range All() {
		want, ok := oracle[g.Code]
		if !ok {
			t.Errorf("%s: P8SCII code %d missing from counting oracle", g.Alias, g.Code)
			continue
		}
		if g.Text != want {
			t.Errorf("%s: text = %q, counting oracle code %d = %q", g.Alias, g.Text, g.Code, want)
		}
	}
}

func TestConstantsMatchProbeFixture(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/probes/p8scii-glyph-constants/meta.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Expected struct {
			RawOutput string `json:"rawOutput"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{
		"rect":         "p8-rect",
		"checkerboard": "p8-checkerboard",
		"jelpi":        "p8-jelpi",
		"down":         "p8-down",
		"dot":          "p8-dot-pattern",
		"star":         "p8-star-throwing",
		"ball":         "p8-ball",
		"heart":        "p8-heart",
		"eye":          "p8-eye",
		"man":          "p8-man",
		"house":        "p8-house",
		"left":         "p8-left",
		"face":         "p8-face",
		"note":         "p8-note",
		"o":            "p8-o",
		"diamond":      "p8-diamond",
		"ellipsis":     "p8-ellipsis",
		"right":        "p8-right",
		"star5":        "p8-star-5p",
		"hourglass":    "p8-hourglass",
		"up":           "p8-up",
		"birds":        "p8-birds",
		"sawtooth":     "p8-sawtooth",
		"x":            "p8-x-key",
		"horiz":        "p8-horiz-lines",
		"vert":         "p8-vert-lines",
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(meta.Expected.RawOutput, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[1] != "number" {
			continue
		}
		alias, ok := labels[fields[0]]
		if !ok {
			continue
		}
		g, ok := LookupAlias(alias)
		if !ok {
			t.Errorf("probe label %q maps to missing alias %q", fields[0], alias)
			continue
		}
		if g.Constant != fields[2] {
			t.Errorf("%s constant = %q, probe %q = %q", alias, g.Constant, fields[0], fields[2])
		}
		seen[alias] = true
	}
	for label, alias := range labels {
		if !seen[alias] {
			t.Errorf("probe output missing %s (%s)", label, alias)
		}
	}
}

func TestLookupsAndPrefixMatching(t *testing.T) {
	if g, ok := LookupAlias("p8-up"); !ok || g.Code != 148 || g.Button != 2 || g.Text != "\u2b06\ufe0f" {
		t.Fatalf("LookupAlias(p8-up) = %+v, %v", g, ok)
	}
	if _, ok := LookupAlias("P8-up"); ok {
		t.Error("LookupAlias is case-sensitive")
	}
	if _, ok := LookupAlias("p8-unknown"); ok {
		t.Error("LookupAlias matched unknown alias")
	}
	if g, ok := LookupText("\u2b06\ufe0f"); !ok || g.Alias != "p8-up" {
		t.Fatalf("LookupText(up) = %+v, %v", g, ok)
	}
	if _, ok := LookupText("\u2b06"); ok {
		t.Error("LookupText matched non-canonical text without VS16")
	}
	all := MatchAliasPrefix("p8-")
	if len(all) != 45 {
		t.Fatalf("p8- prefix count = %d, want 45", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Alias > all[i].Alias {
			t.Fatalf("prefix results not sorted: %q before %q", all[i-1].Alias, all[i].Alias)
		}
	}
	up := MatchAliasPrefix("p8-u")
	if len(up) != 1 || up[0].Alias != "p8-up" {
		t.Fatalf("p8-u matches = %+v", up)
	}
	stars := MatchAliasPrefix("p8-star-")
	if len(stars) != 2 || stars[0].Alias != "p8-star-5p" || stars[1].Alias != "p8-star-throwing" {
		t.Fatalf("p8-star- matches = %+v", stars)
	}
	if got := MatchAliasPrefix("p8-f"); len(got) != 2 || got[0].Alias != "p8-face" || got[1].Alias != "p8-forward" {
		t.Fatalf("p8-f matches = %+v", got)
	}
	if got := MatchAliasPrefix("p8-zz"); len(got) != 0 {
		t.Fatalf("unknown prefix matches = %+v", got)
	}
	if got := MatchAliasPrefix("P8-u"); len(got) != 0 {
		t.Fatalf("uppercase prefix matches = %+v", got)
	}
}
