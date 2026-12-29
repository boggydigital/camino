package camino

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNameBytes caps the length of a sanitized name. 200 bytes leaves
// room under the common 255-byte limit for suffixes such as ".download",
// ".tar.gz", or a caller's extension.
const maxNameBytes = 200

// forbiddenChars are replaced in addition to control, space, and format
// characters. See https://en.wikipedia.org/wiki/Filename#Problematic_characters.
const forbiddenChars = "/\\?%*:|\"<>.,;= "

// Sanitize converts s into a safe single path component.
//
// Every control character (including the C1 range), every whitespace
// character, every Unicode format character (invisible characters such
// as zero-width space and bidi overrides), every character in
// "/\?%*:|\"<>.,;= ", and any invalid UTF-8 byte is replaced with '_'.
// The result is truncated to maxNameBytes bytes at a rune boundary and
// is never empty.
//
// Dots are replaced too, so callers must add any extension afterwards.
func Sanitize(s string) string {

	mapped := strings.Map(func(r rune) rune {
		if isForbiddenRune(r) {
			return '_'
		}
		return r
	}, s)

	truncated := truncateBytes(mapped, maxNameBytes)
	if truncated == "" {
		return "_"
	}

	return truncated
}

// isForbiddenRune reports whether r must be replaced.
func isForbiddenRune(r rune) bool {
	return r == utf8.RuneError ||
		unicode.IsControl(r) ||
		unicode.IsSpace(r) ||
		unicode.Is(unicode.Cf, r) ||
		strings.ContainsRune(forbiddenChars, r)
}

// truncateBytes truncates s to at most max bytes, cutting at a rune
// boundary so the result is valid UTF-8 whenever s is.
func truncateBytes(s string, max int) string {

	if len(s) <= max {
		return s
	}

	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut]
}
