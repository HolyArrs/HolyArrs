package importer

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// planShow plans a show download's files. A release a person picked may hold
// more than the episodes it was picked from (a pack picked from one episode,
// a torrent that grew), so the other wanted episodes its files name join the
// download first and are imported with it.
func (im *Importer) planShow(ctx context.Context, d *domain.Download, t *ShowTarget, cands []Candidate, items []mediafiles.Item,
	slotOf map[int64]int64, slots map[int64]*showSlot, early, dryRun bool, by domain.Actor) ([]mediafiles.PlanStep, error) {
	t.videosComing, t.seen = videosComing(*d, cands, early), seenCands(*d)
	t.oneVideo = videoFiles(cands)+t.videosComing == 1
	if !early && !dryRun && d.PackFiles == nil && d.ReleaseID != nil && t.ReleaseName != "" {
		byHand, err := im.Store.HasEventFor(ctx, "release_chosen_by_hand", *d.ReleaseID)
		if err != nil {
			return nil, err
		}
		if byHand {
			if err := im.alsoWanted(ctx, d, t, cands, items, slotOf, slots, by); err != nil {
				return nil, err
			}
		}
	}
	return PlanEpisodes(cands, *t), nil
}

// alsoWanted adds to the download the Slots of its Version that are missing
// their episode, followed, and held by one of its files. A Slot with a file,
// one busy with another download and one the release was turned down for stay
// out, so nothing is ever replaced by this.
func (im *Importer) alsoWanted(ctx context.Context, d *domain.Download, t *ShowTarget, cands []Candidate, items []mediafiles.Item,
	slotOf map[int64]int64, slots map[int64]*showSlot, by domain.Actor) error {
	open, err := openSlots(ctx, im.Store.Read(), *d)
	if err != nil || len(open) == 0 {
		return err
	}
	probe := *t
	probe.Episodes = showEpisodes(items, slotOf, slots, false)
	for i := range probe.Episodes {
		if open[probe.Episodes[i].SlotID] {
			probe.Episodes[i].Wanted = true
		}
	}
	// The files must count episodes as the library does: one of the episodes
	// picked is found by its file's own numbers, not only as what the release
	// was grabbed as.
	sure := false
	var more []int64
	for _, st := range PlanEpisodes(cands, probe) {
		if st.Method != "hardlink" || slices.ContainsFunc(st.Why, func(w string) bool { return strings.Contains(w, "(grabbed as ") }) {
			continue
		}
		for _, id := range st.TargetSlotIDs {
			switch {
			case slots[id] != nil:
				sure = sure || slots[id].live
			case open[id]:
				more = append(more, id)
			}
		}
	}
	if !sure || len(more) == 0 {
		return nil
	}
	slices.Sort(more)
	var joined []int64
	all := slices.Clone(d.SlotIDs)
	if err := im.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range more {
			var free bool
			if err := tx.QueryRowContext(ctx, "SELECT state = 'wanted' AND file_id IS NULL AND active_download_id IS NULL FROM slots WHERE id = ?", id).Scan(&free); err != nil {
				return err
			}
			if !free {
				continue
			}
			for _, to := range []mediafiles.SlotState{mediafiles.SlotSearching, mediafiles.SlotChosen, mediafiles.SlotDownloading} {
				if err := mediafiles.MoveSlotTx(tx, id, to, "the download also holds this episode", by); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE slots SET chosen_release_id = ?, active_download_id = ? WHERE id = ?", *d.ReleaseID, d.ID, id); err != nil {
				return err
			}
			joined, all = append(joined, id), append(all, id)
		}
		if len(joined) == 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, "UPDATE downloads SET slot_ids = ? WHERE id = ?", jsonIDs(all), d.ID)
		return err
	}); err != nil || len(joined) == 0 {
		return err
	}
	d.SlotIDs = all
	now, _, _, err := readShowSlots(ctx, im.Store.Read(), *d)
	if err != nil {
		return err
	}
	for _, id := range joined {
		slots[id] = now[id]
		im.publish("slot", map[string]any{"id": id, "state": mediafiles.SlotDownloading})
	}
	t.Episodes = showEpisodes(items, slotOf, slots, false)
	return nil
}

// openSlots lists the Slots of the download's Version a release may still
// fill besides its own: an episode wanted, followed and without a file.
func openSlots(ctx context.Context, db *sql.DB, d domain.Download) (map[int64]bool, error) {
	if len(d.SlotIDs) == 0 {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id FROM slots first JOIN items fi ON fi.id = first.item_id
		JOIN slots s ON s.version_id = first.version_id JOIN items i ON i.id = s.item_id AND i.title_id = fi.title_id
		LEFT JOIN parts p ON p.id = i.part_id JOIN releases r ON r.id = ?
		WHERE first.id = ? AND i.kind = 'episode' AND i.dropped_at IS NULL
		AND s.state = 'wanted' AND s.file_id IS NULL AND s.active_download_id IS NULL
		AND COALESCE(s.keep_up_to_date, i.keep_up_to_date = 1 AND (p.id IS NULL OR p.keep_up_to_date = 1)) = 1
		AND CASE WHEN json_array_length(r.verdict, '$.turned_down_slot_ids') > 0
			THEN NOT EXISTS (SELECT 1 FROM json_each(r.verdict, '$.turned_down_slot_ids') x WHERE x.value = s.id)
			ELSE r.state != 'turned_down' END`, *d.ReleaseID, d.SlotIDs[0])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
