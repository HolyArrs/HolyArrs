package library

import (
	"context"
	"database/sql"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// OldEpisode is one episode as the old app lists it: its numbers there,
// the day it aired and its name.
type OldEpisode struct {
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	AirDate string `json:"air_date,omitempty"` // YYYY-MM-DD
	Title   string `json:"title,omitempty"`
}

// PlaceByOldEpisodes ties a show's files to the episodes the old app says
// they hold, read at import (by file base name). Two details sources can
// number one episode differently, so an old episode is one here only by its
// air day and name (see sameEpisode). Only the files of the show folder
// (libraryFolderID and folder) are touched.
//
// On a fresh import the old app's list wins over the numbers in a file
// name: a file it puts elsewhere moves, a file whose episode is another one
// (other name, other day) is let go, and so is a file in the way. Otherwise
// (the show was here already) only waiting files take empty episodes. It
// returns how many files were placed.
func (s *Service) PlaceByOldEpisodes(ctx context.Context, titleID, libraryFolderID int64, folder string, old map[string][]OldEpisode, fresh bool, by domain.Actor) (int, error) {
	if len(old) == 0 {
		return 0, nil
	}
	files, err := database.Select[mediafiles.File](ctx, s.Store.Read(), "files", `state = 'present' AND role = 'main'
		AND version_id IN (SELECT id FROM versions WHERE title_id = ? AND library_folder_id = ? AND folder_name = ?)
		ORDER BY relative_path`, titleID, libraryFolderID, folder)
	if err != nil {
		return 0, err
	}
	eps, err := database.Select[mediafiles.Item](ctx, s.Store.Read(), "items", "title_id = ? AND kind = 'episode' AND dropped_at IS NULL", titleID)
	if err != nil {
		return 0, err
	}
	held, err := s.heldEpisodes(ctx, titleID)
	if err != nil {
		return 0, err
	}
	want, free := planOldEpisodes(files, old, eps, held, fresh)
	if len(free) > 0 {
		unlock := s.Store.LockFiles()
		err = s.Store.Write(ctx, func(tx *sql.Tx) error {
			for _, id := range free {
				if err := mediafiles.UnlinkFileTx(ctx, tx, id, "name_disagrees", s.now(), by); err != nil {
					return err
				}
			}
			return nil
		})
		unlock()
		if err != nil {
			return 0, err
		}
	}
	if len(want) == 0 {
		return 0, nil
	}
	out, err := s.matchLeftovers(ctx, titleID, want, false, by, false)
	n := 0
	for _, o := range out {
		if o.Linked {
			n++
		}
	}
	return n, err
}

// heldEpisodes is the episodes each file of the title fills now.
func (s *Service) heldEpisodes(ctx context.Context, titleID int64) (map[int64][]int64, error) {
	rows, err := s.Store.Read().QueryContext(ctx, `SELECT s.file_id, s.item_id FROM slots s JOIN items i ON i.id = s.item_id
		WHERE i.title_id = ? AND s.file_id IS NOT NULL ORDER BY s.item_id`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var f, e int64
		if err := rows.Scan(&f, &e); err != nil {
			return nil, err
		}
		out[f] = append(out[f], e)
	}
	return out, rows.Err()
}

// planOldEpisodes says which files to place where (want) and which attached
// files to let go first (free).
func planOldEpisodes(files []mediafiles.File, old map[string][]OldEpisode, eps []mediafiles.Item, held map[int64][]int64, fresh bool) (want []LeftoverMatch, free []int64) {
	names := map[string]int{} // how many old episodes carry each name
	for _, list := range old {
		for _, o := range list {
			names[plainName(o.Title)]++
		}
	}
	byID := make(map[int64]mediafiles.Item, len(eps))
	for _, e := range eps {
		byID[e.ID] = e
	}
	found := map[int64][]int64{}
	claims := map[int64]int{} // how many files the old list puts on each episode
	for _, f := range files {
		if ids := sameEpisodes(old[path.Base(f.RelativePath)], eps, names); ids != nil {
			found[f.ID] = ids
			for _, id := range ids {
				claims[id]++
			}
		}
	}
	taken := map[int64]bool{}
	for id, ids := range found {
		if slices.ContainsFunc(ids, func(e int64) bool { return claims[e] > 1 }) {
			delete(found, id)
			continue
		}
		for _, e := range ids {
			taken[e] = true
		}
	}
	for _, f := range files {
		now, ids := held[f.ID], found[f.ID]
		if len(now) == 0 {
			if ids == nil || f.LeftoverDismissed || f.LeftoverReason != nil && *f.LeftoverReason == "replaced_by_hand" {
				continue
			}
			want = append(want, LeftoverMatch{FileID: f.ID, EpisodeIDs: ids})
			continue
		}
		if !fresh {
			continue
		}
		switch {
		case ids != nil:
			if !sameIDs(ids, now) {
				free = append(free, f.ID)
				want = append(want, LeftoverMatch{FileID: f.ID, EpisodeIDs: ids})
			}
		case slices.ContainsFunc(now, func(e int64) bool { return taken[e] }),
			slices.ContainsFunc(now, func(e int64) bool { return anotherEpisode(byID[e], old[path.Base(f.RelativePath)]) }):
			free = append(free, f.ID)
		}
	}
	return want, free
}

func sameIDs(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// anotherEpisode says e is none of the old episodes a file holds: its name
// is none of theirs and its day is more than one away from each. With a name
// or a day missing it cannot be said.
func anotherEpisode(e mediafiles.Item, old []OldEpisode) bool {
	if len(old) == 0 || e.Name == nil {
		return false
	}
	name, day := plainName(*e.Name), airDay(e)
	for _, o := range old {
		n := plainName(o.Title)
		if n == "" || name == "" || day == "" || o.AirDate == "" || n == name || daysApart(o.AirDate, day) <= 1 {
			return false
		}
	}
	return true
}

// daysApart is the days between two YYYY-MM-DD days; a large number when
// either cannot be read.
func daysApart(a, b string) int {
	x, errX := time.Parse(time.DateOnly, a)
	y, errY := time.Parse(time.DateOnly, b)
	if errX != nil || errY != nil {
		return 1 << 20
	}
	return int(math.Abs(x.Sub(y).Hours() / 24))
}

// sameEpisodes is the episode here for each old one, or nil when any has
// none for certain.
func sameEpisodes(old []OldEpisode, eps []mediafiles.Item, names map[string]int) []int64 {
	var ids []int64
	for _, o := range old {
		id := sameEpisode(o, eps, names)
		if id == 0 || slices.Contains(ids, id) {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

// reCountingName is a name that only counts, so it repeats between seasons.
var reCountingName = regexp.MustCompile(`^(episode|part|chapter|day|show|week)?\d*$|^(tba|tbd)$`)

// sameEpisode is the one episode here with o's name (case, spaces and
// punctuation set aside) that aired the same day. Sources can date one
// episode a day apart: then a name that is more than a count, and only one
// episode's both here and in the old list, still tells it. 0 means unknown.
func sameEpisode(o OldEpisode, eps []mediafiles.Item, names map[string]int) int64 {
	name := plainName(o.Title)
	if o.AirDate == "" || name == "" {
		return 0
	}
	var day, named []mediafiles.Item
	for _, e := range eps {
		if e.Name != nil && plainName(*e.Name) == name {
			named = append(named, e)
			if airDay(e) == o.AirDate {
				day = append(day, e)
			}
		}
	}
	switch {
	case len(day) == 1:
		return day[0].ID
	case len(day) == 0 && len(named) == 1 && names[name] == 1 && !reCountingName.MatchString(name) && daysApart(airDay(named[0]), o.AirDate) <= 1:
		return named[0].ID
	}
	return 0
}

// airDay is the day an episode aired (YYYY-MM-DD), "" when not known.
func airDay(e mediafiles.Item) string {
	if e.AirDay != nil && *e.AirDay != "" {
		return *e.AirDay
	}
	if e.AirDate != nil {
		return e.AirDate.Format("2006-01-02")
	}
	return ""
}

// plainName is a name with only its letters and digits, in lower case.
func plainName(n string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(n) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
