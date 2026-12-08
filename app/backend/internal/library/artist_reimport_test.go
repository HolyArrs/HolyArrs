package library

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const mergedArtist = "a0000000-0000-0000-0000-000000000002"

// An artist whose MusicBrainz id was merged is still found by the id the old
// app keeps, so importing again never adds a second copy (#1552).
func TestImportArtistAgainAfterMerge(t *testing.T) {
	svc, s, fm, lf := musicService(t)
	ctx := context.Background()
	opt := ArtistAddOptions{LibraryFolderID: lf.ID, WhyAdded: "import"}
	id, _, err := svc.AddArtist(ctx, labArtist, opt, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	merged := fm.artists[labArtist]
	merged.MBID = mergedArtist
	stale := fm.artists[labArtist]
	fm.artists[labArtist] = merged
	if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	// The add lookup may still answer the old id (a kept package).
	for _, answer := range []string{labArtist, mergedArtist} {
		a := stale
		a.MBID = answer
		fm.artists[labArtist] = a
		var already *ArtistAlreadyAddedError
		if _, _, err := svc.AddArtist(ctx, labArtist, opt, domain.System); !errors.As(err, &already) || already.TitleID != id {
			t.Fatalf("answer %s: %v", answer, err)
		}
		for _, mbid := range []string{labArtist, mergedArtist} {
			if got, err := ArtistByMBID(ctx, s.Read(), mbid); err != nil || got != id {
				t.Fatalf("by %s: %d %v", mbid, got, err)
			}
		}
	}
}

// Importing an artist that was deleted brings its row back.
func TestImportDeletedArtistReusesItsRow(t *testing.T) {
	svc, s, _, lf := musicService(t)
	ctx := context.Background()
	labMusicFolder(t, lf.Path)
	choice := []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}
	res, err := svc.Adopt(ctx, lf.ID, choice, domain.System)
	if err != nil || res[0].Error != "" {
		t.Fatalf("%+v %v", res, err)
	}
	first, files := res[0].TitleID, res[0].Episodes
	count := func(q string) (n int) {
		if err := s.Read().QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	held := count("SELECT count(*) FROM slots WHERE file_id IS NOT NULL")
	slots := count("SELECT count(*) FROM slots")
	for run := 0; run < 2; run++ {
		if _, err := svc.Remove(ctx, first, RemoveChoice{}, true, domain.System); err != nil {
			t.Fatal(err)
		}
		res, err = svc.Adopt(ctx, lf.ID, choice, domain.System)
		if err != nil || res[0].Error != "" || res[0].TitleID != first {
			t.Fatalf("run %d: %+v %v, first %d", run, res, err, first)
		}
		if n := count("SELECT count(*) FROM titles"); n != 1 {
			t.Fatalf("titles %d", n)
		}
		if n := count("SELECT count(*) FROM slots WHERE state = 'removed'"); n != 0 {
			t.Fatalf("removed slots %d", n)
		}
		if n := count("SELECT count(*) FROM slots WHERE file_id IS NOT NULL AND state IN ('in_library','better_wanted')"); n != held {
			t.Fatalf("held slots %d, want %d", n, held)
		}
		if n := count("SELECT count(*) FROM slots"); n != slots {
			t.Fatalf("slots %d, want %d", n, slots)
		}
		if n := count("SELECT count(*) FROM files WHERE state = 'present'"); n != files {
			t.Fatalf("files %d, want %d", n, files)
		}
	}
}

// Every earlier id is kept, so an artist merged twice is still found by the
// first one the old app may hold.
func TestArtistMergedTwiceKeepsEveryOldID(t *testing.T) {
	svc, s, fm, lf := musicService(t)
	ctx := context.Background()
	id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{LibraryFolderID: lf.ID, WhyAdded: "import"}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	const third = "a0000000-0000-0000-0000-000000000003"
	now := labArtist
	for _, next := range []string{mergedArtist, third, mergedArtist} {
		a := fm.artists[labArtist]
		a.MBID = next
		fm.artists[now] = a // the lookup by the id stored answers the merged one
		now = next
		if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
			t.Fatal(err)
		}
	}
	var was string
	if err := s.Read().QueryRow("SELECT json_extract(source_ids, '$.musicbrainz_was') FROM titles WHERE id = ?", id).Scan(&was); err != nil {
		t.Fatal(err)
	}
	if want := labArtist + "," + mergedArtist + "," + third; was != want {
		t.Fatalf("kept %q, want %q", was, want)
	}
	for _, mbid := range []string{labArtist, mergedArtist, third} {
		if got, err := ArtistByMBID(ctx, s.Read(), mbid); err != nil || got != id {
			t.Fatalf("by %s: %d %v", mbid, got, err)
		}
	}
	// A part of an id is not the id.
	if got, _ := ArtistByMBID(ctx, s.Read(), labArtist[:8]); got != 0 {
		t.Fatalf("a part of an id found %d", got)
	}
}
