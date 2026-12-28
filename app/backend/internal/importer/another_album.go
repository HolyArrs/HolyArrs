package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	// anotherAlbumWhy is why a download that holds a namesake is turned down.
	anotherAlbumWhy = "the files are another album with the same name"
	// otherLength is how far a file plays from its track before it speaks for
	// another recording; pressings of one album differ by a few seconds.
	otherLength = 15_000
	// fewestLengths is how many files with a known length it takes to judge by them.
	fewestLengths = 3
)

// anotherAlbum says why the files planned for one album are another album of
// the artist with the same name, or "" when they are not or nothing tells. A
// Release name can't always tell namesakes apart; the files can. It reads
// them only when the artist has such a namesake.
// lie is a reason the whole download was already found out for; it is kept.
func anotherAlbum(ctx context.Context, db *sql.DB, lie string, plan []mediafiles.PlanStep, slots map[int64]*showSlot, readTags bool) string {
	if lie != "" {
		return lie
	}
	var partID int64
	files := map[string]mediafiles.Item{}
	for _, st := range plan {
		if st.Method != "hardlink" || len(st.TargetSlotIDs) != 1 {
			continue
		}
		ss := slots[st.TargetSlotIDs[0]]
		if ss == nil || ss.it.Kind != "track" || ss.it.PartID == nil || partID != 0 && partID != *ss.it.PartID {
			return ""
		}
		partID = *ss.it.PartID
		files[st.SourceFile] = ss.it
	}
	if partID == 0 {
		return ""
	}
	ours, theirs, err := namesakeIDs(ctx, db, partID)
	if err != nil || theirs == nil {
		return ""
	}
	known, off, named, other := 0, 0, 0, 0
	for file, it := range files {
		var tg tags.Tags
		if readTags {
			tg, _ = tags.ReadFile(file)
		}
		switch id := strings.ToLower(tg.ReleaseGroupID); {
		case id != "" && id == ours:
			return ""
		case theirs[id]:
			other++
		}
		if it.Name != nil {
			if n := fold(*it.Name); n != "" && (strings.Contains(fold(filepath.Base(file)), n) || fold(tg.Title) == n) {
				named++
			}
		}
		if it.LengthMS == nil || *it.LengthMS <= 0 {
			continue
		}
		if ms := tags.LengthFile(file); ms > 0 {
			known++
			if ms-*it.LengthMS > otherLength || *it.LengthMS-ms > otherLength {
				off++
			}
		}
	}
	switch {
	case other*2 > len(files):
		return anotherAlbumWhy
	case known < fewestLengths:
		return ""
	case off == known, named == 0 && off*2 > known:
		return anotherAlbumWhy
	}
	return ""
}

// namesakeIDs reads the MusicBrainz id of an album and those of the artist's
// other albums with the same name; theirs is nil when there are none.
func namesakeIDs(ctx context.Context, db *sql.DB, partID int64) (ours string, theirs map[string]bool, err error) {
	var p mediafiles.Part
	if err := mediafiles.LoadPart(ctx, db, partID, &p); err != nil {
		return "", nil, err
	}
	parts, err := mediafiles.PartsOfTitle(ctx, db, p.TitleID)
	if err != nil {
		return "", nil, err
	}
	ours, want := strings.ToLower(p.SourceIDs["musicbrainz"]), releasename.CleanName(p.Name)
	for _, o := range parts {
		id := strings.ToLower(o.SourceIDs["musicbrainz"])
		// Another edition of this album kept as its own row has the same id.
		if o.ID == p.ID || o.Kind != "album" || id != "" && id == ours || !releasename.SameName(o.Name, want) {
			continue
		}
		if theirs == nil {
			theirs = map[string]bool{}
		}
		if id != "" {
			theirs[id] = true
		}
	}
	return ours, theirs, nil
}
