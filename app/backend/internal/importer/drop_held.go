package importer

import (
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// GoneDir is where a held row's path moves once its file left the disk, so
// nothing counts or lists it as held again.
const GoneDir = HoldingDir + "-gone"

// DeletesAtOnce reports whether the owner chose to skip the holding folder.
func DeletesAtOnce(ctx context.Context, db database.Lister) bool {
	r, err := ReadFileRules(ctx, db)
	return err == nil && r.DeleteAtOnce
}

// heldFor is the holding path an upgrade's Event names: none when the old
// copy is deleted at once, as the old apps name none without a recycle bin.
func heldFor(ctx context.Context, s *database.Store, to string) string {
	if DeletesAtOnce(ctx, s.Read()) {
		return ""
	}
	return to
}

// heldSummary is the History line for the copy an import by hand set aside.
func heldSummary(ctx context.Context, s *database.Store, name string) string {
	if DeletesAtOnce(ctx, s.Read()) {
		return "Deleted " + name + " for good"
	}
	return "Moved " + name + " to the holding folder"
}

// DropHeld removes a File just moved to the holding folder, and the
// subtitles held with it, when the owner deletes at once. Call it only after
// the move is recorded. A File it cannot remove stays in Recently deleted.
func DropHeld(ctx context.Context, s *database.Store, fileID int64, subs []string, by domain.Actor) {
	if !DeletesAtOnce(ctx, s.Read()) {
		return
	}
	root, rel, err := mediafiles.UnprotectedHeld(ctx, s.Read(), fileID)
	if err != nil {
		return
	}
	held, ok := strings.CutPrefix(rel, HoldingDir+"/")
	day, _, deeper := strings.Cut(held, "/")
	if !ok || !deeper {
		return
	}
	stop := filepath.Join(root, HoldingDir, day)
	// A link goes as the link; the file it points at stays.
	remove := func(p string) bool {
		full := filepath.Join(root, filepath.FromSlash(p))
		if !strings.HasPrefix(p, HoldingDir+"/"+day+"/") || !filepath.IsLocal(filepath.FromSlash(p)) || !insideReal(stop, filepath.Dir(full)) {
			return false
		}
		if fi, err := os.Lstat(full); err != nil || fi.IsDir() {
			return false
		}
		if err := os.Remove(full); err != nil {
			log.Printf("importer: deleting %s for good: %v", p, err)
			return false
		}
		for d := filepath.Dir(full); under(filepath.Join(root, HoldingDir), d) && os.Remove(d) == nil; d = filepath.Dir(d) {
		}
		return true
	}
	if !remove(rel) {
		return
	}
	for _, sub := range subs {
		remove(sub)
	}
	gone := GoneDir + "/" + held + "~" + strconv.FormatInt(fileID, 10)
	if err := s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.MarkFileGoneTx(tx, fileID, gone, time.Now(), by) }); err != nil {
		log.Printf("importer: noting %s as deleted: %v", rel, err)
	}
}
