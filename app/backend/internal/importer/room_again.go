package importer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// NoRoom says whether an import stopped because the Library disk was too full.
func NoRoom(reason string) bool {
	return strings.Contains(reason, ": not enough free space ")
}

// RoomAgain says whether the disk that was too full for a download now has the
// room its last try asked for. Half copies in that folder count as room: the
// next try removes them first. It also says yes when it cannot tell: the
// import checks the space itself.
func RoomAgain(ctx context.Context, s *database.Store, downloadID int64) bool {
	raw, err := s.LastDownloadEvent(ctx, downloadID, domain.EventFreeSpaceLow)
	if err != nil || raw == "" {
		return true
	}
	var last struct {
		Folder       string
		Need, Booked int64
	}
	rules, err := ReadFileRules(ctx, s.Read())
	if err != nil || rules.SkipFreeSpaceCheck || json.Unmarshal([]byte(raw), &last) != nil || last.Folder == "" {
		return true
	}
	free := freeSpaceOf(existingDir(last.Folder))
	return free < 0 || free+halfCopies(last.Folder) >= last.Need+last.Booked+int64(rules.MinFreeMB)*mib
}

func halfCopies(dir string) (n int64) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if _, live := activeParts.Load(filepath.Join(dir, e.Name())); live || !isPart(e) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			n += fi.Size()
		}
	}
	return n
}
