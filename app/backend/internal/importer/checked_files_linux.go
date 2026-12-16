package importer

import (
	"io/fs"
	"syscall"
)

// changeTime is when the file or its details last changed. Unlike the
// modification time it cannot be set back.
func changeTime(fi fs.FileInfo) int64 {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return int64(st.Ctim.Sec)*1e9 + int64(st.Ctim.Nsec)
}
