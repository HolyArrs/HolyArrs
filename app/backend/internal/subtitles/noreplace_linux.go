//go:build linux

package subtitles

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// installNew moves the finished temporary file to full in one step that
// fails if full exists. Where the filesystem cannot do that (some NAS and
// FUSE mounts) it hard-links instead, which also never replaces. Neither
// path falls back to a check followed by a rename, which could overwrite a
// file that appears in between: if both are impossible the upload fails.
func installNew(tmp, full string) error {
	err := unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, full, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return ErrSubtitleExists
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EOPNOTSUPP), errors.Is(err, unix.ENOTSUP):
		return linkInto(tmp, full)
	}
	return &os.LinkError{Op: "rename", Old: tmp, New: full, Err: err}
}
