// Package p8scii holds canonical PICO-8 0.2.7 P8SCII glyph metadata used by
// completion aliases and built-in runtime constants. Glyph text and P8SCII
// codes match the canonical UTF-8 table generated from printh(chr(0..255)).
package p8scii

import "sort"

// NoButton marks a glyph without a PICO-8 button binding.
const NoButton = -1

// ButtonManualURL anchors the PICO-8 manual section documenting button glyphs.
const ButtonManualURL = "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BTN"

// Glyph is one named P8SCII glyph and its completion/runtime metadata.
type Glyph struct {
	// Alias is the lowercase p8-* completion trigger alias.
	Alias string
	// Name is a short human-readable description.
	Name string
	// Text is the canonical UTF-8 glyph sequence (including VS16 when required).
	Text string
	// Code is the P8SCII character code (chr(Code) in PICO-8 0.2.7).
	Code int
	// Button is the PICO-8 button id (0..5) or NoButton.
	Button int
	// Constant is the PICO-8 0.2.7 numeric runtime value for probe-confirmed
	// Shift+A..Z glyph constants, or empty for glyphs that are not built-in
	// code constants.
	Constant string
}

var glyphs = []Glyph{
	{Alias: "p8-left", Name: "Left button", Text: "\u2b05\ufe0f", Code: 139, Button: 0, Constant: "0"},
	{Alias: "p8-right", Name: "Right button", Text: "\u27a1\ufe0f", Code: 145, Button: 1, Constant: "1"},
	{Alias: "p8-up", Name: "Up button", Text: "\u2b06\ufe0f", Code: 148, Button: 2, Constant: "2"},
	{Alias: "p8-down", Name: "Down button", Text: "\u2b07\ufe0f", Code: 131, Button: 3, Constant: "3"},
	{Alias: "p8-o", Name: "O button", Text: "\U0001f17e\ufe0f", Code: 142, Button: 4, Constant: "4"},
	{Alias: "p8-x-key", Name: "X button", Text: "\u274e", Code: 151, Button: 5, Constant: "5"},
	{Alias: "p8-rect", Name: "Full block", Text: "\u2588", Code: 128, Button: NoButton, Constant: "0.5"},
	{Alias: "p8-rect-vertical", Name: "Vertical rectangle", Text: "\u25ae", Code: 16, Button: NoButton},
	{Alias: "p8-square-filled", Name: "Filled square", Text: "\u25a0", Code: 17, Button: NoButton},
	{Alias: "p8-square-hollow", Name: "Hollow square", Text: "\u25a1", Code: 18, Button: NoButton},
	{Alias: "p8-dot5", Name: "Five-dot symbol", Text: "\u2059", Code: 19, Button: NoButton},
	{Alias: "p8-dot4", Name: "Four-dot symbol", Text: "\u2058", Code: 20, Button: NoButton},
	{Alias: "p8-pause", Name: "Pause bars", Text: "\u2016", Code: 21, Button: NoButton},
	{Alias: "p8-back", Name: "Left triangle", Text: "\u25c0", Code: 22, Button: NoButton},
	{Alias: "p8-forward", Name: "Right triangle", Text: "\u25b6", Code: 23, Button: NoButton},
	{Alias: "p8-jp-start-quote", Name: "Japanese opening quote", Text: "\u300c", Code: 24, Button: NoButton},
	{Alias: "p8-jp-end-quote", Name: "Japanese closing quote", Text: "\u300d", Code: 25, Button: NoButton},
	{Alias: "p8-yen", Name: "Yen sign", Text: "\u00a5", Code: 26, Button: NoButton},
	{Alias: "p8-interpunct", Name: "Interpunct", Text: "\u2022", Code: 27, Button: NoButton},
	{Alias: "p8-jp-comma", Name: "Japanese comma", Text: "\u3001", Code: 28, Button: NoButton},
	{Alias: "p8-jp-fullstop", Name: "Japanese full stop", Text: "\u3002", Code: 29, Button: NoButton},
	{Alias: "p8-jp-dakuten", Name: "Japanese dakuten", Text: "\u309b", Code: 30, Button: NoButton},
	{Alias: "p8-jp-handakuten", Name: "Japanese handakuten", Text: "\u309c", Code: 31, Button: NoButton},
	{Alias: "p8-circ-hollow", Name: "Hollow circle", Text: "\u25cb", Code: 127, Button: NoButton},
	{Alias: "p8-checkerboard", Name: "Checkerboard", Text: "\u2592", Code: 129, Button: NoButton, Constant: "23130.5"},
	{Alias: "p8-jelpi", Name: "Jelpi cat", Text: "\U0001f431", Code: 130, Button: NoButton, Constant: "20767.5"},
	{Alias: "p8-dot-pattern", Name: "Dot pattern", Text: "\u2591", Code: 132, Button: NoButton, Constant: "32125.5"},
	{Alias: "p8-star-throwing", Name: "Throwing star", Text: "\u273d", Code: 133, Button: NoButton, Constant: "-18402.5"},
	{Alias: "p8-star-5p", Name: "Five-pointed star", Text: "\u2605", Code: 146, Button: NoButton, Constant: "-20128.5"},
	{Alias: "p8-ball", Name: "Ball", Text: "\u25cf", Code: 134, Button: NoButton, Constant: "-1632.5"},
	{Alias: "p8-heart", Name: "Heart", Text: "\u2665", Code: 135, Button: NoButton, Constant: "20927.5"},
	{Alias: "p8-eye", Name: "Eye", Text: "\u2609", Code: 136, Button: NoButton, Constant: "-19008.5"},
	{Alias: "p8-man", Name: "Man", Text: "\uc6c3", Code: 137, Button: NoButton, Constant: "-26208.5"},
	{Alias: "p8-house", Name: "House", Text: "\u2302", Code: 138, Button: NoButton, Constant: "-20192.5"},
	{Alias: "p8-face", Name: "Neutral face", Text: "\U0001f610", Code: 140, Button: NoButton, Constant: "-24351.5"},
	{Alias: "p8-note", Name: "Musical note", Text: "\u266a", Code: 141, Button: NoButton, Constant: "-25792.5"},
	{Alias: "p8-diamond", Name: "Diamond", Text: "\u25c6", Code: 143, Button: NoButton, Constant: "-20032.5"},
	{Alias: "p8-ellipsis", Name: "Ellipsis", Text: "\u2026", Code: 144, Button: NoButton, Constant: "-2560.5"},
	{Alias: "p8-hourglass", Name: "Hourglass", Text: "\u29d7", Code: 147, Button: NoButton, Constant: "6943.5"},
	{Alias: "p8-birds", Name: "Birds", Text: "\u02c7", Code: 149, Button: NoButton, Constant: "-2624.5"},
	{Alias: "p8-sawtooth", Name: "Sawtooth", Text: "\u2227", Code: 150, Button: NoButton, Constant: "31455.5"},
	{Alias: "p8-horiz-lines", Name: "Horizontal lines", Text: "\u25a4", Code: 152, Button: NoButton, Constant: "3855.5"},
	{Alias: "p8-vert-lines", Name: "Vertical lines", Text: "\u25a5", Code: 153, Button: NoButton, Constant: "21845.5"},
	{Alias: "p8-left-arc", Name: "Left arc", Text: "\u25dc", Code: 254, Button: NoButton},
	{Alias: "p8-right-arc", Name: "Right arc", Text: "\u25dd", Code: 255, Button: NoButton},
}

// All returns a copy of the named glyph catalog in declaration order.
func All() []Glyph {
	out := make([]Glyph, len(glyphs))
	copy(out, glyphs)
	return out
}

// LookupAlias returns the glyph with the exact lowercase alias.
func LookupAlias(alias string) (Glyph, bool) {
	for _, g := range glyphs {
		if g.Alias == alias {
			return g, true
		}
	}
	return Glyph{}, false
}

// LookupText returns the glyph with the exact canonical token text.
func LookupText(text string) (Glyph, bool) {
	for _, g := range glyphs {
		if g.Text == text {
			return g, true
		}
	}
	return Glyph{}, false
}

// MatchAliasPrefix returns glyphs whose alias starts with the exact,
// case-sensitive prefix, sorted deterministically by alias.
func MatchAliasPrefix(prefix string) []Glyph {
	var out []Glyph
	for _, g := range glyphs {
		if len(g.Alias) >= len(prefix) && g.Alias[:len(prefix)] == prefix {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out
}

// ButtonGlyphs returns the six documented button glyph constants in button id
// order (0..5).
func ButtonGlyphs() []Glyph {
	out := make([]Glyph, 0, 6)
	for button := 0; button <= 5; button++ {
		for _, g := range glyphs {
			if g.Button == button {
				out = append(out, g)
				break
			}
		}
	}
	return out
}

// ConstantGlyphs returns the probe-confirmed built-in glyph constants in
// declaration order. The six button glyphs plus the other Shift+A..Z glyphs
// are PICO-8 0.2.7 numeric constants; other named glyphs are insertion aliases
// only.
func ConstantGlyphs() []Glyph {
	var out []Glyph
	for _, g := range glyphs {
		if g.Constant != "" {
			out = append(out, g)
		}
	}
	return out
}
