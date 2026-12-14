package library

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// An artist matched to the wrong MusicBrainz artist is removed with its
// files kept and the right one added: a rescan of the new artist takes the
// files in its folder, though the removed artist still has them recorded.
func TestRescanFindsFilesOfRemovedArtist(t *testing.T) {
	svc, s, fm, lf := musicService(t)
	ctx := context.Background()
	labMusicFolder(t, lf.Path)
	const right = "90000000-0000-0000-0000-000000000001"
	a := fm.artists[labArtist]
	a.MBID = right
	fm.artists[right] = a

	res, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}, domain.System)
	if err != nil || res[0].Error != "" {
		t.Fatalf("%+v %v", res, err)
	}
	wrong, taken := res[0].TitleID, res[0].Episodes
	if _, err := svc.Remove(ctx, wrong, RemoveChoice{}, true, domain.System); err != nil {
		t.Fatal(err)
	}
	id, _, err := svc.AddArtist(ctx, right, ArtistAddOptions{LibraryFolderID: lf.ID, WhyAdded: "by_hand"}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	r, err := svc.RescanTitle(ctx, id, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var linked int
	if err := s.Read().QueryRow(`SELECT count(*) FROM slots s JOIN items i ON i.id = s.item_id
		WHERE i.title_id = ? AND s.file_id IS NOT NULL`, id).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	// The deluxe bonus disc waits: a rescan switches Pressing only by tags.
	if r.Found < taken || linked != taken-1 {
		t.Fatalf("found %d, tracks with a file %d, want %d", r.Found, linked, taken-1)
	}
}
