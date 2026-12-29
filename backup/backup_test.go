package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// bn returns a backup file name for a timestamp hours before testNow.
func bn(hours int) string {
	return Name(testNow.Add(-time.Duration(hours)*time.Hour)) + backupExt
}

func TestName(t *testing.T) {
	vectors := []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 12, 28, 15, 4, 5, 0, time.UTC), "2026-12-28-15-04-05"},
		{time.Date(2026, 12, 28, 17, 4, 5, 0, time.FixedZone("plus2", 2*60*60)), "2026-12-28-15-04-05"},
	}
	for _, tc := range vectors {
		if got := Name(tc.t); got != tc.want {
			t.Errorf("Name(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
}

func TestParseName(t *testing.T) {
	ts, ok := parseName("2026-12-28-15-04-05.tar.gz")
	if !ok || !ts.Equal(time.Date(2026, 12, 28, 15, 4, 5, 0, time.UTC)) {
		t.Errorf("parseName(valid) = (%v, %v)", ts, ok)
	}
	for _, junk := range []string{
		"2026-12-28_15-04-05.tar.gz",         // underscore layout (old naming)
		".backup-2026-12-28-15-04-05.tar.gz", // dot-prefixed (temp-style)
		"2026-12-28-15-04-05",                // no extension
		"junk.tar.gz",                        // unparseable
		"2026-13-28-15-04-05.tar.gz",         // month 13
		"2026-12-28-15-04-05x.tar.gz",        // extra text
		"0000-01-01-0-00-00.tar.gz",          // one-digit hour (fuzz crasher)
		"2026-1-28-15-04-05.tar.gz",          // non-canonical month
		"",
		".tar.gz", // empty middle
	} {
		if _, ok := parseName(junk); ok {
			t.Errorf("parseName(%q) = ok, want failure", junk)
		}
	}
}

// Test vectors mirror pyproto/backup.py; keep both in sync.
var selectVectors = []struct {
	label  string
	names  []string
	maxAge time.Duration
	keep   int
	want   []string
}{
	{"age only", []string{bn(1), bn(25), bn(48)}, 24 * time.Hour, 0, []string{bn(48), bn(25)}},
	{"count only", []string{bn(0), bn(1), bn(2), bn(3), bn(4)}, 0, 2, []string{bn(4), bn(3), bn(2)}},
	{"both", []string{bn(1), bn(2), bn(30), bn(40)}, 24 * time.Hour, 2, []string{bn(40), bn(30)}},
	{"zero policy", []string{bn(1), bn(2), bn(3)}, 0, 0, nil},
	{"all old, newest kept", []string{bn(2), bn(3), bn(4)}, time.Hour, 0, []string{bn(4), bn(3)}},
	{"junk never selected", []string{"not-a-backup", "junk.tar.gz", ".backup-2026-12-28-12-00-00.tar.gz", "2026-12-28-12-00-00x.tar.gz", "", bn(50), bn(1)}, 24 * time.Hour, 0, []string{bn(50)}},
	{"future not old", []string{Name(testNow.Add(time.Hour)) + backupExt, bn(10)}, 0, 1, []string{bn(10)}},
	{"duplicates are a set", []string{bn(30), bn(30), bn(1)}, 24 * time.Hour, 0, []string{bn(30)}},
	{"keep larger than pool", []string{bn(1), bn(2)}, 0, 5, nil},
	{"negative disables", []string{bn(30), bn(1)}, -time.Hour, -2, nil},
}

func TestSelect(t *testing.T) {
	for _, tc := range selectVectors {
		p := Policy{MaxAge: tc.maxAge, Keep: tc.keep}
		got := Select(tc.names, testNow, p)
		if !slices.Equal(got, tc.want) {
			t.Errorf("Select[%s] = %q, want %q", tc.label, got, tc.want)
		}
		rev := slices.Clone(tc.names)
		slices.Reverse(rev)
		if gotRev := Select(rev, testNow, p); !slices.Equal(gotRev, tc.want) {
			t.Errorf("Select[%s] reversed = %q, want %q", tc.label, gotRev, tc.want)
		}
	}
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
}

func readNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func readArchive(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gr)
	got := make(map[string]string)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar: %v", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read %s: %v", hdr.Name, err)
		}
		got[hdr.Name] = string(b)
	}
	return got
}

func TestCreateRoundTrip(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"a.txt":          "alpha\n",
		"sub/b.txt":      "beta\n",
		"sub/deep/c.txt": "gamma\n",
	})
	dst := filepath.Join(t.TempDir(), "backups")
	final, err := Create(src, dst, testNow)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	want := filepath.Join(dst, "2026-12-28-12-00-00.tar.gz")
	if final != want {
		t.Errorf("final = %q, want %q", final, want)
	}
	got := readArchive(t, final)
	wantFiles := map[string]string{
		"a.txt":          "alpha\n",
		"sub/b.txt":      "beta\n",
		"sub/deep/c.txt": "gamma\n",
	}
	if len(got) != len(wantFiles) {
		t.Fatalf("archive regular entries = %d (%#v), want %d", len(got), got, len(wantFiles))
	}
	for name, wantContent := range wantFiles {
		if got[name] != wantContent {
			t.Errorf("archive %q = %q, want %q", name, got[name], wantContent)
		}
	}
	// No temp files left behind.
	if names := readNames(t, dst); !slices.Equal(names, []string{filepath.Base(final)}) {
		t.Errorf("dst entries = %q", names)
	}
}

func TestCreateCollision(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	dst := filepath.Join(t.TempDir(), "backups")
	if _, err := Create(src, dst, testNow); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	_, err := Create(src, dst, testNow)
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("second Create err = %v, want fs.ErrExist", err)
	}
}

func TestCreateDstInSrc(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	// dst inside src.
	_, err := Create(src, filepath.Join(src, "backups"), testNow)
	if !errors.Is(err, ErrDstInSrc) {
		t.Errorf("dst inside src: err = %v, want ErrDstInSrc", err)
	}
	// dst == src.
	_, err = Create(src, src, testNow)
	if !errors.Is(err, ErrDstInSrc) {
		t.Errorf("dst == src: err = %v, want ErrDstInSrc", err)
	}
	// Sibling dst is fine.
	dst := filepath.Join(root, "dst")
	if _, err := Create(src, dst, testNow); err != nil {
		t.Errorf("sibling dst: Create: %v", err)
	}
}

func TestCreateNonDirSrc(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err := Create(file, filepath.Join(root, "dst"), testNow)
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("Create with file src: err = %v", err)
	}
}

func TestCreateMissingSrc(t *testing.T) {
	root := t.TempDir()
	_, err := Create(filepath.Join(root, "nope"), filepath.Join(root, "dst"), testNow)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Create missing src: err = %v, want fs.ErrNotExist", err)
	}
}

func TestCreateNestedDst(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	dst := filepath.Join(t.TempDir(), "a", "b", "backups")
	final, err := Create(src, dst, testNow)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if filepath.Dir(final) != dst {
		t.Errorf("final = %q, want under %q", final, dst)
	}
}

func TestCreateDstUnderFile(t *testing.T) {
	root := t.TempDir()
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	_, err := Create(src, filepath.Join(blocker, "sub"), testNow)
	if err == nil || !strings.Contains(err.Error(), "create destination") {
		t.Errorf("Create with dst under a file: err = %v", err)
	}
}

func TestPrune(t *testing.T) {
	dst := t.TempDir()
	for _, name := range []string{bn(1), bn(30), bn(48)} {
		if err := os.WriteFile(filepath.Join(dst, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	young := filepath.Join(dst, ".backup-young")
	old := filepath.Join(dst, ".backup-old")
	if err := os.WriteFile(young, []byte("x"), 0o600); err != nil {
		t.Fatalf("write young: %v", err)
	}
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatalf("write old: %v", err)
	}
	fresh := testNow.Add(-5 * time.Minute)
	if err := os.Chtimes(young, fresh, fresh); err != nil {
		t.Fatalf("chtimes young: %v", err)
	}
	stale := testNow.Add(-2 * time.Hour)
	if err := os.Chtimes(old, stale, stale); err != nil {
		t.Fatalf("chtimes old: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dst, "unrelated.txt"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write unrelated: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dst, "subdir"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if err := Prune(dst, testNow, Policy{MaxAge: 24 * time.Hour}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	// bn(30) and bn(48) are older than 24h; bn(1) is the newest and
	// stays. The old temp is removed, the young temp stays; unrelated
	// entries and the subdir stay.
	want := []string{bn(1), ".backup-young", "subdir", "unrelated.txt"}
	if got := readNames(t, dst); !slices.Equal(got, want) {
		t.Errorf("after Prune = %q, want %q", got, want)
	}
}

func TestPruneNoPolicyKeepsBackupsButCleansOldTemps(t *testing.T) {
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, bn(100)), []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	old := filepath.Join(dst, ".backup-old")
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	stale := testNow.Add(-2 * time.Hour)
	if err := os.Chtimes(old, stale, stale); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if err := Prune(dst, testNow, Policy{}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if got := readNames(t, dst); !slices.Equal(got, []string{bn(100)}) {
		t.Errorf("after Prune = %q, want [%q]", got, bn(100))
	}
}

func TestPruneMissingDir(t *testing.T) {
	err := Prune(filepath.Join(t.TempDir(), "nope"), testNow, Policy{})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Prune missing dir: err = %v, want fs.ErrNotExist", err)
	}
}
