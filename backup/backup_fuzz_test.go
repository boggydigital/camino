package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func FuzzParseName(f *testing.F) {
	f.Add("2026-12-28-15-04-05.tar.gz")
	f.Add("2026-12-28_15-04-05.tar.gz")
	f.Add(".backup-2026-12-28-15-04-05.tar.gz")
	f.Add("junk.tar.gz")
	f.Add("")
	f.Add(".tar.gz")
	f.Add("2026-12-28-15-04-05x.tar.gz")
	f.Add("0000-01-01-0-00-00.tar.gz")
	f.Fuzz(func(t *testing.T, s string) {
		ts, ok := parseName(s)
		if !ok {
			return
		}
		// A successfully parsed name round-trips through Name.
		if got := Name(ts) + backupExt; got != s {
			t.Fatalf("parseName(%q) round-trip = %q", s, got)
		}
	})
}

func FuzzSelect(f *testing.F) {
	seed := strings.Join([]string{
		"2026-12-28-11-00-00.tar.gz",
		"2026-12-28-00-00-00.tar.gz",
		"2026-12-26-12-00-00.tar.gz",
		".backup-2026-12-28-11-00-00.tar.gz",
		"junk",
	}, "\n")
	// 1798459200 = 2026-12-28T12:00:00Z = testNow.Unix().
	f.Add(seed, int64(1798459200), int64(86400), 2)
	f.Add(seed, int64(1798459200), int64(0), 0)
	f.Add("2026-12-28-12-00-00.tar.gz", int64(1798459200), int64(0), 1)
	// Fuzz arguments must be scalars or []byte, so names arrive as a
	// newline-separated string.
	f.Fuzz(func(t *testing.T, raw string, nowUnix, maxAgeSec int64, keep int) {
		names := strings.Split(raw, "\n")
		now := time.Unix(nowUnix, 0).UTC()
		p := Policy{MaxAge: time.Duration(maxAgeSec) * time.Second, Keep: keep}
		sel := Select(names, now, p)

		in := make(map[string]bool, len(names))
		valid := make(map[string]bool)
		for _, n := range names {
			in[n] = true
			if _, ok := parseName(n); ok {
				valid[n] = true
			}
		}
		selSet := make(map[string]bool, len(sel))
		for _, n := range sel {
			if !in[n] {
				t.Fatalf("selected %q not in input", n)
			}
			if !valid[n] {
				t.Fatalf("selected non-matching %q", n)
			}
			selSet[n] = true
		}
		// Never newest.
		if len(valid) > 0 {
			newest := ""
			var newestTs time.Time
			first := true
			for n := range valid {
				ts, _ := parseName(n)
				if first || ts.After(newestTs) || (ts.Equal(newestTs) && n > newest) {
					newest, newestTs, first = n, ts, false
				}
			}
			if selSet[newest] {
				t.Fatalf("newest %q selected", newest)
			}
		}
		// Kept set capped at Keep when Keep > 0.
		if keep > 0 {
			kept := 0
			for n := range valid {
				if !selSet[n] {
					kept++
				}
			}
			if kept > keep {
				t.Fatalf("kept %d > keep %d", kept, keep)
			}
		}
		// Permutation invariance (reversal).
		rev := slices.Clone(names)
		slices.Reverse(rev)
		if got := Select(rev, now, p); !slices.Equal(got, sel) {
			t.Fatalf("not permutation-invariant: %q vs %q", sel, got)
		}
	})
}

func FuzzArchiveRoundTrip(f *testing.F) {
	f.Add([]byte("alpha\n"))
	f.Add([]byte(""))
	f.Add([]byte(strings.Repeat("x", 10000)))
	f.Fuzz(func(t *testing.T, data []byte) {
		src := t.TempDir()
		if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(src, "a.txt"), data, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		beta := append([]byte("beta\n"), data...)
		if err := os.WriteFile(filepath.Join(src, "sub", "b.txt"), beta, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		dst := filepath.Join(t.TempDir(), "backups")
		final, err := Create(src, dst, testNow)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		got := readArchive(t, final)
		want := map[string]string{"a.txt": string(data), "sub/b.txt": string(beta)}
		if len(got) != len(want) {
			t.Fatalf("archive entries = %d, want %d", len(got), len(want))
		}
		for name, wantContent := range want {
			if got[name] != wantContent {
				t.Fatalf("archive %q mismatch", name)
			}
		}
	})
}
