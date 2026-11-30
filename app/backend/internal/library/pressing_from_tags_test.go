package library

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Files that mostly name one MusicBrainz release pick that Pressing; with
// no majority, or an unknown id, nothing is picked; a Pressing chosen by
// hand is kept.
func TestPressingFromFileTags(t *testing.T) {
	dir := t.TempDir()
	a, b := "f1000000-0000-4000-8000-000000000001", "f1000000-0000-4000-8000-000000000002"
	mk := func(sub string, ids ...string) []string {
		var out []string
		for i, id := range ids {
			p := filepath.Join(dir, sub, fmt.Sprintf("%d.mp3", i))
			if id == "" {
				id3File(t, p, 10)
			} else {
				id3File(t, p, 10, [2]string{"TXXX", "MusicBrainz Album Id\x00" + id})
			}
			out = append(out, p)
		}
		return out
	}
	ps := []domain.AlbumPressing{{ID: 1, MBID: b}, {ID: 2, MBID: a}}
	if got := pressingByID(ps, taggedRelease(mk("major", a, a, a, b, ""))); got != 1 {
		t.Fatalf("majority: picked %d, want 1", got)
	}
	if got := taggedRelease(mk("split", a, a, b, b)); got != "" {
		t.Fatalf("split: %q, want none", got)
	}
	if got := taggedRelease(mk("untagged", "", "", "")); got != "" {
		t.Fatalf("untagged: %q, want none", got)
	}
	if got := pressingByID(ps, "f1000000-0000-4000-8000-0000000000ff"); got != -1 {
		t.Fatalf("unknown id: %d", got)
	}
	ps[0].Chosen, ps[0].ChosenBy = true, "person"
	if !chosenByPerson(ps) {
		t.Fatal("hand pick not seen")
	}
}

func oldDaysFile(t *testing.T, s interface{ Read() *sql.DB }, svc *Service, id int64, release string) {
	t.Helper()
	var folder, root string
	_ = s.Read().QueryRow("SELECT folder_name FROM versions WHERE title_id = ?", id).Scan(&folder)
	_ = s.Read().QueryRow("SELECT path FROM library_folders WHERE kind = 'music'").Scan(&root)
	id3File(t, filepath.Join(root, folder, "Old Days (2010)", "CD2", "01 - Song 4.mp3"), 100,
		[2]string{"TALB", "Old Days"}, [2]string{"TPOS", "2"}, [2]string{"TRCK", "1"}, [2]string{"TIT2", "Song 4"},
		[2]string{"TXXX", "MusicBrainz Album Id\x00" + release})
	if _, err := svc.Rescan(context.Background(), domain.System); err != nil {
		t.Fatal(err)
	}
}

func chosenTagged(t *testing.T, s interface{ Read() *sql.DB }) (string, string) {
	t.Helper()
	var mbid, by string
	if err := s.Read().QueryRow(`SELECT p.mbid, p.chosen_by FROM pressings p JOIN parts a ON a.id = p.part_id
		WHERE a.name = 'Old Days' AND p.chosen = 1`).Scan(&mbid, &by); err != nil {
		t.Fatal(err)
	}
	return mbid, by
}

// A found file tagged with the deluxe release moves the album to the deluxe
// Pressing (automatic) and fills its track.
func TestFoundFileTagsSwitchPressing(t *testing.T) {
	svc, s, _, id := rematchWorld(t)
	oldDaysFile(t, s, svc, id, relOldDx)
	if mbid, by := chosenTagged(t, s); mbid != relOldDx || by != "auto" {
		t.Fatalf("chosen %s by %s, want the deluxe, auto", mbid, by)
	}
	var n int
	_ = s.Read().QueryRow(`SELECT count(*) FROM slots sl JOIN files f ON f.id = sl.file_id JOIN items i ON i.id = sl.item_id WHERE i.recording_id = 'rec-4'`).Scan(&n)
	if n != 1 {
		t.Fatalf("deluxe track not linked: %d", n)
	}
}

// A Pressing picked by hand is never switched by tags.
func TestFoundFileTagsKeepHandPick(t *testing.T) {
	svc, s, _, id := rematchWorld(t)
	var partID, pid int64
	if err := s.Read().QueryRow(`SELECT p.part_id, p.id FROM pressings p JOIN parts a ON a.id = p.part_id WHERE a.name = 'Old Days' AND p.mbid != ?`, relOldDx).Scan(&partID, &pid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetAlbum(context.Background(), partID, nil, pid, domain.System); err != nil {
		t.Fatal(err)
	}
	oldDaysFile(t, s, svc, id, relOldDx)
	if mbid, by := chosenTagged(t, s); mbid == relOldDx || by != "person" {
		t.Fatalf("hand pick lost: %s by %s", mbid, by)
	}
}
