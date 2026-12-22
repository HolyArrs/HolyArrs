//go:build !linux

package subtitles

// installNew installs without replacing by hard link, which fails if the
// name exists. There is no check-then-rename fallback.
func installNew(tmp, full string) error { return linkInto(tmp, full) }
