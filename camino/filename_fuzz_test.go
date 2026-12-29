package camino

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzSanitize(f *testing.F) {
	seeds := []string{
		"", "abc", "\n", "abc\n", "\nabc", "a b", "archive.tar.gz",
		"\t", "\x85", "\xa0", "\u3000", "\u2028", "\x7f", "\x9b",
		"\u200b", "\u202e", "\ufeff", "\ufffd", "\xff",
		strings.Repeat("a", 255), strings.Repeat("a", 199) + "\u20ac",
		strings.Repeat("\u20ac", 100), strings.Repeat("x", 4096),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := Sanitize(s)
		if got == "" {
			t.Fatalf("Sanitize(%q) = empty", s)
		}
		if len(got) > 200 {
			t.Fatalf("Sanitize(%q) = %d bytes, want <= 200", s, len(got))
		}
		if !utf8.ValidString(got) {
			t.Fatalf("Sanitize(%q) = %q, not valid UTF-8", s, got)
		}
		for _, r := range got {
			if isForbiddenRune(r) {
				t.Fatalf("Sanitize(%q) = %q contains forbidden rune %q", s, got, r)
			}
		}
		if again := Sanitize(got); again != got {
			t.Fatalf("Sanitize not idempotent: %q -> %q -> %q", s, got, again)
		}
		if !filepath.IsLocal(got) ||
			strings.ContainsRune(got, '/') || strings.ContainsRune(got, '\\') {
			t.Fatalf("Sanitize(%q) = %q is not a safe local name", s, got)
		}
	})
}
