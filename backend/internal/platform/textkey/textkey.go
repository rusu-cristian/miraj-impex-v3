// Package textkey builds the comparison key of a name or a column header
// (SPEC §10.2): the same key for "Hîrbovăț", "Hirbovat" and "HÎRBOVAŢ".
package textkey

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// unitWords are dropped when they stand alone ("Hrană g" → "hrana",
// "Ouat %" → "ouat").
var unitWords = map[string]bool{"g": true, "%": true}

// Key returns s decomposed (NFD) without its combining marks, so ș/ş and ț/ţ
// both fold to s/t, in lower case, with the spaces and the unit words "g" and
// "%" removed. It fills name_key for farms, guides, feed types and series
// (D111, D114, D116) and matches guide headers.
func Key(s string) string {
	var b strings.Builder
	for _, word := range strings.Fields(strings.ToLower(ASCII(s))) {
		if !unitWords[word] {
			b.WriteString(word)
		}
	}
	return b.String()
}

// ASCII returns s decomposed (NFD) without its combining marks, case kept:
// "Hîrbovăț" → "Hirbovat", "Ştefan Ţara" → "Stefan Tara". It is for file
// names and URL slugs, not for comparison (use Key).
func ASCII(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Slug is ASCII in lower case with every run of characters outside a-z0-9
// turned into one "-", trimmed: "Telița creștere" → "telita-crestere".
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(ASCII(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}
