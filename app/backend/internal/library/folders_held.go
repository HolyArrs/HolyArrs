package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// freeLabel says whether label is free among the folders of kind (skipping
// the folder with id skip). With number, a taken label gets " 2", " 3" and so on.
func freeLabel(all []mediafiles.LibraryFolder, kind, label string, skip int64, number bool) (string, bool) {
	taken := func(l string) bool {
		for _, o := range all {
			if o.ID != skip && o.Kind == kind && strings.EqualFold(o.Label, l) {
				return true
			}
		}
		return false
	}
	if !taken(label) {
		return label, true
	}
	if !number {
		return "", false
	}
	for n := 2; n < 1000; n++ {
		if l := fmt.Sprintf("%s %d", label, n); !taken(l) {
			return l, true
		}
	}
	return label, true
}

// anyHeldOnDisk reports whether any of the held relative paths still exists on
// disk as a regular file or symlink under root. Running this outside the SQLite
// write lock keeps slow filesystem stats from blocking writers.
func anyHeldOnDisk(root string, held []string) bool {
	if root == "" || len(held) == 0 {
		return false
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, rel := range held {
		p := filepath.FromSlash(rel)
		if !filepath.IsLocal(p) {
			continue
		}
		if st, err := r.Lstat(p); err == nil && (st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0) {
			return true
		}
	}
	return false
}
