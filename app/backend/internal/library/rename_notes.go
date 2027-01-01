package library

import (
	"os"
	"path/filepath"
)

// existingMovedNotes returns the noted file IDs whose moved paths exist under
// root. Checking with os.OpenRoot outside the SQLite write transaction keeps
// disk stats out of the DB write lock and rejects escaping relative paths.
func existingMovedNotes(root, oldRel, newRel string, notes map[int64]string) map[int64]string {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer r.Close()
	moved := map[int64]string{}
	for id, p := range notes {
		if len(p) < len(oldRel) {
			continue
		}
		np := newRel + p[len(oldRel):]
		local := filepath.FromSlash(np)
		if !filepath.IsLocal(local) {
			continue
		}
		if _, err := r.Lstat(local); err == nil {
			moved[id] = np
		}
	}
	return moved
}
