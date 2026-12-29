//go:build unix

package camino

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestNewMode(t *testing.T) {
	// Read the current umask without changing the effective value.
	old := syscall.Umask(0o022)
	syscall.Umask(old)
	umask := os.FileMode(old) & 0o777

	root := t.TempDir()
	d, err := New(root, map[Dir]string{dirData: "data"}, Mode(0o700))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fi, err := os.Stat(d.Path(dirData))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	want := os.FileMode(0o700) & ^umask
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("mode = %o, want %o (umask %o)", got, want, umask)
	}
}

func TestNewUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses write permission checks")
	}
	root := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(root, 0o555); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer func() {
		os.Chmod(root, 0o755)
	}()
	_, err := New(root, map[Dir]string{dirData: "data"})
	if err == nil {
		t.Fatal("expected error for unwritable root")
	}
	if !strings.Contains(err.Error(), "data") {
		t.Errorf("error %q does not name the logical dir", err)
	}
}

func TestEnsureUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses write permission checks")
	}
	root := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(root, 0o555); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer func() {
		os.Chmod(root, 0o755)
	}()

	// Existing base, failing subdirectory creation.
	d := &Dirs{paths: map[Dir]string{dirData: root}, mode: defaultMode}
	if err := d.Ensure(dirData, "sub"); err == nil {
		t.Error("Ensure creating a sub in an unwritable dir: expected error")
	}

	// Missing base that cannot be created.
	d2 := &Dirs{
		paths: map[Dir]string{dirData: filepath.Join(root, "missing")},
		mode:  defaultMode,
	}
	if err := d2.Ensure(dirData); err == nil {
		t.Error("Ensure creating a missing base in an unwritable dir: expected error")
	}
}
