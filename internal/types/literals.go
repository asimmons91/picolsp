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
			case 'a':
				b.WriteByte(0x07)
			case 'b':
				b.WriteByte(0x08)
			case 'f':
				b.WriteByte(0x0c)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'v':
				b.WriteByte(0x0b)
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case '\'':
				b.WriteByte('\'')
			case 'x':
				if i+2 >= len(inner) {
					b.WriteByte('x')
					continue
				}
				h1, ok1 := hexVal(inner[i+1])
				h2, ok2 := hexVal(inner[i+2])
				if !ok1 || !ok2 {
					b.WriteByte('x')
					continue
				}
				b.WriteByte(byte(h1<<4 | h2))
				i += 2
			case 'z':
				for i+1 < len(inner) {
					n := inner[i+1]
					if n == ' ' || n == '\t' || n == '\n' || n == '\r' || n == '\f' || n == '\v' {
						i++
						continue
					}
					break
				}
			case '\n':
				b.WriteByte('\n')
			case '\r':
				if i+1 < len(inner) && inner[i+1] == '\n' {
					i++
				}
				b.WriteByte('\n')
			default:
				if inner[i] >= '0' && inner[i] <= '9' {
					val := int(inner[i] - '0')
					j := i + 1
					digits := 1
					for j < len(inner) && digits < 3 && inner[j] >= '0' && inner[j] <= '9' {
						val = val*10 + int(inner[j]-'0')
						j++
						digits++
					}
					if val <= 255 {
						b.WriteByte(byte(val))
						i = j - 1
						continue
					}
				}
				// P8SCII short escapes (and any tolerated escape) preserve the
				// escaped character payload.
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
		inner := raw[prefix : len(raw)-len(close)]
		if strings.HasPrefix(inner, "\r\n") {
			inner = inner[2:]
		} else if strings.HasPrefix(inner, "\n") || strings.HasPrefix(inner, "\r") {
			inner = inner[1:]
		}
		// Lua normalizes all line-ending forms in long strings to LF.
		inner = strings.ReplaceAll(inner, "\r\n", "\n")
		inner = strings.ReplaceAll(inner, "\r", "\n")
		return inner, true
	}
	return "", false
}

// StringLiteralContentBounds returns the byte lengths of the opening and
// closing delimiters of a quoted or long string literal.
func StringLiteralContentBounds(raw string) (openLen, closeLen int, ok bool) {
	if len(raw) < 2 {
		return 0, 0, false
	}
	if raw[0] == '"' || raw[0] == '\'' {
		if raw[len(raw)-1] != raw[0] {
			return 0, 0, false
		}
		return 1, 1, true
	}
	if raw[0] != '[' {
		return 0, 0, false
	}
	i := 1
	for i < len(raw) && raw[i] == '=' {
		i++
	}
	if i >= len(raw) || raw[i] != '[' {
		return 0, 0, false
	}
	openLen = i + 1
	equals := openLen - 2
	close := "]" + strings.Repeat("=", equals) + "]"
	if len(raw) < openLen+len(close) || !strings.HasSuffix(raw, close) {
		return 0, 0, false
	}
	return openLen, len(close), true
}

func hexVal(c byte) (int, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0'), true
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10, true
	}
	return 0, false
}
