// Package backup creates and prunes timestamped tar.gz backups.
//
// The package depends only on the standard library and works with plain
// directory paths; callers pass in the paths from their own directory
// manager. Archive names follow the UTC layout "2006-01-02_15-04-05"
// with a ".tar.gz" suffix.
package backup
