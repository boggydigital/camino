package camino

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzEnvVarName(f *testing.F) {
	seeds := []string{
		"backups", "my-data", "", "a\x00b", "data2", "a b",
		"Mixed-Case.X", "\u0434\u0430\u043d\u043d\u044b\u0435", "\u00df",
		"..\\x", strings.Repeat("a", 4096),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := envVarName(s)
		if again := envVarName(s); got != again {
			t.Fatalf("envVarName(%q) not deterministic: %q vs %q", s, got, again)
		}
		for _, r := range got {
			if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				t.Fatalf("envVarName(%q) = %q: rune %q outside [A-Z0-9_]", s, got, r)
			}
		}
	})
}

func FuzzSub(f *testing.F) {
	base := filepath.Join(os.TempDir(), "camino-fuzz-base")
	d := &Dirs{paths: map[Dir]string{0: base}, mode: defaultMode}
	seeds := []string{
		"", "..", "../x", "a/../..", "/etc", "a\x00b", "..\\x",
		strings.Repeat("a", 4096),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got, err := d.Sub(0, name)
		if err != nil {
			return
		}
		// A name that cleans to "." (for example "a/..") is local:
		// the result is base itself, which is still confined.
		if got != base && !strings.HasPrefix(got, base+string(filepath.Separator)) {
			t.Fatalf("Sub(%q) = %q, not under %q", name, got, base)
		}
		rel, err := filepath.Rel(base, got)
		if err != nil {
			t.Fatalf("Rel(%q, %q): %v", base, got, err)
		}
		if rel == "" || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("Sub(%q) = %q: rel %q escapes base", name, got, rel)
		}
		for _, elem := range strings.Split(rel, string(filepath.Separator)) {
			if elem == ".." {
				t.Fatalf("Sub(%q) = %q: rel %q has '..' element", name, got, rel)
			}
		}
	})
}
