package library

import (
	"cmp"
	"context"
	"database/sql"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// OldEpisode is one episode as the old app lists it: its numbers there,
// the day it aired and its name, and its TheTVDB id when it keeps one.
type OldEpisode struct {
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	AirDate string `json:"air_date,omitempty"` // YYYY-MM-DD
	Title   string `json:"title,omitempty"`
	TVDBID  int64  `json:"tvdb_id,omitempty"`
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
// (the show was here already) waiting files take empty episodes, and only a
// file nothing touched since it was adopted is corrected. It returns how many
// files were placed, and how many were let go and still wait.
func (s *Service) PlaceByOldEpisodes(ctx context.Context, titleID, libraryFolderID int64, folder string, old map[string][]OldEpisode, fresh bool, by domain.Actor) (placed, freed int, err error) {
	if len(old) == 0 {
		return 0, 0, nil
	}
	files, err := mediafiles.ShowFolderMainFiles(ctx, s.Store.Read(), titleID, libraryFolderID, folder)
	if err != nil {
		return 0, 0, err
	}
	eps, err := mediafiles.TitleEpisodes(ctx, s.Store.Read(), titleID)
	if err != nil {
		return 0, 0, err
	}
	held, err := mediafiles.HeldEpisodes(ctx, s.Store.Read(), titleID)
	if err != nil {
		return 0, 0, err
	}
	want, free := planOldEpisodes(files, old, eps, held, fresh)
	if len(free) > 0 || fresh && len(want) > 0 {
		if err := s.letGo(ctx, files, held, free, by); err != nil {
			return 0, 0, err
		}
	}
	if len(want) == 0 {
		return 0, len(free), nil
	}
	out, err := s.matchLeftovers(ctx, titleID, want, false, by, false)
	for _, o := range out {
		if o.Linked {
			placed++
		}
	}
	// A file let go to move whose move was refused still counts as let go.
	for _, id := range free {
		if !slices.ContainsFunc(out, func(o MatchOutcome) bool { return o.FileID == id && o.Linked }) {
			freed++
		}
	}
	return placed, freed, err
}

// letGo frees the files in free, and marks them and every waiting file of
// the show as numbered another way: the old app's list showed the numbers in
// their names are not this show's, so no rescan links one by its number.
func (s *Service) letGo(ctx context.Context, files []mediafiles.File, held map[int64][]int64, free []int64, by domain.Actor) error {
	unlock := s.Store.LockFiles()
	defer unlock()
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range free {
			if err := mediafiles.UnlinkFileTx(ctx, tx, id, mediafiles.ReasonNumberedOtherwise, s.now(), by); err != nil {
				return err
			}
		}
		for _, f := range files {
			// A file already waiting for the seasons keeps that reason, which
			// no rescan links either.
			if len(held[f.ID]) == 0 && !f.LeftoverDismissed && !personLetGo(f) && (f.LeftoverReason == nil || *f.LeftoverReason != "seasons_differ") {
				if err := mediafiles.SetLeftoverReason(ctx, tx, f.ID, mediafiles.ReasonNumberedOtherwise); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// planOldEpisodes says which files to place where (want) and which attached
// files to let go first (free).
func planOldEpisodes(files []mediafiles.File, old map[string][]OldEpisode, eps []mediafiles.Item, held map[int64][]int64, fresh bool) (want []LeftoverMatch, free []int64) {
	names := map[string]int{} // how many old episodes carry each name
	for _, list := range old {
		for _, o := range list {
			names[episodeKey(o.Title)]++
		}
	}
	byID := make(map[int64]mediafiles.Item, len(eps))
	for _, e := range eps {
		byID[e.ID] = e
	}
	named := indexEpisodes(eps)
	found := map[int64][]int64{}
	claims := map[int64]int{} // how many files the old list puts on each episode
	for _, f := range files {
		if ids := sameEpisodes(old[path.Base(f.RelativePath)], named, names); ids != nil {
			found[f.ID] = ids
			for _, id := range ids {
				claims[id]++
			}
		}
	}
	// Names and days compare only when most files with an old list find
	// their episode by them; else (dates a day off on a daily show, names
	// written otherwise) no name proves a file is on another episode.
	withOld := 0
	for _, f := range files {
		if len(old[path.Base(f.RelativePath)]) > 0 {
			withOld++
		}
	}
	comparable := len(found)*2 > withOld
	// Two files that claim one episode are halves of it when the old app
	// lists each as a part of its own ("(1)", "(2)"): the first half takes
	// the episode here, which holds one file, and the rest wait.
	byFile := make(map[int64]mediafiles.File, len(files))
	claimedBy := map[int64][]int64{}
	for _, f := range files {
		byFile[f.ID] = f
		for _, e := range found[f.ID] {
			claimedBy[e] = append(claimedBy[e], f.ID)
		}
	}
	for item, ids := range claimedBy {
		ids = slices.DeleteFunc(ids, func(id int64) bool { return found[id] == nil })
		if len(ids) < 2 {
			continue
		}
		if first, ok := firstPart(ids, byFile, old); ok {
			for _, id := range ids {
				if id != first {
					delete(found, id)
				}
			}
			claims[item] = 1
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
			if ids == nil || f.LeftoverDismissed || personLetGo(f) {
				continue
			}
			want = append(want, LeftoverMatch{FileID: f.ID, EpisodeIDs: ids})
			continue
		}
		if !fresh && !untouched(f) {
			continue
		}
		switch {
		case ids != nil:
			if !sameIDs(ids, now) {
				free = append(free, f.ID)
				want = append(want, LeftoverMatch{FileID: f.ID, EpisodeIDs: ids})
			}
		case slices.ContainsFunc(now, func(e int64) bool { return taken[e] }),
			comparable && slices.ContainsFunc(now, func(e int64) bool { return anotherEpisode(byID[e], old[path.Base(f.RelativePath)], eps) }):
			free = append(free, f.ID)
		}
	}
	return want, free
}

// firstPart is the file that holds the first part of an episode, among files
// that each hold only parts of it: every old episode of each is marked as a
// part. It says no when a file holds a whole episode or two files start at
// the same part, as two files of one name are no halves.
func firstPart(ids []int64, byFile map[int64]mediafiles.File, old map[string][]OldEpisode) (int64, bool) {
	type part struct {
		id             int64
		season, number int
	}
	var parts []part
	for _, id := range ids {
		list := old[path.Base(byFile[id].RelativePath)]
		if len(list) == 0 {
			return 0, false
		}
		p := part{id: id, season: list[0].Season, number: list[0].Number}
		for _, o := range list {
			if o.Number <= 0 || WithoutPartMark(o.Title) == strings.TrimSpace(o.Title) {
				return 0, false
			}
			if o.Season < p.season || o.Season == p.season && o.Number < p.number {
				p.season, p.number = o.Season, o.Number
			}
		}
		parts = append(parts, p)
	}
	slices.SortFunc(parts, func(a, b part) int {
		return cmp.Or(cmp.Compare(a.season, b.season), cmp.Compare(a.number, b.number))
	})
	if parts[0].season == parts[1].season && parts[0].number == parts[1].number {
		return 0, false
	}
	return parts[0].id, true
}

// untouched says the file still sits where adopting put it: no hand match,
// rescan or import has written it since.
func untouched(f mediafiles.File) bool {
	d := f.UpdatedAt.Sub(f.CreatedAt)
	return f.Origin == "adopted" && d < 2*time.Second && d > -2*time.Second
}

// personLetGo says a person took the file off its episode by hand.
func personLetGo(f mediafiles.File) bool {
	return f.LeftoverReason != nil && (*f.LeftoverReason == "replaced_by_hand" || *f.LeftoverReason == "unmatched")
}

func sameIDs(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// anotherEpisode says e is none of the old episodes a file holds: its name
// is none of theirs, it aired on another day than each, and that day is
// either more than one away or another episode here aired on the old one's
// (a daily show one off). With a name or a day missing it cannot be said.
func anotherEpisode(e mediafiles.Item, old []OldEpisode, eps []mediafiles.Item) bool {
	if len(old) == 0 || e.Name == nil {
		return false
	}
	name, day := episodeKey(*e.Name), airDay(e)
	for _, o := range old {
		n := episodeKey(o.Title)
		if n == "" || name == "" || day == "" || o.AirDate == "" || n == name || o.AirDate == day {
			return false
		}
		if daysApart(o.AirDate, day) <= 1 && !slices.ContainsFunc(eps, func(x mediafiles.Item) bool { return airDay(x) == o.AirDate }) {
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
// none for certain. Old episodes that are one episode here (a double-length
// file the old app lists as two) are that one episode.
func sameEpisodes(old []OldEpisode, eps episodeIndex, names map[string]int) []int64 {
	var ids []int64
	for _, o := range old {
		id := sameEpisode(o, eps, names)
		if id == 0 {
			return nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// episodeIndex is the episodes here under each plain name and under each
// season and number.
type episodeIndex struct {
	name   map[string][]mediafiles.Item
	number map[[2]int]mediafiles.Item
	day    map[string]int // episodes that aired each day
}

func indexEpisodes(eps []mediafiles.Item) episodeIndex {
	out := episodeIndex{name: make(map[string][]mediafiles.Item, len(eps)), number: make(map[[2]int]mediafiles.Item, len(eps)), day: map[string]int{}}
	for _, e := range eps {
		if e.Name != nil {
			n := episodeKey(*e.Name)
			out.name[n] = append(out.name[n], e)
		}
		if e.Numbers.Season != nil && e.Numbers.Episode != nil {
			out.number[[2]int{*e.Numbers.Season, *e.Numbers.Episode}] = e
		}
		if d := airDay(e); d != "" {
			out.day[d]++
		}
	}
	return out
}

// reCountingName is a name that only counts, so it repeats between seasons.
var reCountingName = regexp.MustCompile(`^(episode|part|chapter|day|show|week)?\d*$|^(tba|tbd)$`)

// sameEpisode is the one episode here with o's name (case, spaces and
// punctuation set aside) that aired the same day. Sources can date one
// episode a day apart: then a name that is more than a count, and only one
// episode's both here and in the old list, still tells it. When no episode
// here has the name at all and the source here only counts its episodes
// ("Episode 18"), the episode with the old one's own season and number is it
// if it aired the same day, or a day apart when nothing here aired on the
// old day (a show dated a day off by time zone, not a daily show numbered
// one off). 0 means unknown.
func sameEpisode(o OldEpisode, eps episodeIndex, names map[string]int) int64 {
	name := episodeKey(o.Title)
	if o.AirDate == "" || name == "" {
		return 0
	}
	named := eps.name[name]
	var day []mediafiles.Item
	for _, e := range named {
		if airDay(e) == o.AirDate {
			day = append(day, e)
		}
	}
	switch {
	case len(day) == 1:
		return day[0].ID
	case len(day) == 0 && len(named) == 1 && names[name] == 1 && !reCountingName.MatchString(name) && daysApart(airDay(named[0]), o.AirDate) <= 1:
		return named[0].ID
	case len(named) == 0 && o.Season > 0 && o.Number > 0:
		e, ok := eps.number[[2]int{o.Season, o.Number}]
		if !ok || e.Name == nil || !reCountingName.MatchString(plainName(*e.Name)) {
			return 0
		}
		if d := airDay(e); d == o.AirDate || daysApart(d, o.AirDate) == 1 && eps.day[o.AirDate] == 0 {
			return e.ID
		}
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

// rePartMark is the "(Part 1)", "Part Two" or "(2)" a source adds to the name
// of one half of an episode another source keeps whole.
var rePartMark = regexp.MustCompile(`(?i)[\s:,\-\x{2013}]*(?:\((?:(?:part|pt\.?)\s*)?\d+\)|(?:part|pt\.?)\s*(?:\d+|one|two|three|four|five))\s*$`)

// WithoutPartMark is the name with a trailing part mark cut off.
func WithoutPartMark(n string) string { return rePartMark.ReplaceAllString(strings.TrimSpace(n), "") }

// episodeKey is the name two sources are compared by: plainName, a part mark
// aside (the whole name when the mark is all there is).
func episodeKey(n string) string {
	if p := plainName(WithoutPartMark(n)); p != "" {
		return p
	}
	return plainName(n)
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
