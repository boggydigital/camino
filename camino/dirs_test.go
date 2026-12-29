package camino

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	dirData    Dir = 1
	dirBackups Dir = 2
)

// Test vectors mirror pyproto/dirs.py; keep both in sync.
var envVarNames = []struct{ in, want string }{
	{"backups", "BACKUPS"},
	{"my-data", "MY_DATA"},
	{"data2", "DATA2"},
	{"Mixed-Case.X", "MIXED_CASE_X"},
	{"a b", "A_B"},
	{"a\x00b", "A_B"},
	{"", ""},
	{"данные", "______"},
	{"ß", "_"},
	{"Ünïcodé", "_N_COD_"},
}

func TestEnvVarNameVectors(t *testing.T) {
	for _, tc := range envVarNames {
		if got := envVarName(tc.in); got != tc.want {
			t.Errorf("envVarName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNewDefaultResolution(t *testing.T) {
	root := t.TempDir()
	names := map[Dir]string{dirData: "data", dirBackups: "backups"}
	d, err := New(root, names)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	wantData := filepath.Join(root, "data")
	wantBackups := filepath.Join(root, "backups")
	if got := d.Path(dirData); got != wantData {
		t.Errorf("Path(Data) = %q, want %q", got, wantData)
	}
	if got := d.Path(dirBackups); got != wantBackups {
		t.Errorf("Path(Backups) = %q, want %q", got, wantBackups)
	}
	for _, dir := range []Dir{dirData, dirBackups} {
		fi, err := os.Stat(d.Path(dir))
		if err != nil || !fi.IsDir() {
			t.Errorf("stat %q: %v", d.Path(dir), err)
		}
	}
}

// TestNewEnvOverride uses t.Setenv, so it must not call t.Parallel.
func TestNewEnvOverride(t *testing.T) {
	ov := filepath.Join(t.TempDir(), "ov")
	t.Setenv("CAMINO_DATA", ov)
	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := d.Path(dirData); got != ov {
		t.Errorf("Path(Data) = %q, want %q", got, ov)
	}
}

// TestNewEmptyEnvIgnored uses t.Setenv, so it must not call t.Parallel.
func TestNewEmptyEnvIgnored(t *testing.T) {
	t.Setenv("CAMINO_DATA", "")
	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	want := filepath.Join(root, "data")
	if got := d.Path(dirData); got != want {
		t.Errorf("Path(Data) = %q, want %q", got, want)
	}
}

// TestNewRelativeOverrideRejected uses t.Setenv, so it must not call t.Parallel.
func TestNewRelativeOverrideRejected(t *testing.T) {
	t.Setenv("CAMINO_DATA", "rel/ov")
	root := t.TempDir()
	_, err := New(root, map[Dir]string{dirData: "data"})
	if err == nil {
		t.Fatal("expected error for relative override")
	}
	if !strings.Contains(err.Error(), "CAMINO_DATA") {
		t.Errorf("error %q does not name the variable", err)
	}
}

func TestNewInvalidNames(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"", "..", "/abs", "a/../../b"} {
		_, err := New(root, map[Dir]string{dirData: name})
		if err == nil {
			t.Errorf("New with name %q: expected error", name)
			continue
		}
		if !strings.Contains(err.Error(), "dir 1") {
			t.Errorf("New with name %q: error %q does not name the entry", name, err)
		}
	}
}

func TestNewCollision(t *testing.T) {
	root := t.TempDir()
	_, err := New(root, map[Dir]string{dirData: "data", dirBackups: "data/"})
	if err == nil || !strings.Contains(err.Error(), "same path") {
		t.Fatalf("expected collision error, got %v", err)
	}
	// Nested paths are allowed.
	d, err := New(root, map[Dir]string{dirData: "data", dirBackups: "data/nested"})
	if err != nil {
		t.Fatalf("New nested: %v", err)
	}
	want := filepath.Join(d.Path(dirData), "nested")
	if got := d.Path(dirBackups); got != want {
		t.Errorf("Path(Backups) = %q, want %q", got, want)
	}
}

func TestNewEnvVarCollision(t *testing.T) {
	root := t.TempDir()
	_, err := New(root, map[Dir]string{dirData: "my-data", dirBackups: "my_data"})
	if err == nil || !strings.Contains(err.Error(), "same environment variable") {
		t.Fatalf("expected env-var collision error, got %v", err)
	}
	if !strings.Contains(err.Error(), "CAMINO_MY_DATA") {
		t.Errorf("error %q does not name the variable", err)
	}
}

func TestNewPathExistsAsFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "data"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	_, err := New(root, map[Dir]string{dirData: "data"})
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected not-a-directory error, got %v", err)
	}
}

func TestNewIndependentInstances(t *testing.T) {
	root1 := t.TempDir()
	root2 := t.TempDir()
	d1, err := New(root1, map[Dir]string{dirData: "data"})
	if err != nil {
		t.Fatalf("New first: %v", err)
	}
	d2, err := New(root2, map[Dir]string{dirBackups: "backups"})
	if err != nil {
		t.Fatalf("New second: %v", err)
	}
	if got, want := d1.Path(dirData), filepath.Join(root1, "data"); got != want {
		t.Errorf("first Dirs changed: Path(Data) = %q, want %q", got, want)
	}
	if got, want := d2.Path(dirBackups), filepath.Join(root2, "backups"); got != want {
		t.Errorf("second Dirs: Path(Backups) = %q, want %q", got, want)
	}
}

func TestPathPanics(t *testing.T) {
	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic for unregistered Dir")
		}
		msg, ok := r.(string)
		if !ok || !strings.Contains(msg, "999") {
			t.Fatalf("panic = %v, want message naming dir 999", r)
		}
	}()
	d.Path(Dir(999))
	t.Fatal("no panic for unregistered Dir")
}

// IsLocal accepts '.' elements: Clean removes them, so "a/.." is local
// (it cleans to "."). Only paths whose Clean form keeps a '..' element,
// or that are empty/absolute, are rejected.
var subRejects = []string{"", "..", "../x", "a/../../b", "/abs", "/abs/x"}

var subAccepts = []string{"a", "a/b", "x2", "a b", "a//b", ".", "./a", "a/..", "a/.", "a/"}

func TestSubVectors(t *testing.T) {
	d := &Dirs{paths: map[Dir]string{dirData: "/base"}, mode: defaultMode}
	for _, name := range subRejects {
		if _, err := d.Sub(dirData, name); err == nil {
			t.Errorf("Sub(%q): expected error", name)
		}
	}
	for _, name := range subAccepts {
		got, err := d.Sub(dirData, name)
		if err != nil {
			t.Errorf("Sub(%q): %v", name, err)
			continue
		}
		// A name that cleans to "." (for example "a/..") is local:
		// the result is base itself, which is still confined.
		if got != "/base" && !strings.HasPrefix(got, "/base/") {
			t.Errorf("Sub(%q) = %q, not under /base/", name, got)
		}
	}
}

func TestEnsureIdempotent(t *testing.T) {
	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for pass := range 2 {
		if err := d.Ensure(dirData, "nested", "deep/nested"); err != nil {
			t.Fatalf("Ensure pass %d: %v", pass, err)
		}
	}
	for _, p := range []string{
		filepath.Join(d.Path(dirData), "nested"),
		filepath.Join(d.Path(dirData), "deep", "nested"),
	} {
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() {
			t.Errorf("stat %q: %v", p, err)
		}
	}
	if err := d.Ensure(dirData, "../escape"); err == nil {
		t.Error("Ensure with non-local name: expected error")
	}
}

func TestNewEmptyRoot(t *testing.T) {
	_, err := New("", map[Dir]string{dirData: "data"})
	if err == nil || !strings.Contains(err.Error(), "root is empty") {
		t.Fatalf("expected empty-root error, got %v", err)
	}
}

func TestNewEmptyPrefix(t *testing.T) {
	root := t.TempDir()
	_, err := New(root, map[Dir]string{dirData: "data"}, EnvPrefix(""))
	if err == nil || !strings.Contains(err.Error(), "prefix is empty") {
		t.Fatalf("expected empty-prefix error, got %v", err)
	}
}

// TestNewEnvPrefixOption uses t.Setenv, so it must not call t.Parallel.
func TestNewEnvPrefixOption(t *testing.T) {
	ov := filepath.Join(t.TempDir(), "ov")
	t.Setenv("TESTX_DATA", ov)
	t.Setenv("CAMINO_DATA", "/wrong")
	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"}, EnvPrefix("testx"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := d.Path(dirData); got != ov {
		t.Errorf("Path(Data) = %q, want %q", got, ov)
	}
}
