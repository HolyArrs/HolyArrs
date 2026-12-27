package updates

import (
	"log"
	"os"
	"path/filepath"
	"time"
)

// beganFile names the last version that began its background work, and when.
// From then on it may have changed files and the data, healthy or not.
const beganFile = "began.json"

type beganWork struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// Began records that this start is about to begin its background work. The
// image's own version is recorded too.
func (r *Run) Began() {
	if r == nil {
		return
	}
	if err := r.f.write(beganFile, beganWork{Version: r.version, At: time.Now().UTC()}); err != nil {
		log.Printf("updates: could not record that %s began its work: %v", r.version, err)
	}
}

// NeverBegan says the newer version that changed the data never began its work
// on it, so the copy taken at copied holds everything: the launcher left that
// version on its own after the copy was taken, and neither it nor any version
// since the copy got as far as its background work.
func NeverBegan(configDir string, copied time.Time) bool {
	f := folder(filepath.Join(configDir, AppFolder))
	s := f.status()
	if s.Left == "" || s.Chosen || s.RollbackAt == nil || s.RollbackAt.Before(copied) {
		return false
	}
	var b beganWork
	if f.read(beganFile, &b) {
		return b.Version != s.Left && !b.At.After(copied)
	}
	_, err := os.Stat(f.path(beganFile))
	return os.IsNotExist(err)
}

// mayHaveNewer says the version being left, or one since the database copy was
// made, began its work, and a backup from that update is there, so the older
// version can ask before it goes back.
func mayHaveNewer(configDir string, f folder, leaving string) bool {
	made, err := os.Stat(filepath.Join(f.path(dbCopyFolder), copyForFile))
	if err != nil {
		return false
	}
	var b beganWork
	if !f.read(beganFile, &b) || (b.Version != leaving && !b.At.After(made.ModTime())) {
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
