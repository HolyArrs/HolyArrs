package library

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// TestAlbumsBatchMatchesOne: the batched Albums answers what AlbumOf
// answers album by album, and Totals adds up to the same counts.
func TestAlbumsBatchMatchesOne(t *testing.T) {
	svc, s, _, _ := musicService(t)
	id := addLabArtist(t, svc, AlbumsAll)
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE slots SET state = 'in_library' WHERE id = (SELECT min(id) FROM slots)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE slots SET state = 'searching' WHERE id = (SELECT max(id) FROM slots)`); err != nil {
			return err
		}
		// One more track whose file is gone from disk.
		var slot, version int64
		if err := tx.QueryRow(`SELECT id, version_id FROM slots WHERE state != 'in_library' ORDER BY id LIMIT 1`).Scan(&slot, &version); err != nil {
			return err
		}
		f := &mediafiles.File{SlotIDs: []int64{slot}, VersionID: version, RelativePath: "gone.flac", Size: 1, AddedAt: now, Languages: []string{},
			MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "missing"}
		if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?`, f.ID, slot)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sums, err := Albums(ctx, s.Read(), id)
	if err != nil || len(sums) == 0 {
		t.Fatalf("albums %v %v", sums, err)
	}
	parts, err := database.Select[mediafiles.Part](ctx, s.Read(), "parts", "title_id = ? AND kind = 'album'", id)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]mediafiles.Part{}
	for _, p := range parts {
		byID[p.ID] = p
	}
	var want ArtistTotals
	want.Albums = len(sums)
	for _, a := range sums {
		one, err := AlbumOf(ctx, s.Read(), byID[a.ID])
		if err != nil || !reflect.DeepEqual(one, a) {
			t.Fatalf("batched %+v, one by one %+v (%v)", a, one, err)
		}
		if a.Included {
			want.Included++
			if a.ReleaseDate != nil && a.ReleaseDate.After(now) && (want.NextRelease == nil || a.ReleaseDate.Before(*want.NextRelease)) {
				d := *a.ReleaseDate
				want.NextRelease = &d
			}
			if a.ReleaseDate != nil && !a.ReleaseDate.After(now) && (want.LastRelease == nil || a.ReleaseDate.After(*want.LastRelease)) {
				d := *a.ReleaseDate
				want.LastRelease = &d
			}
			want.Tracks += a.Tracks
			want.InLibrary += a.InLibrary
			want.FileMissing += a.FileMissing
			want.Missing += a.Missing
			want.NotOutYet += a.NotOutYet
			want.BetterWanted += a.BetterWanted
		}
	}
	if want.InLibrary == 0 || want.Missing == 0 || want.FileMissing != 1 {
		t.Fatalf("test data too thin: %+v", want)
	}
	got, err := Totals(ctx, s.Read(), id, now)
	if err != nil {
		t.Fatal(err)
	}
	if (got.NextRelease == nil) != (want.NextRelease == nil) || (got.NextRelease != nil && !got.NextRelease.Equal(*want.NextRelease)) {
		t.Fatalf("next release %v, want %v", got.NextRelease, want.NextRelease)
	}
	if (got.LastRelease == nil) != (want.LastRelease == nil) || (got.LastRelease != nil && !got.LastRelease.Equal(*want.LastRelease)) {
		t.Fatalf("last release %v, want %v", got.LastRelease, want.LastRelease)
	}
	got.NextRelease, want.NextRelease, got.LastRelease, want.LastRelease = nil, nil, nil, nil
	if got != want {
		t.Fatalf("totals %+v, want %+v", got, want)
	}
}

// TestTotalsExcludesExcludedAlbumsAndDroppedTracks verifies that artist track
// totals and album summaries ignore excluded albums (included = 0) and dropped
// edition tracks (dropped_at IS NOT NULL), even when those rows still point at
// missing files or wanted slots.
func TestTotalsExcludesExcludedAlbumsAndDroppedTracks(t *testing.T) {
	svc, s, _, _ := musicService(t)
	id := addLabArtist(t, svc, AlbumsAll)
	ctx := context.Background()

	initial, err := Albums(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	var withTracks []AlbumSummary
	for _, a := range initial {
		if a.Included && a.Tracks > 0 {
			withTracks = append(withTracks, a)
		}
	}
	if len(withTracks) < 3 {
		t.Fatalf("need at least 3 included albums with tracks, got %d (%+v)", len(withTracks), initial)
	}
	al1, al2, al3 := withTracks[0], withTracks[1], withTracks[2]

	// Put all active tracks of al1 in_library.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE slots SET state = 'in_library' WHERE item_id IN (SELECT id FROM items WHERE part_id = ? AND kind = 'track')`, al1.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Scenario 1: exclude al2 without deleting files; its tracks stay in items as wanted.
	al2ID := al2.ID
	if _, err := svc.RemoveEpisodes(ctx, id, RemoveScope{AlbumID: &al2ID}, RemoveChoice{DeleteFiles: false}, true, domain.System); err != nil {
		t.Fatal(err)
	}

	// Scenario 2: on al3, mark one track dropped pointing to a missing file, leave others wanted, then exclude al3.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		var itemID, slotID, versionID int64
		if err := tx.QueryRow(`SELECT i.id, s.id, s.version_id FROM items i JOIN slots s ON s.item_id = i.id
			WHERE i.part_id = ? AND i.kind = 'track' ORDER BY i.id LIMIT 1`, al3.ID).Scan(&itemID, &slotID, &versionID); err != nil {
			return err
		}
		f := &mediafiles.File{SlotIDs: []int64{slotID}, VersionID: versionID, RelativePath: "al3-dropped-missing.flac", Size: 1, AddedAt: now, Languages: []string{},
			MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "missing"}
		if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?`, f.ID, slotID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET dropped_at = ? WHERE id = ?`, database.FormatTime(now), itemID); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE parts SET included = 0, keep_up_to_date = 0, user_removed = 1 WHERE id = ?`, al3.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Scenario 3: on included al1, insert an extra dropped track row with a main-version slot pointing to a missing file.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		var versionID int64
		if err := tx.QueryRow(`SELECT id FROM versions WHERE title_id = ? ORDER BY is_main DESC, id LIMIT 1`, id).Scan(&versionID); err != nil {
			return err
		}
		droppedAt := now
		name := "Dropped Edition Track"
		disc, trk := 1, 99
		it := &mediafiles.Item{
			TitleID: id, PartID: &al1.ID, Kind: "track", Numbers: mediafiles.Numbers{Disc: &disc, Track: &trk},
			Name: &name, SourceIDs: map[string]string{}, KeepUpToDate: true, DroppedAt: &droppedAt,
		}
		if _, err := database.Insert(tx, "items", it, domain.System); err != nil {
			return err
		}
		sl := &mediafiles.Slot{ItemID: it.ID, VersionID: versionID, State: mediafiles.SlotInLibrary}
		if _, err := database.Insert(tx, "slots", sl, domain.System); err != nil {
			return err
		}
		f := &mediafiles.File{SlotIDs: []int64{sl.ID}, VersionID: versionID, RelativePath: "al1-dropped-missing.flac", Size: 1, AddedAt: now, Languages: []string{},
			MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "missing"}
		if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE slots SET file_id = ? WHERE id = ?`, f.ID, sl.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	sums, err := Albums(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := database.Select[mediafiles.Part](ctx, s.Read(), "parts", "title_id = ? AND kind = 'album'", id)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]mediafiles.Part{}
	for _, p := range parts {
		byID[p.ID] = p
	}
	var wantTracks, wantInLib, wantMissing, wantIncluded int
	var gotAl1, gotAl3 AlbumSummary
	for _, a := range sums {
		one, err := AlbumOf(ctx, s.Read(), byID[a.ID])
		if err != nil || !reflect.DeepEqual(one, a) {
			t.Fatalf("album %d: batched %+v, one by one %+v (%v)", a.ID, a, one, err)
		}
		if a.ID == al1.ID {
			gotAl1 = a
		}
		if a.ID == al3.ID {
			gotAl3 = a
		}
		if a.Included {
			wantIncluded++
			wantTracks += a.Tracks
			wantInLib += a.InLibrary
			wantMissing += a.Missing
		}
	}
	if gotAl1.Tracks != al1.Tracks || gotAl1.InLibrary != al1.Tracks || gotAl1.FileMissing != 0 || gotAl1.Missing != 0 {
		t.Fatalf("included al1 with dropped track: got %+v, want tracks=%d in_library=%d file_missing=0 missing=0", gotAl1, al1.Tracks, al1.Tracks)
	}
	if gotAl3.Tracks != al3.Tracks-1 || gotAl3.FileMissing != 0 {
		t.Fatalf("excluded al3 with dropped track: got %+v, want tracks=%d file_missing=0", gotAl3, al3.Tracks-1)
	}

	got, err := Totals(ctx, s.Read(), id, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Albums != len(sums) || got.Included != wantIncluded || got.Tracks != wantTracks || got.InLibrary != wantInLib || got.FileMissing != 0 || got.Missing != wantMissing {
		t.Fatalf("totals %+v, want albums=%d included=%d tracks=%d in_library=%d file_missing=0 missing=%d",
			got, len(sums), wantIncluded, wantTracks, wantInLib, wantMissing)
	}
}
