package library

import (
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
