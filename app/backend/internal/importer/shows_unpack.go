package importer

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

type showUnpackState struct {
	d         *domain.Download
	dr        *domain.Downloader
	slots     *map[int64]*showSlot
	ver       *mediafiles.Version
	ti        *mediafiles.Title
	lf        *mediafiles.LibraryFolder
	items     *[]mediafiles.Item
	verSlots  *[]mediafiles.Slot
	slotOf    *map[int64]int64
	t         *ShowTarget
	itemWhere string
	args      []any
	root      string
	cands     []Candidate
	rules     FileRules
	prior     []mediafiles.Import
	early     bool
	dryRun    bool
}

// unpackShowRars releases the global file lock while unpacking RAR archives
// when no prior run or holding-folder copy could be orphaned, then re-acquires
// the lock and re-verifies every mutable row before planning continues.
func (im *Importer) unpackShowRars(ctx context.Context, unlock *func(), st showUnpackState) ([]Candidate, func(), string, error) {
	db := im.Store.Read()
	nothingAside := len(st.prior) == 0 && !copyAside(ctx, db, st.ti.ID)
	if nothingAside && unlock != nil {
		(*unlock)()
		*unlock = func() {}
	}
	unpacked, cleanup, unpackWhy := unpackRars(ctx, st.d.ID, st.root, st.cands, st.rules, st.dryRun, st.t.names()...)
	if nothingAside && unlock != nil {
		*unlock = im.Store.LockFiles()
	}
	if err := ctx.Err(); err != nil {
		return nil, cleanup, "", err
	}
	if !nothingAside || st.dryRun {
		return unpacked, cleanup, unpackWhy, nil
	}
	var d2 domain.Download
	if database.Get(ctx, db, "downloads", st.d.ID, &d2) != nil || d2.SavePath != st.d.SavePath {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	validState := d2.State == "finished" || d2.State == "seeding" || (st.early && (d2.State == "downloading" || d2.State == "stalled"))
	if !validState {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	var v2 mediafiles.Version
	var lf2 mediafiles.LibraryFolder
	if database.Get(ctx, db, "versions", st.ver.ID, &v2) != nil ||
		database.Get(ctx, db, "library_folders", v2.LibraryFolderID, &lf2) != nil ||
		lf2.ID != st.lf.ID || lf2.Path != st.lf.Path || lf2.LookOnly || v2.FolderName != st.ver.FolderName {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	var ti2 mediafiles.Title
	if database.Get(ctx, db, "titles", st.ti.ID, &ti2) != nil || ti2.State == "removed" {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	slots2, _, _, err := readShowSlots(ctx, db, d2)
	if err != nil {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	for id, old := range *st.slots {
		if !old.live {
			continue
		}
		cur := slots2[id]
		if cur == nil || cur.sl.State != old.sl.State ||
			(cur.sl.ActiveDownloadID == nil) != (old.sl.ActiveDownloadID == nil) ||
			(cur.sl.ActiveDownloadID != nil && *cur.sl.ActiveDownloadID != d2.ID) {
			return nil, cleanup, "", errChangedDuringUnpack
		}
	}
	if st.early && d2.State != "finished" && d2.State != "seeding" && !earlyPack(ctx, db, d2, *st.dr) {
		return nil, cleanup, "", errChangedDuringUnpack
	}
	items2, err := database.Select[mediafiles.Item](ctx, db, "items", st.itemWhere, st.args...)
	if err != nil {
		return nil, cleanup, "", err
	}
	verSlots2, err := database.Select[mediafiles.Slot](ctx, db, "slots", "version_id = ?", v2.ID)
	if err != nil {
		return nil, cleanup, "", err
	}
	slotOf2 := make(map[int64]int64, len(verSlots2))
	for _, s := range verSlots2 {
		slotOf2[s.ItemID] = s.ID
	}
	// Preserve any non-live marks determined before unpacking.
	for id, old := range *st.slots {
		if !old.live {
			if cur := slots2[id]; cur != nil {
				cur.live = false
			}
		}
	}
	*st.d = d2
	*st.ver = v2
	*st.lf = lf2
	*st.ti = ti2
	*st.slots = slots2
	*st.items = items2
	*st.verSlots = verSlots2
	*st.slotOf = slotOf2
	st.t.Episodes = showEpisodes(items2, slotOf2, slots2, st.dryRun)
	return unpacked, cleanup, unpackWhy, nil
}
