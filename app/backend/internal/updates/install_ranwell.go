package updates

import (
	"os"
	"path/filepath"
	"time"
)

// ranWellFile names the last version that started well, and when.
const ranWellFile = "ran-well.json"

type ranWell struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

func (r *Run) recordRanWell() {
	_ = r.f.write(ranWellFile, ranWell{Version: r.version, At: time.Now().UTC()})
}

// NeverRanWell says the newer version that changed the data never ran well on
// it, so the copy taken at copied holds everything: the launcher left that
// version on its own after the copy was taken, it never started well, and no
// version has started well since the copy.
func NeverRanWell(configDir string, copied time.Time) bool {
	f := folder(filepath.Join(configDir, AppFolder))
	s := f.status()
	if s.Left == "" || s.Chosen || s.RollbackAt == nil || s.RollbackAt.Before(copied) {
		return false
	}
	var w ranWell
	if f.read(ranWellFile, &w) {
		return w.Version != s.Left && !w.At.After(copied)
	}
	_, err := os.Stat(f.path(ranWellFile))
	return os.IsNotExist(err)
}

// hasCopyToAsk says a backup from the update since the database copy was made
// is there, so the older version can ask before it goes back to it.
func hasCopyToAsk(configDir string, f folder) bool {
	made, err := os.Stat(filepath.Join(f.path(dbCopyFolder), copyForFile))
	if err != nil {
		return false
	}
	for _, p := range []string{"*-pre-update-*.db", "holyarrs-backup-pre-update-*.zip"} {
		found, _ := filepath.Glob(filepath.Join(configDir, "backups", p))
		for _, x := range found {
			if fi, err := os.Stat(x); err == nil && !fi.ModTime().Before(made.ModTime()) {
				return true
			}
		}
	}
	return false
}
