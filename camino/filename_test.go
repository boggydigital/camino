package camino

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Test vectors mirror pyproto/sanitize.py; keep both in sync.
var sanitizeVectors = []struct{ in, want string }{
	{"", "_"},
	{"abc", "abc"},
	{"\n", "_"},
	{"abc\n", "abc_"},
	{"\nabc", "_abc"},
	{"a b", "a_b"},
	{"archive.tar.gz", "archive_tar_gz"},
	{"report 2024.tar.gz", "report_2024_tar_gz"},
	{"data2", "data2"},
	{"\t", "_"},
	{"\x85", "_"},        // NEL
	{"\xa0", "_"},        // NBSP
	{"\u3000", "_"},      // ideographic space (Zs)
	{"\u2028", "_"},      // line separator (Zl)
	{"\x7f", "_"},        // DEL
	{"\x1f", "_"},        // unit separator (Cc)
	{"\x9b", "_"},        // C1 control
	{"\u200b", "_"},      // zero-width space (Cf)
	{"\u202e", "_"},      // right-to-left override (Cf)
	{"\ufeff", "_"},      // BOM (Cf)
	{"\ufffd", "_"},      // literal replacement character
	{"\u00ff", "\u00ff"}, // valid rune passes through
	{"\u00df", "\u00df"}, // sharp s passes through
	{"\u00e9", "\u00e9"}, // e-acute passes through
	{"\u65e5", "\u65e5"}, // CJK passes through
	{"CON", "CON"},       // reserved names are no longer handled
	{strings.Repeat("a", 255), strings.Repeat("a", 200)},
	{strings.Repeat("a", 199) + "\u20ac", strings.Repeat("a", 199)}, // multi-byte cut at the limit
	{strings.Repeat("\u20ac", 100), strings.Repeat("\u20ac", 66)},   // 300 bytes -> 198 bytes
	{strings.Repeat("a", 200) + "b", strings.Repeat("a", 200)},      // exact boundary
}

func TestSanitizeVectors(t *testing.T) {
	for _, tc := range sanitizeVectors {
		if got := Sanitize(tc.in); got != tc.want {
			t.Errorf("Sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizeForbiddenChars(t *testing.T) {
	for _, r := range forbiddenChars {
		if got := Sanitize(string(r)); got != "_" {
			t.Errorf("Sanitize(%q) = %q, want _", r, got)
		}
	}
}

func TestSanitizeInvalidByte(t *testing.T) {
	if got := Sanitize("\xff"); got != "_" {
		t.Errorf("Sanitize(invalid byte) = %q, want _", got)
	}
	if got := Sanitize("a\xffb"); got != "a_b" {
		t.Errorf("Sanitize(a<ff>b) = %q, want a_b", got)
	}
}

func TestSanitizeLength(t *testing.T) {
	got := Sanitize(strings.Repeat("a", 255))
	if len(got) != 200 {
		t.Errorf("len = %d, want 200", len(got))
	}
	got = Sanitize(strings.Repeat("\u20ac", 100))
	if want := strings.Repeat("\u20ac", 66); got != want {
		t.Errorf("euro truncation: len %d, want %d", len(got), len(want))
	}
	if !utf8.ValidString(got) {
		t.Error("result is not valid UTF-8")
	}
}

func TestSanitizeIdempotent(t *testing.T) {
	for _, tc := range sanitizeVectors {
		once := Sanitize(tc.in)
		if twice := Sanitize(once); twice != once {
			t.Errorf("not idempotent for %q: %q -> %q", tc.in, once, twice)
		}
	}
}
