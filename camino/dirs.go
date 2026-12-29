package camino

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Dir is a logical directory. Each service declares its own constants.
type Dir int

// config holds the options applied by New.
type config struct {
	prefix string
	mode   os.FileMode
}

// Option configures New.
type Option func(*config)

const (
	defaultEnvPrefix             = "CAMINO"
	defaultMode      os.FileMode = 0o755
)

// EnvPrefix sets the environment variable prefix used for per-directory
// overrides. The prefix is upper-cased once in New, so EnvPrefix("camino")
// is equivalent to EnvPrefix("CAMINO"). The default is "CAMINO".
//
// The prefix is joined with the upper-cased, sanitized logical name by an
// underscore, so the name "backups" becomes "CAMINO_BACKUPS". Callers
// should keep the prefix a valid environment-variable component.
func EnvPrefix(p string) Option {
	return func(c *config) { c.prefix = strings.ToUpper(p) }
}

// Mode sets the mode used for directories created by New and Ensure.
// The default is 0o755. The effective mode is the requested mode with the
// process umask removed.
func Mode(m os.FileMode) Option {
	return func(c *config) { c.mode = m }
}

// Dirs holds resolved, created directories. It is immutable after New.
type Dirs struct {
	paths map[Dir]string
	mode  os.FileMode
}

// New validates, resolves, and creates the directories described by names.
//
// Each logical directory is resolved in this order:
//
//  1. The environment variable PREFIX_NAME, where NAME is the upper-cased
//     logical name with every character outside [A-Z0-9] mapped to '_'.
//     An unset or empty variable is not an override, because Compose often
//     passes empty values. An override must be an absolute path.
//  2. Otherwise, root joined with the logical name.
//
// The resulting path is made absolute and cleaned. Two directories that
// resolve to the same path are rejected, and so are two names that map
// to the same environment variable (one override would then apply to
// both); nesting is allowed. A name that cleans to "." (for example "."
// or "a/..") resolves to root itself.
// Directories are then created with the configured mode and checked for
// writability.
//
// New returns nil and an error if anything fails; no half-built value is
// returned. Directory creation happens only after all validation,
// resolution, and collision checks pass, but a failed New may still have
// created some directories: there is no rollback.
func New(root string, names map[Dir]string, opts ...Option) (*Dirs, error) {

	cfg := config{prefix: defaultEnvPrefix, mode: defaultMode}
	for _, opt := range opts {
		opt(&cfg)
	}

	if root == "" {
		return nil, errors.New("camino: root is empty")
	}

	if cfg.prefix == "" {
		return nil, errors.New("camino: environment variable prefix is empty")
	}

	// Sorted iteration keeps validation and error messages deterministic.
	dirs := slices.Sorted(maps.Keys(names))

	seen := make(map[string]Dir, len(names))

	for _, dir := range dirs {
		name := names[dir]
		if name == "" {
			return nil, fmt.Errorf("camino: dir %d: empty name", dir)
		}
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("camino: dir %d (%q): name %q is not local", dir, name, name)
		}
		varName := cfg.prefix + "_" + envVarName(name)
		if other, ok := seen[varName]; ok {
			return nil, fmt.Errorf("camino: dirs %d (%q) and %d (%q) map to the same environment variable %s",
				other, names[other], dir, name, varName)
		}
		seen[varName] = dir
	}

	paths := make(map[Dir]string, len(names))
	byPath := make(map[string]Dir, len(names))

	for _, dir := range dirs {
		name := names[dir]
		varName := cfg.prefix + "_" + envVarName(name)
		path, err := resolvePath(root, varName, name)
		if err != nil {
			return nil, fmt.Errorf("camino: dir %d (%q): %w", dir, name, err)
		}
		if other, ok := byPath[path]; ok {
			return nil, fmt.Errorf("camino: dirs %d (%q) and %d (%q) resolve to the same path %s",
				other, names[other], dir, name, path)
		}
		byPath[path] = dir
		paths[dir] = path
		slog.Debug("camino: dir resolved", "dir", dir, "name", name, "path", path)
	}

	for _, dir := range dirs {
		name := names[dir]
		path := paths[dir]
		if fi, err := os.Stat(path); err == nil {
			if !fi.IsDir() {
				return nil, fmt.Errorf("camino: dir %d (%q): %s exists but is not a directory", dir, name, path)
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("camino: dir %d (%q): stat %s: %w", dir, name, path, err)
		}
		if err := os.MkdirAll(path, cfg.mode); err != nil {
			return nil, fmt.Errorf("camino: dir %d (%q): mkdir %s: %w", dir, name, path, err)
		}
		if err := checkWritable(path); err != nil {
			return nil, fmt.Errorf("camino: dir %d (%q): %s is not writable: %w", dir, name, path, err)
		}
	}

	return &Dirs{paths: paths, mode: cfg.mode}, nil
}

// resolvePath resolves one logical directory to an absolute, cleaned path.
func resolvePath(root, varName, name string) (string, error) {

	path := filepath.Join(root, name)
	if ov, ok := os.LookupEnv(varName); ok && ov != "" {
		if !filepath.IsAbs(ov) {
			return "", fmt.Errorf("environment variable %s is not an absolute path", varName)
		}
		path = ov
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	return filepath.Clean(abs), nil
}

// envVarName upper-cases name and maps every character outside [A-Z0-9]
// to '_'. For example, "my-data" becomes "MY_DATA".
func envVarName(name string) string {

	var b strings.Builder
	b.Grow(len(name))
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}

	return b.String()
}

// checkWritable creates and removes a temporary file in dir.
func checkWritable(dir string) error {

	f, err := os.CreateTemp(dir, ".camino-*")
	if err != nil {
		return err
	}

	tmp := f.Name()
	if err := f.Close(); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}

	return os.Remove(tmp)
}

// Path returns the resolved physical path for dir.
//
// Path panics if dir was not given to New. That is a programming error.
func (d *Dirs) Path(dir Dir) string {
	p, ok := d.paths[dir]
	if !ok {
		panic(fmt.Sprintf("camino: dir %d is not registered", dir))
	}
	return p
}

// Sub returns Path(dir) joined with name. It creates nothing.
//
// name must be non-empty and local (relative, without '.' or '..'
// elements), so the result is always confined to Path(dir).
func (d *Dirs) Sub(dir Dir, name string) (string, error) {
	if name == "" || !filepath.IsLocal(name) {
		return "", fmt.Errorf("camino: dir %d: sub path %q is not local", dir, name)
	}
	return filepath.Join(d.Path(dir), name), nil
}

// Ensure creates Path(dir) and each named subdirectory beneath it, using
// the configured mode. It is idempotent.
func (d *Dirs) Ensure(dir Dir, names ...string) error {

	base := d.Path(dir)
	if err := os.MkdirAll(base, d.mode); err != nil {
		return fmt.Errorf("camino: dir %d: mkdir %s: %w", dir, base, err)
	}

	for _, name := range names {
		p, err := d.Sub(dir, name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(p, d.mode); err != nil {
			return fmt.Errorf("camino: dir %d: mkdir %s: %w", dir, p, err)
		}
	}

	return nil
}
