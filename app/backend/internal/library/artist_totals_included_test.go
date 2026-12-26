package library

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// An artist's track counts cover only included releases and tracks, neither of
// them dropped (#3082). Each case holds a file on a track, takes the track out
// of the artist through the app's own paths, then puts it in every state.

// holdTrack puts a file on a track, so that leaving it out keeps its row.
func holdTrack(t *testing.T, s *database.Store, titleID int64, tr trackRow) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		var vid int64
		if err := tx.QueryRow("SELECT id FROM versions WHERE title_id = ?", titleID).Scan(&vid); err != nil {
			return err
		}
		f := mediafiles.File{SlotIDs: []int64{tr.SlotID}, VersionID: vid, RelativePath: "Lab Band/held.flac", Languages: []string{},
			Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
		if _, err := database.Insert(tx, "files", &f, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", f.ID, tr.SlotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// sumCounted adds up the track counts of the included, listed albums.
func sumCounted(t *testing.T, s *database.Store, titleID int64) ArtistTotals {
	t.Helper()
	sums, err := Albums(context.Background(), s.Read(), titleID)
	if err != nil {
		t.Fatal(err)
	}
	var n ArtistTotals
	for _, a := range sums {
		if !a.Included || a.Dropped {
			continue
		}
		n.Tracks += a.Tracks
		n.InLibrary += a.InLibrary
		n.Missing += a.Missing
		n.NotOutYet += a.NotOutYet
		n.BetterWanted += a.BetterWanted
	}
	return n
}

// trackCounts is Totals without its album counts and dates.
func trackCounts(t *testing.T, s *database.Store, titleID int64) ArtistTotals {
	t.Helper()
	n, err := Totals(context.Background(), s.Read(), titleID, now)
	if err != nil {
		t.Fatal(err)
	}
	n.Albums, n.Included, n.NextRelease, n.LastRelease = 0, 0, nil, nil
	return n
}

// checkLeftOut: whatever state the left out track is in, the counts are want.
func checkLeftOut(t *testing.T, s *database.Store, titleID int64, out trackRow, want ArtistTotals) {
	t.Helper()
	for _, state := range []string{"in_library", "better_wanted", "wanted", "not_out_yet", "downloading", "failed"} {
		if err := s.Write(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec("UPDATE items SET keep_up_to_date = 1 WHERE id = ?", out.ItemID); err != nil {
				return err
			}
			_, err := tx.Exec("UPDATE slots SET state = ? WHERE id = ?", state, out.SlotID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got := trackCounts(t, s, titleID); got != want {
			t.Errorf("left out track %s: totals %+v, want %+v", state, got, want)
		}
		if got := sumCounted(t, s, titleID); got.Tracks != want.Tracks || got.InLibrary != want.InLibrary || got.Missing != want.Missing ||
			got.NotOutYet != want.NotOutYet || got.BetterWanted != want.BetterWanted {
			t.Errorf("left out track %s: albums sum %+v, want %+v", state, got, want)
		}
	}
}

func TestArtistTotalsSkipAReleaseLeftOut(t *testing.T) {
	svc, s, fm, _ := musicService(t)
	ctx := context.Background()
	fm.pressings[rgSingle] = []metadata.Pressing{{MBID: "20000000-0000-0000-0000-000000000007", Name: "One Song", Status: "official",
		Date: "2019-06-01", Formats: []string{"Digital Media"}, Tracks: tracks("si", "s1")}}
	id := addLabArtist(t, svc, AlbumsAll)
	// Nothing is left out: Old Days 3, Middle 2, Short 1.
	want := trackCounts(t, s, id)
	if want != (ArtistTotals{Tracks: 6, Missing: 6}) || sumCounted(t, s, id) != want {
		t.Fatalf("totals before %+v, albums %+v", want, sumCounted(t, s, id))
	}
	kinds := func(types string) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE titles SET music_types = ? WHERE id = ?", types, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
			t.Fatal(err)
		}
	}
	kinds(`["album","ep","single"]`)
	single := albumsOf(t, s, id)[rgSingle]
	held := tracksOf(t, s, single.ID)
	if len(held) != 1 || trackCounts(t, s, id).Tracks != 7 {
		t.Fatalf("included single %+v %+v", held, trackCounts(t, s, id))
	}
	holdTrack(t, s, id, held[0])
	off := false
	if _, err := svc.SetAlbum(ctx, single.ID, &off, 0, domain.System); err != nil {
		t.Fatal(err)
	}
	kinds(`["album","ep"]`)
	held = tracksOf(t, s, single.ID)
	if albumsOf(t, s, id)[rgSingle].Included || len(held) != 1 || !held[0].Dropped {
		t.Fatalf("single left out %+v", held)
	}
	// Its own row still shows what it holds.
	sums, err := Albums(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range sums {
		if a.ID == single.ID && (a.Tracks != 1 || a.InLibrary != 1) {
			t.Errorf("left out single %+v", a)
		}
	}
	checkLeftOut(t, s, id, held[0], want)
	// A track not flagged dropped does not count either on a release left out.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE items SET dropped_at = NULL WHERE id = ?", held[0].ItemID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	checkLeftOut(t, s, id, held[0], want)
}

func TestArtistTotalsSkipARemovedRelease(t *testing.T) {
	svc, s, fm, _ := musicService(t)
	id := addLabArtist(t, svc, AlbumsAll)
	mid := albumsOf(t, s, id)[rgMid]
	held := tracksOf(t, s, mid.ID)
	holdTrack(t, s, id, held[0])
	fm.mu.Lock()
	a := fm.artists[labArtist]
	var albums []metadata.Album
	for _, x := range a.Albums {
		if x.MBID != rgMid {
			albums = append(albums, x)
		}
	}
	a.Albums = albums
	fm.artists[labArtist] = a
	fm.mu.Unlock()
	if _, err := svc.RefreshArtist(context.Background(), id, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	if got := albumsOf(t, s, id)[rgMid]; !got.Dropped || !got.Included {
		t.Fatalf("Middle %+v", got)
	}
	// Old Days 3 and Short 1 are left.
	checkLeftOut(t, s, id, held[0], ArtistTotals{Tracks: 4, Missing: 4})
}

func TestArtistTotalsSkipTracksAnEditionSwitchDropped(t *testing.T) {
	svc, s, fm, _ := musicService(t)
	ctx := context.Background()
	id := addLabArtist(t, svc, AlbumsAll)
	old := albumsOf(t, s, id)[rgOld]
	want := trackCounts(t, s, id)
	if ok, err := svc.ChooseEdition(ctx, old.ID, relOldDx, domain.System); err != nil || !ok {
		t.Fatal(ok, err)
	}
	deluxe := tracksOf(t, s, old.ID)
	if len(deluxe) != 4 || trackCounts(t, s, id).Tracks != want.Tracks+1 {
		t.Fatalf("deluxe %+v", deluxe)
	}
	holdTrack(t, s, id, deluxe[3])
	// MusicBrainz no longer lists the deluxe: the refresh picks another
	// edition and keeps the held fourth track, flagged.
	fm.mu.Lock()
	fm.pressings[rgOld] = fm.pressings[rgOld][:2]
	fm.mu.Unlock()
	if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	after := tracksOf(t, s, old.ID)
	if len(after) != 4 || !after[3].Dropped {
		t.Fatalf("after the switch back %+v", after)
	}
	checkLeftOut(t, s, id, after[3], want)
	var p mediafiles.Part
	if err := database.Get(ctx, s.Read(), "parts", old.ID, &p); err != nil {
		t.Fatal(err)
	}
	one, err := AlbumOf(ctx, s.Read(), p)
	if err != nil || one.Tracks != 3 {
		t.Errorf("Old Days counts %d (%v), want 3", one.Tracks, err)
	}
}
