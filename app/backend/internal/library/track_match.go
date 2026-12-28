package library

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// trackMatch is which row becomes which of a Pressing's tracks.
type trackMatch struct {
	items   []mediafiles.Item
	tracks  []domain.PressingTrack
	match   []*mediafiles.Item // by track; nil is a new row
	claimed map[int64]bool     // the rows matched, by id
}

// newTrackMatch matches rows by track id, then by recording id.
func newTrackMatch(items []mediafiles.Item, tracks []domain.PressingTrack) *trackMatch {
	m := &trackMatch{items, tracks, make([]*mediafiles.Item, len(tracks)), map[int64]bool{}}
	m.find(func(it mediafiles.Item, tr domain.PressingTrack) bool {
		return tr.ID != "" && it.SourceIDs["musicbrainz"] == tr.ID
	})
	m.find(func(it mediafiles.Item, tr domain.PressingTrack) bool {
		return tr.RecordingID != "" && it.RecordingID != nil && *it.RecordingID == tr.RecordingID
	})
	return m
}

// matchTracks gives each track the row that becomes it: by track id, by
// recording id, by title (at its number first), and last by number alone.
func matchTracks(items []mediafiles.Item, tracks []domain.PressingTrack) *trackMatch {
	m := newTrackMatch(items, tracks)
	if !slices.Contains(m.match, nil) {
		return m
	}
	m.find(func(it mediafiles.Item, tr domain.PressingTrack) bool {
		return sameNumber(it, tr) && importer.SameSong(itemName(it), tr.Name)
	})
	m.findTitles()
	m.find(sameNumber)
	return m
}

// matchTracksByNumber is matchTracks without the titles. A row can hold the
// file of another song than its title says, so the titles alone never decide
// that a file goes: see dropLeftTracks.
func matchTracksByNumber(ctx context.Context, tx *sql.Tx, partID int64, tracks []domain.PressingTrack) (*trackMatch, error) {
	items, err := albumTrackRows(ctx, tx, partID)
	if err != nil {
		return nil, err
	}
	m := newTrackMatch(items, tracks)
	m.find(sameNumber)
	return m, nil
}

func albumTrackRows(ctx context.Context, tx *sql.Tx, partID int64) ([]mediafiles.Item, error) {
	return database.Select[mediafiles.Item](ctx, tx, "items", "part_id = ? AND kind = 'track' ORDER BY id", partID)
}

// find gives each track without a row the first free one that is ok.
func (m *trackMatch) find(ok func(it mediafiles.Item, tr domain.PressingTrack) bool) {
	for i, tr := range m.tracks {
		for j := range m.items {
			if m.match[i] == nil && !m.claimed[m.items[j].ID] && ok(m.items[j], tr) {
				m.match[i], m.claimed[m.items[j].ID] = &m.items[j], true
			}
		}
	}
}

// findTitles matches by title at any number, in album order. A title that
// more rows than tracks have, or fewer, does not say which is which.
func (m *trackMatch) findTitles() {
	rows, tracks := map[string][]*mediafiles.Item{}, map[string][]int{}
	for j := range m.items {
		if k := importer.SongKey(itemName(m.items[j])); k != "" && !m.claimed[m.items[j].ID] {
			rows[k] = append(rows[k], &m.items[j])
		}
	}
	for i, tr := range m.tracks {
		if m.match[i] == nil {
			k := importer.SongKey(tr.Name)
			tracks[k] = append(tracks[k], i)
		}
	}
	for k, its := range rows {
		at := tracks[k]
		if len(its) != len(at) {
			continue
		}
		slices.SortStableFunc(its, func(a, b *mediafiles.Item) int {
			return cmp.Or(cmp.Compare(number(a.Numbers.Disc), number(b.Numbers.Disc)),
				cmp.Compare(number(a.Numbers.Track), number(b.Numbers.Track)))
		})
		slices.SortStableFunc(at, func(a, b int) int {
			return cmp.Or(cmp.Compare(m.tracks[a].Disc, m.tracks[b].Disc), cmp.Compare(m.tracks[a].Number, m.tracks[b].Number))
		})
		for n, i := range at {
			m.match[i], m.claimed[its[n].ID] = its[n], true
		}
	}
}

func sameNumber(it mediafiles.Item, tr domain.PressingTrack) bool {
	return it.Numbers.Disc != nil && it.Numbers.Track != nil && *it.Numbers.Disc == tr.Disc && *it.Numbers.Track == tr.Number
}

func number(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

func itemName(it mediafiles.Item) string {
	if it.Name == nil {
		return ""
	}
	return *it.Name
}
