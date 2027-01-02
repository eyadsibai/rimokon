package textfmt

import (
	"math/big"
	"strings"
	"unicode"
)

// MaxIntDigits limits the cost of reading a very long decimal number.
const MaxIntDigits = 4300

// Int accepts an optional sign, decimal digits from any script and a single underscore
// between digits. It allows whitespace around the number except for U+001C to U+001F.
// It returns false for invalid input.
func Int(s string) (*big.Int, bool) {
	s = strings.TrimFunc(s, unicode.IsSpace)
	neg := strings.HasPrefix(s, "-")
	if neg || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	var digits strings.Builder
	last := '_' // none before the first digit
	for _, r := range s {
		d := DigitValue(r)
		if d < 0 && (r != '_' || last == '_') {
			return nil, false
		}
		if d >= 0 {
			digits.WriteByte(byte('0' + d))
		}
		last = r
	}
	if last == '_' || digits.Len() > MaxIntDigits {
		return nil, false
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	if ok && neg {
		n.Neg(n)
	}
	return n, ok
}
