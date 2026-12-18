// Package iban normalizes and validates IBANs (ISO 13616, mod-97 check).
package iban

import (
	"math/big"
	"strings"
	"unicode"
)

// Normalize strips whitespace and uppercases s.
func Normalize(s string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s))
}

// Valid reports whether s is a well-formed IBAN with correct check digits.
// Spaces and lowercase are accepted. It does not check per-country lengths.
func Valid(s string) bool {
	s = Normalize(s)
	if len(s) < 15 || len(s) > 34 {
		return false
	}
	for i, r := range s {
		letter, digit := r >= 'A' && r <= 'Z', r >= '0' && r <= '9'
		if !letter && !digit || i < 2 && !letter || i >= 2 && i < 4 && !digit {
			return false
		}
	}
	// Move the first four characters to the end; letters become 10..35.
	var b strings.Builder
	for _, r := range s[4:] + s[:4] {
		if r >= 'A' {
			b.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
		} else {
			b.WriteRune(r)
		}
	}
	n, _ := new(big.Int).SetString(b.String(), 10)
	return n.Mod(n, big.NewInt(97)).Int64() == 1
}
