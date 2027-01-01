package importer

import (
	"context"
	"database/sql"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// byHandAlso is what a by-hand import of a double episode carries besides the
// episode it was picked for. Empty for anything else.
type byHandAlso struct {
	show  ShowTarget // its spares are the other episodes
	items []mediafiles.Item
	slots []mediafiles.Slot // the Version's
}

// read gives the episodes a file picked for e is named by: e alone, or every
// one its name lists when e is among them. A pick the name does not say fills
// that episode alone. The others become spares, which take the file by the
// automatic import's rules, unless another file was picked for them.
func (a *byHandAlso) read(ctx context.Context, db *sql.DB, t ShowTarget, ti mediafiles.Title, ver mediafiles.Version, src string, size int64, e Episode, taken map[int64]bool) ([]Episode, error) {
	one := []Episode{e}
	if mediafiles.SeasonsDiffer(ctx, db, ti.ID) != 0 {
		return one, nil
	}
	items, err := database.Select[mediafiles.Item](ctx, db, "items", "title_id = ? AND kind = 'episode' AND dropped_at IS NULL", ti.ID)
	if err != nil {
		return nil, err
	}
	slots, err := database.Select[mediafiles.Slot](ctx, db, "slots", "version_id = ?", ver.ID)
	if err != nil {
		return nil, err
	}
	slotOf := map[int64]int64{}
	for _, s := range slots {
		slotOf[s.ItemID] = s.ID
	}
	t.Episodes = showEpisodes(items, slotOf, nil, false)
	refs, byItem := make([]mediafiles.EpisodeRef, len(t.Episodes)), map[int64]Episode{}
	for i, ep := range t.Episodes {
		refs[i], byItem[ep.Ref.ItemID] = ep.Ref, ep
	}
	lib := []mediafiles.TitleRef{{ID: ti.ID, Name: ti.Name, Aliases: OtherNames(ti), Year: t.Show.Year, Kind: "show"}}
	mediafiles.AddSeasonNames(ctx, db, lib)
	parse := func(name string) releasename.Result {
		return mediafiles.ParseForShow(name, releasename.Hints{Size: size}, lib[0], nil, t.Order, refs, mediafiles.NumberingUnsure)
	}
	named := filepath.Base(src)
	p := parse(named)
	// A hidden file name in a download of one video: the grab names it.
	if !p.IsShow() && t.oneVideo && t.ReleaseName != "" && !extraName(src) {
		named, p = t.ReleaseName, parse(t.ReleaseName)
	}
	if !p.IsShow() || mediafiles.IsPack(p) || !ListsEpisodes(named, p) {
		return one, nil
	}
	found, _, _ := mediafiles.MatchRun(p, t.Order, refs)
	var eps []Episode
	var others []int64
	picked := false
	for _, f := range found {
		ep := byItem[f.ItemID]
		eps = append(eps, ep)
		if ep.SlotID == e.SlotID {
			picked = true
		} else if ep.SlotID > 0 && !taken[ep.SlotID] {
			others = append(others, ep.SlotID)
		}
	}
	if !picked || t.orderClash(eps) != "" {
		return one, nil
	}
	t.spares = map[string][]int64{src: others}
	a.show, a.items, a.slots = t, items, slots
	return eps, nil
}

// taken says why the file cannot have its name: another episode's copy does.
func (a byHandAlso) taken(ctx context.Context, db *sql.DB, src, target string, versionID, slotID int64, old *mediafiles.File) (string, error) {
	var olds []mediafiles.File
	if old != nil {
		olds = []mediafiles.File{*old}
	}
	step := mediafiles.PlanStep{SourceFile: src, TargetSlotIDs: []int64{slotID}, TargetPath: target}
	if _, err := a.show.claimName(ctx, db, &step, versionID, olds, a.slots, map[int64]*showSlot{slotID: {}}, a.items); err != nil || step.Method != "refuse" {
		return "", err
	}
	return step.Why[0], nil
}

// shareTx puts the placed file on the spare Slots and gives them as they are
// now, to be told to open pages.
func (a byHandAlso) shareTx(ctx context.Context, tx *sql.Tx, spares []int64, ver mediafiles.Version, fileID int64, goodEnough bool, r ByHandResult) (map[int64]*showSlot, error) {
	slots := map[int64]*showSlot{}
	kept := func(ss *showSlot) bool { return mediafiles.SlotKept(ss.sl, ss.it.KeepUpToDate, ver.KeepUpToDate) }
	placed := mediafiles.PlaceResult{PlacedBy: r.PlacedBy, FellBack: r.FellBack}
	return slots, shareTx(ctx, tx, spares, a.items, slots, fileID, goodEnough, placed, nil, kept)
}
