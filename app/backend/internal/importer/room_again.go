package importer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NoRoom says whether an import stopped because the Library disk was too full.
// The words of a plugin that holds a download are never read for that: such a
// download waits for a person.
func NoRoom(reason string) bool {
	return strings.Contains(reason, ": not enough free space ") && !strings.HasPrefix(reason, ReviewHeldPrefix)
}

// sameNoRoom keeps the line a Slot already waits on when it still has no room:
// only the free space in it would differ, and that is no news.
func sameNoRoom(was *string, now string) string {
	if was != nil && NoRoom(*was) && NoRoom(now) {
		return *was
	}
	return now
}

var diskIDOf = diskID

// unpackToo counts the files unpacked for this import onto the same disk: they
// take their room before each try, and give it back after one that was refused.
func (e *SpaceError) unpackToo(unpacked []Candidate) {
	if e == nil {
		return
	}
	for _, c := range unpacked {
		if a, b := diskIDOf(c.Path), diskIDOf(e.Dir); a == "" || b == "" || a == b {
			e.Rest += c.Size
		}
	}
}

// RoomAgain says whether the disk that was too full for a download now has the
// room its last try asked for. Half copies in that folder count as room: the
// next try removes them first. It also says yes when it cannot tell: the
// import checks the space itself.
func RoomAgain(ctx context.Context, s *database.Store, downloadID int64) bool {
	rules, err := ReadFileRules(ctx, s.Read())
	if err != nil {
		return true
	}
	raw, err := s.LastDownloadEvent(ctx, downloadID, domain.EventFreeSpaceLow)
	if err != nil || raw == "" {
		// With the check off only the copy itself says no, and notes nothing.
		return !rules.SkipFreeSpaceCheck
	}
	if rules.SkipFreeSpaceCheck {
		rules.MinFreeMB = MinFreeSpace / mib // what a copy still asks for
	}
	var last struct {
		Folder     string
		Need, Rest int64
	}
	if json.Unmarshal([]byte(raw), &last) != nil || last.Folder == "" || movedAway(ctx, s, downloadID, last.Folder) {
		return true
	}
	free := freeSpaceOf(existingDir(last.Folder))
	return free < 0 || free+halfCopies(last.Folder) >= last.Need+last.Rest+int64(rules.MinFreeMB)*mib
}

// movedAway says whether the download now goes to a Library folder that does
// not hold dir, the folder its last try found too full.
func movedAway(ctx context.Context, s *database.Store, downloadID int64, dir string) bool {
	db := s.Read()
	var d domain.Download
	var sl mediafiles.Slot
	var ver mediafiles.Version
	var lf mediafiles.LibraryFolder
	if database.Get(ctx, db, "downloads", downloadID, &d) != nil || len(d.SlotIDs) == 0 ||
		database.Get(ctx, db, "slots", d.SlotIDs[0], &sl) != nil || database.Get(ctx, db, "versions", sl.VersionID, &ver) != nil ||
		database.Get(ctx, db, "library_folders", ver.LibraryFolderID, &lf) != nil {
		return false
	}
	return filepath.Clean(lf.Path) != filepath.Clean(dir) && !under(lf.Path, dir)
}

// halfCopies is the size of the half copies in dir that nothing writes now.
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
