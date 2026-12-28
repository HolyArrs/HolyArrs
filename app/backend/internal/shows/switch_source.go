package shows

import (
	"context"
	"database/sql"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// ListedEpisodes is a source's episode list as Items that are not stored,
// each with its place in the list (from 1) as id.
func ListedEpisodes(sh metadata.Show) []mediafiles.Item {
	var out []mediafiles.Item
	seen := map[[2]int]bool{}
	for i, e := range sh.Episodes {
		key := [2]int{e.Season, e.Number}
		if e.Number <= 0 || seen[key] {
			continue
		}
		seen[key] = true
		it := mediafiles.Item{Kind: "episode", Numbers: mediafiles.Numbers{Season: &e.Season, Episode: &e.Number}, AirDate: e.AirDate}
		it.ID = int64(i + 1)
		if e.AltSeason > 0 && e.AltEpisode > 0 {
			it.Numbers.AltSeason, it.Numbers.AltEpisode = &e.AltSeason, &e.AltEpisode
		}
		if e.Name != "" {
			it.Name = &e.Name
		}
		if e.AirDay != "" {
			it.AirDay = &e.AirDay
		}
		out = append(out, it)
	}
	return out
}

// switchPlan is what a change of details source does to a show's rows: two
// sources can number its episodes otherwise, so a row follows its episode, not
// its number.
type switchPlan struct {
	source string
	files  map[int64][]string  // the episodes (the new source's ids) each File holds
	rows   map[int64]string    // the episode each row is now
	parts  map[string][]string // an episode kept as one that is several there: its first id to the others
	keep   map[string]bool     // several kept apart that are one there: whether any was kept up to date
}

// planSwitchTx finds each stored episode in the new source's list and gives
// its row that source's id, which syncShowTx goes by. A row with no episode
// there is set aside and its Files wait in Leftovers. It gives nil when the
// list has no ids to go by.
func planSwitchTx(ctx context.Context, tx *sql.Tx, titleID int64, sh metadata.Show, s *Service, by domain.Actor) (*switchPlan, error) {
	listed := ListedEpisodes(sh)
	idOf, at := map[int64]string{}, map[string]int64{}
	for _, e := range listed {
		id := sh.Episodes[e.ID-1].ID
		if id == "" {
			return nil, nil
		}
		idOf[e.ID], at[id] = id, e.ID
	}
	if len(listed) == 0 {
		return nil, nil
	}
	items, err := database.Select[mediafiles.Item](ctx, tx, "items", "title_id = ? AND kind = 'episode' ORDER BY json_extract(numbers, '$.season'), json_extract(numbers, '$.episode')", titleID)
	if err != nil {
		return nil, err
	}
	known := map[int64]int64{}
	for _, it := range items {
		if n, ok := at[it.SourceIDs[sh.Source]]; ok {
			known[it.ID] = n
		}
	}
	pairs := library.PairEpisodes(items, listed, known)
	p := &switchPlan{source: sh.Source, files: map[int64][]string{}, rows: map[int64]string{}, parts: map[string][]string{}, keep: map[string]bool{}}
	owned := map[string]bool{}
	whole := map[int64][]string{} // what each row's File holds
	for i := range items {
		it := &items[i]
		var ids []string
		for _, n := range pairs[it.ID] {
			ids = append(ids, idOf[n])
		}
		was := it.SourceIDs[sh.Source]
		src := map[string]string{}
		for k, v := range it.SourceIDs {
			src[k] = v
		}
		delete(src, sh.Source)
		if len(ids) > 0 {
			p.keep[ids[0]] = p.keep[ids[0]] || it.KeepUpToDate
		}
		// The first of several parts that are one episode there is that
		// episode; a file of a later part alone is not.
		if len(ids) > 0 && !owned[ids[0]] {
			owned[ids[0]] = true
			whole[it.ID], p.rows[it.ID], src[sh.Source] = ids, ids[0], ids[0]
			p.parts[ids[0]] = ids[1:]
			if was == ids[0] {
				continue
			}
		} else if n := -int(it.ID); it.Numbers.Episode != nil {
			it.Numbers.Episode = &n // its number may be another episode's there
		}
		it.SourceIDs = src
		if err := database.Update(tx, "items", it, by); err != nil {
			return nil, err
		}
	}
	held, err := mediafiles.HeldEpisodes(ctx, tx, titleID)
	if err != nil {
		return nil, err
	}
	for file, rows := range held {
		var ids []string
		for _, r := range rows {
			ids = append(ids, whole[r]...)
		}
		if len(ids) == 0 {
			if err := mediafiles.UnlinkFileTx(ctx, tx, file, mediafiles.ReasonNumberedOtherwise, s.Clock(), by); err != nil {
				return nil, err
			}
			continue
		}
		p.files[file] = ids
	}
	return p, nil
}

// finishTx runs after the rows took the new source's list: an episode that is
// several there keeps its choices and its File on all of them.
func (p *switchPlan) finishTx(ctx context.Context, tx *sql.Tx, titleID int64, s *Service, by domain.Actor) error {
	if p == nil {
		return nil
	}
	items, err := database.Select[mediafiles.Item](ctx, tx, "items", "title_id = ? AND kind = 'episode' AND dropped_at IS NULL", titleID)
	if err != nil {
		return err
	}
	row := map[string]*mediafiles.Item{}
	for i := range items {
		row[items[i].SourceIDs[p.source]] = &items[i]
	}
	setKeep := func(it *mediafiles.Item, keep bool) error {
		if it == nil || it.KeepUpToDate == keep {
			return nil
		}
		it.KeepUpToDate = keep
		return database.Update(tx, "items", it, by)
	}
	for first, others := range p.parts {
		if err := setKeep(row[first], p.keep[first]); err != nil {
			return err
		}
		for _, o := range others {
			if row[first] == nil || row[o] == nil {
				continue
			}
			if err := setKeep(row[o], p.keep[first]); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE slots SET keep_up_to_date = (SELECT f.keep_up_to_date FROM slots f WHERE f.item_id = ? AND f.version_id = slots.version_id) WHERE item_id = ?`,
				row[first].ID, row[o].ID); err != nil {
				return err
			}
		}
	}
	held, err := mediafiles.HeldEpisodes(ctx, tx, titleID)
	if err != nil {
		return err
	}
	for file, ids := range p.files {
		var want []int64
		for _, id := range ids {
			if it := row[id]; it != nil && !slices.Contains(want, it.ID) {
				want = append(want, it.ID)
			}
		}
		now := held[file]
		slices.Sort(want)
		if len(want) == 0 || slices.Equal(want, now) {
			continue
		}
		var f mediafiles.File
		if err := database.Get(ctx, tx, "files", file, &f); err != nil {
			return err
		}
		var slots []int64
		var as mediafiles.Slot
		for _, id := range want {
			es, err := mediafiles.EpisodeSlotTx(ctx, tx, f.VersionID, id)
			if err != nil {
				return err
			}
			if es.Slot.FileID != nil && *es.Slot.FileID == file {
				as = es.Slot
			} else if es.Slot.FileID != nil || es.Slot.ActiveDownloadID != nil || es.Slot.State == mediafiles.SlotRemoved {
				continue
			}
			slots = append(slots, es.Slot.ID)
		}
		if as.ID == 0 {
			continue
		}
		why := ""
		if as.LastReason != nil {
			why = *as.LastReason
		}
		origin := f.Origin
		if err := mediafiles.LinkFileInPlaceTx(ctx, tx, file, slots, as.GoodEnough, as.State, why, library.HoldingSlots, s.Clock(), by); err != nil {
			return err
		}
		if err := mediafiles.SetFileOriginTx(ctx, tx, file, origin); err != nil {
			return err
		}
	}
	return nil
}
