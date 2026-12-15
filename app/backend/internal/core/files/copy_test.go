package files

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCopyData(t *testing.T) {
	want := bytes.Repeat([]byte("holyarrs"), 1<<18)
	refused := func(err error) error {
		return &fs.PathError{Op: "write", Path: "dst", Err: os.NewSyscallError("copy_file_range", err)}
	}
	for name, c := range map[string]struct {
		before int
		err    error
		fails  bool
	}{
		"the system copy works":           {before: len(want)},
		"refused before the first byte":   {err: refused(syscall.EACCES)},
		"refused part way":                {before: 100_000, err: refused(syscall.EACCES)},
		"a failure that is not a refusal": {before: 10, err: refused(syscall.ENOSPC), fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			from := filepath.Join(dir, "from")
			if err := os.WriteFile(from, want, 0o600); err != nil {
				t.Fatal(err)
			}
			src, err := os.Open(from)
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			dst, err := os.Create(filepath.Join(dir, "to"))
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			old := systemCopy
			defer func() { systemCopy = old }()
			systemCopy = func(dst, src *os.File) error {
				if _, err := io.CopyN(dst, src, int64(c.before)); err != nil {
					t.Fatal(err)
				}
				return c.err
			}
			err = CopyData(dst, src)
			if c.fails {
				if err == nil {
					t.Fatal("no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(dst.Name())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("copied %d bytes, want %d", len(got), len(want))
			}
		})
	}
}
