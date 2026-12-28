package migrate

import (
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// keepEpisodesOff switches off here the episodes switched off in the old app,
// for the main copy and a merged 4K one, and says which were left on.
func (r *run) keepEpisodesOff(id int64, t *TitlePlan, fk *FourKPlan) string {
	if t.Kind != "show" {
		return ""
	}
	off, open := r.offHere(id, t.numbering, t.EpisodesOff)
	bySeason := map[int][]int{}
	for _, e := range off {
		bySeason[e.Season] = append(bySeason[e.Season], e.Episode)
	}
	for n, eps := range bySeason {
		_ = shows.New(r.m.Library).SkipEpisodes(r.ctx, id, n, eps, r.by) // a season the show does not have is fine
	}
	if fk != nil {
		off4K, more := r.offHere(id, fk.numbering, fk.EpisodesOff)
		open = max(open, more)
		_ = r.applyFourKShowKeep(id, fk, off4K)
	}
	if open == 0 {
		return ""
	}
	return fmt.Sprintf("; %d episodes switched off in the old app were not found here and are left on, as their numbers are other episodes here", open)
}

// offHere is the old app's switched-off episodes by their numbers here. The
// two may number a show otherwise, so each is found by its air day and name;
// with no episode list from the old app its numbers are taken as they are.
func (r *run) offHere(id int64, numbering []OldEpisode, off []sources.EpisodeNumber) (here []sources.EpisodeNumber, open int) {
	if len(off) == 0 || len(numbering) == 0 {
		return off, 0
	}
	eps, err := mediafiles.TitleEpisodes(r.ctx, r.m.Store.Read(), id)
	if err != nil {
		slog.Warn("import: switched-off episodes go by the old app's numbers", "title", id, "error", err)
		return off, 0
	}
	nums := make([][2]int, len(off))
	for i, e := range off {
		nums[i] = [2]int{e.Season, e.Episode}
	}
	found, open := library.OldNumbersHere(eps, numbering, nums)
	for _, n := range found {
		here = append(here, sources.EpisodeNumber{Season: n[0], Episode: n[1]})
	}
	return here, open
}

// applyFourKShowKeep sets per-Slot Keep up to date overrides on a merged show's
// 4K Version whenever the 4K app's season/episode choices differ from the main
// copy's. A season the 4K app does not list (newer than its data) is left to
// follow the main copy. When the 4K Version itself is off (or in a look-only
// folder), its Version flag already keeps all inherited Slots off. It is safe
// to run again. off are its switched-off episodes by their numbers here.
func (r *run) applyFourKShowKeep(titleID int64, fk *FourKPlan, off []sources.EpisodeNumber) error {
	if fk == nil || !fk.KeepUpToDate {
		return nil
	}
	vID := r.id("SELECT id FROM versions WHERE title_id = ? AND four_k = 1 AND is_main = 0 AND keep_up_to_date = 1 LIMIT 1", titleID)
	if vID == 0 {
		return nil
	}
	listed := make(map[int]bool, len(fk.SeasonsOff)+len(fk.seasonsOn))
	offSeason := make(map[int]bool, len(fk.SeasonsOff))
	for _, s := range fk.SeasonsOff {
		offSeason[s], listed[s] = true, true
	}
	for _, s := range fk.seasonsOn {
		listed[s] = true
	}
	offEp := make(map[sources.EpisodeNumber]bool, len(off))
	for _, ep := range off {
		offEp[ep] = true
	}
	return r.m.Store.Write(r.ctx, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT s.id, COALESCE(json_extract(i.numbers, '$.season'), 0), COALESCE(json_extract(i.numbers, '$.episode'), 0),
			(i.keep_up_to_date = 1 AND (p.id IS NULL OR p.keep_up_to_date = 1))
			FROM slots s
			JOIN items i ON i.id = s.item_id
			LEFT JOIN parts p ON p.id = i.part_id
			WHERE s.version_id = ?`, vID)
		if err != nil {
			return err
		}
		type slotUpdate struct {
			id   int64
			keep any
		}
		var updates []slotUpdate
		for rows.Next() {
			var sid int64
			var season, ep int
			var mainKept bool
			if err := rows.Scan(&sid, &season, &ep, &mainKept); err != nil {
				_ = rows.Close()
				return err
			}
			if !listed[season] {
				continue
			}
			want4K := !offSeason[season] && !offEp[sources.EpisodeNumber{Season: season, Episode: ep}]
			if want4K != mainKept {
				if want4K {
					updates = append(updates, slotUpdate{id: sid, keep: 1})
				} else {
					updates = append(updates, slotUpdate{id: sid, keep: 0})
				}
			}
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, u := range updates {
			if _, err := tx.Exec("UPDATE slots SET keep_up_to_date = ? WHERE id = ?", u.keep, u.id); err != nil {
				return err
			}
		}
		return nil
	})
}
