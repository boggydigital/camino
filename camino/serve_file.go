package camino

import (
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
)

// serveConfig holds the resolved options for ServeFile.
type serveConfig struct {
	download    bool
	name        string // download filename; "" → filepath.Base(path)
	contentType string // override; "" → deduced from path by ServeContent
}

// ServeOption configures ServeFile. Options are applied in order;
// later options override earlier ones.
type ServeOption func(*serveConfig)

// Download forces a download response: Content-Disposition:
// attachment with the file's base name as the filename. The
// Content-Type is still deduced from the path unless overridden with
// ContentType.
func Download() ServeOption {
	return func(c *serveConfig) { c.download = true }
}

// DownloadName forces a download response with the given filename
// (escaped per RFC 2231/2616). It implies Download. Use when the
// download filename should differ from the file's base name.
func DownloadName(name string) ServeOption {
	return func(c *serveConfig) {
		c.download = true
		c.name = name
	}
}

// ContentType overrides the Content-Type. By default http.ServeContent
// deduces it from the path's file extension (falling back to content
// sniffing); use this to force e.g. application/octet-stream.
func ContentType(ct string) ServeOption {
	return func(c *serveConfig) { c.contentType = ct }
}

// ServeFile writes the file at path as an HTTP response.
//
// The path must come from server-side logic, never from raw r.URL.Path;
// if it is built from user input, sanitize it first (see Sanitize
// and Dir).
//
// By default the Content-Type is deduced from the path's file
// extension (falling back to content sniffing by http.ServeContent),
// and no Content-Disposition header is set (inline preview). Pass
// Download or DownloadName to force a download, and ContentType to
// override the type.
//
// Errors are logged via slog and never sent to the client with path
// information: a missing path or a non-regular file (directory, FIFO,
// socket) gets a bare 404, and stat or open failures get a generic
// 500. Stat runs before the open, so a FIFO is rejected instead of
// blocking — opening a FIFO waits for a writer.
func ServeFile(w http.ResponseWriter, r *http.Request, path string, opts ...ServeOption) {

	cfg := serveConfig{}
	for _, opt := range opts {
		opt(&cfg)
	}

	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			slog.Warn("camino: not found", "path", path)
			http.NotFound(w, r)
			return
		}
		slog.Error("camino: stat failed", "path", path, "err", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if !fi.Mode().IsRegular() {
		slog.Warn("camino: not a regular file", "path", path)
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(path)
	if err != nil {
		slog.Error("camino: open failed", "path", path, "err", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	if cfg.contentType != "" {
		w.Header().Set("Content-Type", cfg.contentType)
	}

	if cfg.download {
		name := cfg.name
		if name == "" {
			name = filepath.Base(path)
		}
		w.Header().Set("Content-Disposition",
			mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}

	slog.Debug("camino: serving", "path", path, "download", cfg.download)

	http.ServeContent(w, r, filepath.Base(path), fi.ModTime(), f)
}
