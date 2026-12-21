package types

import (
	"math/big"
	"strconv"
	"strings"
)

// ParseNumberNormalized parses a PICO-8 numeric literal (decimal, hex, binary,
// optional fractional part, optional leading '-') and returns its canonical
// value spelling. It rejects exponent literals and malformed forms.
func ParseNumberNormalized(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		return "", false
	}
	if s == "" {
		return "", false
	}
	base := 10
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		base = 16
		s = s[2:]
	} else if len(s) >= 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		base = 2
		s = s[2:]
	}
	if s == "" {
		return "", false
	}
	intPart := s
	fracPart := ""
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		if strings.IndexByte(s[dot+1:], '.') >= 0 {
			return "", false
		}
		intPart = s[:dot]
		fracPart = s[dot+1:]
	}
	if intPart == "" && fracPart == "" {
		return "", false
	}
	parseDigits := func(ds string) (*big.Int, bool) {
		n := new(big.Int)
		b := big.NewInt(int64(base))
		for i := 0; i < len(ds); i++ {
			d := digitVal(ds[i])
			if d < 0 || d >= base {
				return nil, false
			}
			n.Mul(n, b)
			n.Add(n, big.NewInt(int64(d)))
		}
		return n, true
	}
	intVal, ok := parseDigits(intPart)
	if !ok {
		return "", false
	}
	rat := new(big.Rat).SetInt(intVal)
	if fracPart != "" {
		fracVal, ok := parseDigits(fracPart)
		if !ok {
			return "", false
		}
		den := new(big.Int).Exp(big.NewInt(int64(base)), big.NewInt(int64(len(fracPart))), nil)
		rat.Add(rat, new(big.Rat).SetFrac(fracVal, den))
	}
	if neg {
		rat.Neg(rat)
	}
	out := formatRat(rat)
	if out == "-0" {
		out = "0"
	}
	return out, true
}

func digitVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func formatRat(r *big.Rat) string {
	if r == nil {
		return "0"
	}
	if r.IsInt() {
		return r.Num().String()
	}
	// All accepted literal forms have denominators that are powers of 2, 5,
	// or 10, so an exact finite decimal expansion exists.
	den := new(big.Int).Set(r.Denom())
	two := big.NewInt(2)
	five := big.NewInt(5)
	zeros2, zeros5 := 0, 0
	mod := new(big.Int)
	for {
		mod.Mod(den, two)
		if mod.Sign() != 0 {
			break
		}
		den.Quo(den, two)
		zeros2++
	}
	for {
		mod.Mod(den, five)
		if mod.Sign() != 0 {
			break
		}
		den.Quo(den, five)
		zeros5++
	}
	if den.Cmp(big.NewInt(1)) != 0 {
		f, _ := r.Float64()
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	digits := zeros2
	if zeros5 > digits {
		digits = zeros5
	}
	scaled := new(big.Int).Mul(r.Num(), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil))
	scaled.Quo(scaled, r.Denom())
	neg := scaled.Sign() < 0
	if neg {
		scaled.Abs(scaled)
	}
	s := scaled.String()
	if len(s) <= digits {
		s = strings.Repeat("0", digits-len(s)+1) + s
	}
	intPart := s[:len(s)-digits]
	fracPart := strings.TrimRight(s[len(s)-digits:], "0")
	out := intPart
	if fracPart != "" {
		out += "." + fracPart
	}
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

// DecodeStringLiteral decodes the content of a quoted or long string literal.
func DecodeStringLiteral(raw string) (string, bool) {
	if len(raw) < 2 {
		return "", false
	}
	if raw[0] == '"' || raw[0] == '\'' {
		quote := raw[0]
		if raw[len(raw)-1] != quote {
			return "", false
		}
		inner := raw[1 : len(raw)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			c := inner[i]
			if c != '\\' {
				b.WriteByte(c)
				continue
			}
			if i+1 >= len(inner) {
				return "", false
			}
			i++
			switch inner[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case '\'':
				b.WriteByte('\'')
			case '0':
				b.WriteByte(0)
			default:
				b.WriteByte(inner[i])
			}
		}
		return b.String(), true
	}
	if strings.HasPrefix(raw, "[") {
		i := 1
		for i < len(raw) && raw[i] == '=' {
			i++
		}
		if i >= len(raw) || raw[i] != '[' {
			return "", false
		}
		prefix := i + 1
		close := "]" + strings.Repeat("=", prefix-2) + "]"
		if !strings.HasSuffix(raw, close) || len(raw) < prefix+len(close) {
			return "", false
		}
		return raw[prefix : len(raw)-len(close)], true
	}
	return "", false
}
