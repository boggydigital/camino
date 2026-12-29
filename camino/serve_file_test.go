package camino

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeFile writes body to path with mode 0600.
func writeFile(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// serveFileDo calls ServeFile with a GET request (optionally mutated)
// and returns the response.
func serveFileDo(t *testing.T, path string, opts []ServeOption, mutate func(*http.Request)) *http.Response {
	t.Helper()
	req := httptest.NewRequest("GET", "/", nil)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	ServeFile(rec, req, path, opts...)
	return rec.Result()
}

func TestServeFileInline(t *testing.T) {
	dir := t.TempDir()
	body := []byte("a,b,c\n1,2,3\n")
	path := filepath.Join(dir, "report.csv")
	writeFile(t, path, body)
	res := serveFileDo(t, path, nil, nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("body = %q, want %q", got, body)
	}
	// Inline: no Content-Disposition.
	if cd := res.Header.Get("Content-Disposition"); cd != "" {
		t.Errorf("Content-Disposition = %q, want empty (inline)", cd)
	}
	// Content-Type is always set (extension or sniff); its value is
	// machine-dependent, so only assert non-empty.
	if res.Header.Get("Content-Type") == "" {
		t.Error("Content-Type empty, want set")
	}
}

func TestServeFileDownload(t *testing.T) {
	dir := t.TempDir()
	body := []byte("a,b,c\n1,2,3\n")
	path := filepath.Join(dir, "report.csv")
	writeFile(t, path, body)
	res := serveFileDo(t, path, []ServeOption{Download()}, nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	// Attachment with the file's base name.
	hdr := res.Header.Get("Content-Disposition")
	mediatype, params, err := mime.ParseMediaType(hdr)
	if err != nil {
		t.Fatalf("ParseMediaType(%q): %v", hdr, err)
	}
	if mediatype != "attachment" {
		t.Errorf("mediatype = %q, want attachment", mediatype)
	}
	if params["filename"] != "report.csv" {
		t.Errorf("filename = %q, want report.csv", params["filename"])
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("body = %q, want %q", got, body)
	}
}

func TestServeFileDownloadName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.csv")
	writeFile(t, path, []byte("x"))
	name := `re"port.csv` // exercises quote escaping
	res := serveFileDo(t, path, []ServeOption{DownloadName(name)}, nil)
	defer res.Body.Close()
	hdr := res.Header.Get("Content-Disposition")
	_, params, err := mime.ParseMediaType(hdr)
	if err != nil {
		t.Fatalf("ParseMediaType(%q): %v", hdr, err)
	}
	if params["filename"] != name {
		t.Errorf("filename = %q, want %q", params["filename"], name)
	}
}

func TestServeFileContentType(t *testing.T) {
	dir := t.TempDir()
	body := []byte("binary\x00data")
	path := filepath.Join(dir, "blob.bin")
	writeFile(t, path, body)
	res := serveFileDo(t, path, []ServeOption{ContentType("application/octet-stream")}, nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	// No disposition unless a download was requested.
	if cd := res.Header.Get("Content-Disposition"); cd != "" {
		t.Errorf("Content-Disposition = %q, want empty", cd)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("body = %q, want %q", got, body)
	}
}

func TestServeFileDownloadForced(t *testing.T) {
	// The "force download" combination: attachment + octet-stream.
	dir := t.TempDir()
	path := filepath.Join(dir, "report.csv")
	writeFile(t, path, []byte("x"))
	res := serveFileDo(t, path, []ServeOption{Download(), ContentType("application/octet-stream")}, nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	hdr := res.Header.Get("Content-Disposition")
	mediatype, _, err := mime.ParseMediaType(hdr)
	if err != nil {
		t.Fatalf("ParseMediaType(%q): %v", hdr, err)
	}
	if mediatype != "attachment" {
		t.Errorf("mediatype = %q, want attachment", mediatype)
	}
}

func TestServeFileRange(t *testing.T) {
	dir := t.TempDir()
	body := []byte("a,b,c\n1,2,3\n") // 12 bytes
	path := filepath.Join(dir, "report.csv")
	writeFile(t, path, body)
	res := serveFileDo(t, path, []ServeOption{Download()}, func(req *http.Request) {
		req.Header.Set("Range", "bytes=0-3")
	})
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", res.StatusCode)
	}
	if want := fmt.Sprintf("bytes 0-3/%d", len(body)); res.Header.Get("Content-Range") != want {
		t.Errorf("Content-Range = %q, want %q", res.Header.Get("Content-Range"), want)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if want := body[:4]; !bytes.Equal(got, want) {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestServeFileMissing(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.csv")
	res := serveFileDo(t, missing, nil, nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if bytes.Contains(got, []byte(dir)) || bytes.Contains(got, []byte("nope.csv")) {
		t.Errorf("404 body leaks path: %q", got)
	}
}

func TestServeFileNonRegular(t *testing.T) {
	dir := t.TempDir()
	res := serveFileDo(t, dir, nil, nil)
	defer res.Body.Close()
	// A directory is not a regular file: bare 404, no leak.
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if bytes.Contains(got, []byte(dir)) {
		t.Errorf("404 body leaks path: %q", got)
	}
}
