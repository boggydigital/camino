package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Layout is the backup timestamp layout. Backup names are rendered in
// UTC.
const Layout = "2006-01-02_15-04-05"

const (
	// backupPrefix prefixes both completed backups and in-progress
	// temp files, so all backup artifacts are recognizable together.
	backupPrefix = ".backup-"
	// backupExt is the extension of completed backups. Temp files
	// created by Create lack it, so they are never mistaken for
	// completed backups.
	backupExt = ".tar.gz"
	// dirMode is the mode of directories created for backups.
	dirMode = 0o700
	// tempFileMaxAge is the age after which Prune considers a
	// .backup-* temp file abandoned and removes it. Younger temp
	// files may belong to an in-progress Create; mirrors kevlar's
	// tempFileMaxAge.
	tempFileMaxAge = time.Hour
)

// ErrDstInSrc is returned by Create when dstDir is inside (or equal
// to) src: the backup would contain itself.
var ErrDstInSrc = errors.New("backup destination is inside the source directory")

// Name returns the backup name for t, rendered in UTC.
func Name(t time.Time) string {
	return t.UTC().Format(Layout)
}

// parseName extracts the timestamp from a backup file name. It reports
// false for names that are not backup names.
func parseName(name string) (time.Time, bool) {

	if !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupExt) {
		return time.Time{}, false
	}

	middle := strings.TrimSuffix(strings.TrimPrefix(name, backupPrefix), backupExt)

	ts, err := time.Parse(Layout, middle)
	if err != nil {
		return time.Time{}, false
	}

	// Only canonical names are backup names: time.Parse accepts some
	// non-canonical forms (e.g., one-digit hours), which Name never
	// produces.
	if ts.Format(Layout) != middle {
		return time.Time{}, false
	}

	return ts, true
}

// Create archives the directory tree rooted at src as a gzip-compressed
// tar file named backupPrefix+Name(now)+backupExt in dstDir, and
// returns the path of the completed backup.
//
// The archive contains the contents of src (not the directory itself).
// Symlinks are stored as symlinks and are not followed; sockets, FIFOs,
// and device nodes are rejected with an error rather than archived.
//
// The backup is written to a temp file first and renamed into place, so
// a completed backup is never partial. If dstDir does not exist it is
// created with dirMode. Create fails with an error wrapping fs.ErrExist
// if a backup with the same name already exists (one backup per second
// per dstDir).
func Create(src, dstDir string, now time.Time) (string, error) {

	fi, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("stat src: %w", err)
	}

	if !fi.IsDir() {
		return "", fmt.Errorf("src %q is not a directory", src)
	}

	if err := checkDstNotInSrc(src, dstDir); err != nil {
		return "", err
	}

	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return "", fmt.Errorf("create destination: %w", err)
	}

	final := filepath.Join(dstDir, backupPrefix+Name(now)+backupExt)
	if _, err := os.Stat(final); err == nil {
		return "", fmt.Errorf("%w: %s", fs.ErrExist, final)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("stat destination: %w", err)
	}

	if err := checkSpecialFiles(src); err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(dstDir, backupPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("create temp: %w", err)
	}

	if err := writeArchive(tmp, src); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", fmt.Errorf("archive: %w", err)
	}

	if err := os.Rename(tmp.Name(), final); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", fmt.Errorf("rename: %w", err)
	}

	slog.Debug("backup: created", "src", src, "file", final)
	return final, nil
}

// writeArchive writes src as a gzip-compressed tar archive to f. All
// closers run in order and their errors are joined: the tar writer must
// be closed before the gzip writer, which must be closed before the
// file.
func writeArchive(f *os.File, src string) error {
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	addErr := tw.AddFS(os.DirFS(src))
	return errors.Join(addErr, tw.Close(), gz.Close(), f.Close())
}

// checkDstNotInSrc rejects dstDir inside or equal to src.
func checkDstNotInSrc(src, dstDir string) error {

	absSrc, err := filepath.Abs(src)
	if err != nil {
		return fmt.Errorf("abs src: %w", err)
	}

	absDst, err := filepath.Abs(dstDir)
	if err != nil {
		return fmt.Errorf("abs dst: %w", err)
	}

	// Resolve symlinks as far as possible on both sides. dst may not
	// exist yet, so resolve its deepest existing ancestor instead of
	// falling back to the unresolved path — otherwise a resolved src
	// (e.g., macOS /var -> /private/var) and an unresolved dst would
	// compare as unrelated.
	evalSrc := evalPathExisting(absSrc)
	evalDst := evalPathExisting(absDst)

	rel, err := filepath.Rel(evalSrc, evalDst)
	if err != nil {
		// Rel only fails when the paths share no known relative
		// location (Windows volume mismatch); treat as incomparable
		// and proceed.
		return nil
	}

	// Outside dst is exactly ".." or starts with a ".." path element;
	// anything else ("." or a clean relative path) is src itself or
	// inside it.
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("%w: %q inside %q", ErrDstInSrc, dstDir, src)
	}

	return nil
}

// evalPathExisting resolves symlinks in p as far as possible: p itself
// when it exists, otherwise the deepest existing ancestor with the
// remaining components reattached.
func evalPathExisting(p string) string {

	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}

	parent := filepath.Dir(p)
	if parent == p {
		return p
	}

	return filepath.Join(evalPathExisting(parent), filepath.Base(p))
}

// checkSpecialFiles walks src (without following symlinks) and rejects
// sockets, FIFOs, and device nodes: they cannot be archived faithfully
// (a FIFO read would block forever) and os.DirFS cannot serve their
// contents.
func checkSpecialFiles(src string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 || d.Type().IsRegular() {
			return nil
		}
		return fmt.Errorf("unsupported file type %s: %s", d.Type(), path)
	})
}

// Prune removes backups selected by Select and abandoned temp files
// from dir.
//
// Temp files — .backup-* entries without the backup extension — are
// removed once at least tempFileMaxAge old; younger ones may belong to
// an in-progress Create. Directories and unrelated entries are left
// alone. All failures are collected and returned joined; a missing dir
// is an error.
func Prune(dir string, now time.Time, p Policy) error {

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read dir: %w", err)
	}

	var backupNames, tempNames []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, backupPrefix) {
			continue
		}
		if strings.HasSuffix(name, backupExt) {
			backupNames = append(backupNames, name)
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // skip unstatable temp files, mirroring kevlar
		}
		if now.Sub(fi.ModTime()) >= tempFileMaxAge {
			tempNames = append(tempNames, name)
		}
	}

	selected := Select(backupNames, now, p)

	var errs []error
	for _, name := range selected {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			errs = append(errs, err)
		}
	}
	for _, name := range tempNames {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			errs = append(errs, err)
		}
	}

	slog.Debug("backup: pruned", "backups", len(selected), "temps", len(tempNames))
	return errors.Join(errs...)
}
