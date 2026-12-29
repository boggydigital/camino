// Package camino provides logical directory management and file-name
// sanitization.
//
// Directories are declared as typed Dir values, resolved once at startup
// against a root path with optional per-directory environment overrides
// (prefix CAMINO by default), and used everywhere instead of physical
// paths. This lets the same code run unchanged in Docker (volumes mapped
// to standard paths) and locally (debug directories).
//
// Sanitize converts arbitrary strings into safe single path components.
//
// ServeFile writes a file as an HTTP response with Range, 304, and
// HEAD support, never leaking error details or paths to clients.
package camino
