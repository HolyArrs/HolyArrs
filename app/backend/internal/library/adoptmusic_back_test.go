package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Files that were missing when their artist was deleted, and are back when
// the artist is imported again, are its tracks' files at once and count, not only
// after the scan that follows the import.
func TestFilesBackAfterTheArtistWasDeleted(t *testing.T) {
	for _, tc := range []struct {
		name    string
		scanned bool // a scan saw them missing before the artist was deleted
	}{{"a scan marked them missing", true}, {"no scan ran", false}} {
		t.Run(tc.name, func(t *testing.T) {
			svc, s, _, lf := musicService(t)
			labMusicFolder(t, lf.Path)
			ctx := context.Background()
			choice := []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}
			res, err := svc.Adopt(ctx, lf.ID, choice, domain.System)
			if err != nil || res[0].Episodes != 6 {
				t.Fatalf("%+v %v", res, err)
			}
			album := filepath.Join(lf.Path, "Lab Band", "Lab Band - Middle (2018)")
			away := filepath.Join(t.TempDir(), "away")
			if err := os.Rename(album, away); err != nil {
				t.Fatal(err)
			}
			if tc.scanned {
				if r, err := svc.Rescan(ctx, domain.System); err != nil || r.Missing != 2 {
					t.Fatalf("scan %+v %v", r, err)
				}
			}
			if _, err := svc.Remove(ctx, res[0].TitleID, RemoveChoice{}, true, domain.System); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(away, album); err != nil {
				t.Fatal(err)
			}
			res, err = svc.Adopt(ctx, lf.ID, choice, domain.System)
			if err != nil || res[0].Error != "" || res[0].Episodes != 6 || len(res[0].Unknown) != 2 {
				t.Errorf("imported again: %+v %v", res, err)
			}
			if n := raceString(t, s, `SELECT count(*) || ' ' || count(DISTINCT s.file_id) FROM slots s JOIN files f ON f.id = s.file_id
				WHERE f.state = 'present' AND s.state IN ('in_library', 'better_wanted')`); n != "6 6" {
				t.Errorf("tracks with a file on disk: %s", n)
			}
			if n := raceString(t, s, "SELECT count(*) - count(DISTINCT relative_path) FROM files WHERE state != 'gone'"); n != "0" {
				t.Errorf("%s files recorded twice", n)
			}
		})
	}
}

// A file that a person set aside, or whose track has another file by now, stays
// as it is when its artist is imported again.
func TestImportLeavesRecordedFilesThatAreNotOpen(t *testing.T) {
	const song = "Lab Band/Lab Band - Middle (2018)/01 - Song m1.mp3"
	for _, tc := range []struct {
		name, sql string
		episodes  int
	}{
		{"set aside", "UPDATE files SET leftover_dismissed = 1 WHERE relative_path = '" + song + "'", 5},
		{"kept apart", "UPDATE files SET protected = 1 WHERE relative_path = '" + song + "'", 5},
		{"open", "UPDATE files SET leftover_reason = NULL WHERE relative_path = '" + song + "'", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, s, _, lf := musicService(t)
			labMusicFolder(t, lf.Path)
			ctx := context.Background()
			choice := []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}
			res, err := svc.Adopt(ctx, lf.ID, choice, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			at := filepath.Join(lf.Path, filepath.FromSlash(song))
			if err := os.Rename(at, at+".away"); err != nil {
				t.Fatal(err)
			}
			if r, err := svc.Rescan(ctx, domain.System); err != nil || r.Missing != 1 {
				t.Fatalf("scan %+v %v", r, err)
			}
			if _, err := svc.Remove(ctx, res[0].TitleID, RemoveChoice{}, true, domain.System); err != nil {
				t.Fatal(err)
			}
			runSQL(t, s, tc.sql)
			if err := os.Rename(at+".away", at); err != nil {
				t.Fatal(err)
			}
			res, err = svc.Adopt(ctx, lf.ID, choice, domain.System)
			if err != nil || res[0].Error != "" || res[0].Episodes != tc.episodes {
				t.Errorf("%+v %v", res, err)
			}
			if n := raceString(t, s, "SELECT count(*) FROM files WHERE relative_path = '"+song+"'"); n != "1" {
				t.Errorf("recorded %s times", n)
			}
		})
	}
}

// The refresh and scan that follow the import change nothing for a file that is
// back: it stays its track's file and is recorded once.
func TestFilesBackStayLinkedAfterTheNextScan(t *testing.T) {
	svc, s, _, lf := musicService(t)
	labMusicFolder(t, lf.Path)
	ctx := context.Background()
	choice := []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}
	res, err := svc.Adopt(ctx, lf.ID, choice, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(lf.Path, "Lab Band", "Lab Band - Middle (2018)")
	away := filepath.Join(t.TempDir(), "away")
	if err := os.Rename(album, away); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Rescan(ctx, domain.System); err != nil || r.Missing != 2 {
		t.Fatalf("scan %+v %v", r, err)
	}
	if _, err := svc.Remove(ctx, res[0].TitleID, RemoveChoice{}, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, album); err != nil {
		t.Fatal(err)
	}
	runSQL(t, s, "DELETE FROM jobs")
	if res, err = svc.Adopt(ctx, lf.ID, choice, domain.System); err != nil || res[0].Episodes != 6 {
		t.Fatalf("%+v %v", res, err)
	}
	const q = `SELECT group_concat(id || ' ' || state || ' ' || origin || ' ' || slot_ids || ' ' || relative_path, char(10)) FROM (SELECT * FROM files ORDER BY id)`
	before := raceString(t, s, q)
	svc.Queue = jobs.New(s, jobs.Options{Pools: jobs.DefaultPools, PollInterval: 5 * time.Millisecond})
	svc.Queue.Handle(KindRefreshTitle, svc.handleRefreshTitle)
	svc.Queue.Handle(KindScanTitle, svc.handleScan)
	svc.Queue.Handle(KindRescanTitle, svc.handleRescanTitle)
	if err := svc.Queue.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer svc.Queue.Stop()
	if scans := jobsDone(t, s); scans == 0 {
		t.Fatal("no scan followed the import")
	}
	if after := raceString(t, s, q); after != before {
		t.Errorf("the scan changed the files\nbefore\n%s\nafter\n%s", before, after)
	}
}

// A file that is back is judged by the quality stored for it, as the scan does,
// not by its extension alone.
func TestFileBackKeepsItsStoredQuality(t *testing.T) {
	svc, s, _, lf := musicService(t)
	labMusicFolder(t, lf.Path)
	ctx := context.Background()
	if _, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Lab Band", ID: "mbid:" + labArtist}}, domain.System); err != nil {
		t.Fatal(err)
	}
	runSQL(t, s, `UPDATE files SET quality = json_set(quality, '$.source', 'flac') WHERE id = (SELECT min(id) FROM files)`)
	var id int64
	if err := s.Read().QueryRow("SELECT min(id) FROM files").Scan(&id); err != nil {
		t.Fatal(err)
	}
	f := &mediafiles.File{SlotIDs: []int64{1}, Size: 7, AddedAt: time.Now(), Quality: mediafiles.Quality{Source: "mp3"}}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		got, err := mediafiles.RecordTrackTx(ctx, tx, lf.ID, id, f, domain.System)
		if err == nil && got != id {
			t.Errorf("File %d, want %d", got, id)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if f.ID != id || f.Quality.Source != "flac" || f.Size != 7 || f.State != "present" {
		t.Errorf("File after: %d %+v size %d %s", f.ID, f.Quality, f.Size, f.State)
	}
}
