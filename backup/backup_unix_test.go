//go:build unix

package backup

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCreateSymlinksStoredAsSymlinks(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"a.txt":     "alpha\n",
		"sub/b.txt": "beta\n",
	})
	for link, target := range map[string]string{
		"link":       "a.txt",
		"sub/uplink": "../a.txt",
		"dirlink":    "sub",
	} {
		if err := os.Symlink(target, filepath.Join(src, filepath.FromSlash(link))); err != nil {
			t.Fatalf("symlink %s: %v", link, err)
		}
	}
	dst := filepath.Join(t.TempDir(), "backups")
	final, err := Create(src, dst, testNow)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Empirical pin (WORKPLAN verification item): AddFS stores
	// symlinks as symlink entries via ReadLinkFS and does not follow
	// them. If this fails, inspect the actual entries and adapt.
	f, err := os.Open(final)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gr)
	links := make(map[string]string)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar: %v", err)
		}
		if strings.HasPrefix(hdr.Name, "dirlink/") {
			t.Errorf("symlink-to-dir was recursed into: %q", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeSymlink {
			links[hdr.Name] = hdr.Linkname
		}
	}
	want := map[string]string{
		"link":       "a.txt",
		"sub/uplink": "../a.txt",
		"dirlink":    "sub",
	}
	if len(links) != len(want) {
		t.Fatalf("symlink entries = %#v, want %#v", links, want)
	}
	for name, wantTarget := range want {
		if links[name] != wantTarget {
			t.Errorf("symlink %q target = %q, want %q", name, links[name], wantTarget)
		}
	}
}

func TestCreateRejectsSpecialFiles(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	fifo := filepath.Join(src, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	listener, err := net.Listen("unix", filepath.Join(src, "sock"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	dst := filepath.Join(t.TempDir(), "backups")
	// The walk-based check must reject FIFOs and sockets before
	// archiving: a FIFO read would block forever. If this test hangs,
	// the check regressed.
	_, err = Create(src, dst, testNow)
	if err == nil {
		t.Fatal("Create with FIFO/socket: expected error")
	}
	if !strings.Contains(err.Error(), "unsupported file type") {
		t.Errorf("Create err = %v, want unsupported-file-type", err)
	}
	// No temp files left behind.
	for _, name := range readNames(t, dst) {
		if strings.HasPrefix(name, backupPrefix) {
			t.Errorf("leftover temp file %q", name)
		}
	}
}

func TestCreateDirMode(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permission bits")
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	dst := filepath.Join(t.TempDir(), "backups")
	if _, err := Create(src, dst, testNow); err != nil {
		t.Fatalf("Create: %v", err)
	}
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat dst: %v", err)
	}
	if mode := fi.Mode().Perm(); mode != 0o700 {
		t.Errorf("dst mode = %o, want 700", mode)
	}
	final := filepath.Join(dst, backupPrefix+Name(testNow)+backupExt)
	fi, err = os.Stat(final)
	if err != nil {
		t.Fatalf("stat final: %v", err)
	}
	if mode := fi.Mode().Perm(); mode != 0o600 {
		t.Errorf("backup mode = %o, want 600", mode)
	}
}

func TestCreateUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files with mode 000")
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	secret := filepath.Join(src, "secret.txt")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(secret, 0o600)
	dst := filepath.Join(t.TempDir(), "backups")
	_, err := Create(src, dst, testNow)
	if err == nil || !strings.Contains(err.Error(), "archive:") {
		t.Errorf("Create with unreadable file: err = %v", err)
	}
	// The temp file is cleaned up on failure.
	for _, name := range readNames(t, dst) {
		if strings.HasPrefix(name, backupPrefix) {
			t.Errorf("leftover temp file %q", name)
		}
	}
}

func TestCreateDstNoAccess(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses permission checks")
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	dst := filepath.Join(t.TempDir(), "backups")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(dst, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(dst, 0o700)
	// Stat(final) fails with EACCES (no search permission on dst),
	// which is not fs.ErrNotExist.
	_, err := Create(src, dst, testNow)
	if err == nil || !strings.Contains(err.Error(), "stat destination") {
		t.Errorf("Create with inaccessible dst: err = %v", err)
	}
}

func TestCreateDstReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses permission checks")
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	dst := filepath.Join(t.TempDir(), "backups")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(dst, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(dst, 0o700)
	// CreateTemp fails: dst is not writable.
	_, err := Create(src, dst, testNow)
	if err == nil || !strings.Contains(err.Error(), "create temp") {
		t.Errorf("Create with read-only dst: err = %v", err)
	}
}

func TestCreateRejectsUnreadableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads directories with mode 000")
	}
	src := t.TempDir()
	writeTree(t, src, map[string]string{"a.txt": "alpha\n"})
	sub := filepath.Join(src, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(sub, 0o755)
	dst := filepath.Join(t.TempDir(), "backups")
	if _, err := Create(src, dst, testNow); err == nil {
		t.Error("Create with unreadable dir: expected error")
	}
}

func TestPruneRemoveError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses permission checks")
	}
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, bn(30)), []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	temp := filepath.Join(dst, ".backup-old")
	if err := os.WriteFile(temp, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	stale := testNow.Add(-2 * time.Hour)
	if err := os.Chtimes(temp, stale, stale); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if err := os.Chmod(dst, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(dst, 0o700)
	// Removals fail (dst not writable); errors are joined and returned.
	if err := Prune(dst, testNow, Policy{MaxAge: 24 * time.Hour}); err == nil {
		t.Error("Prune with unwritable dir: expected error")
	}
	if got := readNames(t, dst); len(got) != 2 {
		t.Errorf("after Prune = %q, want both files kept", got)
	}
}
