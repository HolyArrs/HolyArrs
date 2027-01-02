//go:build unix

package books

import (
	"path/filepath"
	"syscall"
	"testing"
)

// Opening a pipe would wait for a writer that never comes.
func TestPipeIsNotOpened(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.epub")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skipf("no pipes here: %v", err)
	}
	if _, err := ReadFile(p); whyOf(err) != Unsupported {
		t.Errorf("got %v", err)
	}
}
