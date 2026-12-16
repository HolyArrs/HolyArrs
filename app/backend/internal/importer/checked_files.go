package importer

import (
	"io/fs"
	"os"
)

// checkedFiles is how the files looked when the plugins were asked, by path.
type checkedFiles map[string]fs.FileInfo

// take notes each path; one that cannot be read is noted as missing.
func (c checkedFiles) take(paths ...[]string) {
	for _, list := range paths {
		for _, p := range list {
			fi, _ := os.Stat(p)
			if fi != nil {
				os.SameFile(fi, fi) // Windows reads the identity late: read it now
			}
			c[p] = fi
		}
	}
}

// same reports whether every file is still the one that was noted, unchanged
// since, and nothing in importing is new. It reads no contents: a large video
// would be read twice for every import.
func (c checkedFiles) same(importing []string) bool {
	for _, p := range importing {
		if _, ok := c[p]; !ok {
			return false
		}
	}
	for p, was := range c {
		is, _ := os.Stat(p)
		if (was == nil) != (is == nil) {
			return false
		}
		if was == nil || was.IsDir() {
			continue
		}
		if !os.SameFile(was, is) || was.Size() != is.Size() || !was.ModTime().Equal(is.ModTime()) || changeTime(was) != changeTime(is) {
			return false
		}
	}
	return true
}
