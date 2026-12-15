package files

import (
	"errors"
	"io"
	"io/fs"
	"os"
)

// systemCopy lets the system copy inside the kernel where it can. Tests swap it.
var systemCopy = func(dst, src *os.File) error {
	_, err := io.Copy(dst, src)
	return err
}

// CopyData copies the rest of src to dst. Some network shares (NFS 4.2)
// refuse the kernel's own copy with "permission denied" while reading and
// writing work, so a refused copy goes on through memory from where it
// stopped. A real refusal to read or write fails again there.
func CopyData(dst, src *os.File) error {
	err := systemCopy(dst, src)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	// The wrappers hide the files, so nothing takes the kernel's way again.
	_, err = io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, make([]byte, 1<<20))
	return err
}
