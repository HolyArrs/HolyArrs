package mediafiles

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// A Title, a Slot or a Part is named by its Title, with the season, episode or
// album; one that is gone, and any other subject, is left out.
func TestSubjectNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openTest(t, database.Options{})
	movie := statsFile(t, s, "movie", "Copper Valley", Quality{}, map[string]any{})
	show := statsFile(t, s, "show", "Low Tide", Quality{}, map[string]any{})
	artist := statsFile(t, s, "artist", "The Harbours", Quality{})
	slotOf := func(titleID int64) database.Subject {
		sub := database.Subject{Type: "slot"}
		if err := s.Read().QueryRow("SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ?", titleID).Scan(&sub.ID); err != nil {
			t.Fatal(err)
		}
		return sub
	}
	season, album := database.Subject{Type: "part"}, database.Subject{Type: "part"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		part := func(sub *database.Subject, titleID int64, kind, name string, number any) error {
			return tx.QueryRow(`INSERT INTO parts (created_at, created_by, updated_at, updated_by, title_id, kind, name, number)
				VALUES ('2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}', ?, ?, ?, ?) RETURNING id`, titleID, kind, name, number).Scan(&sub.ID)
		}
		if err := part(&season, show, "season", "The Long Winter", 2); err != nil {
			return err
		}
		if err := part(&album, artist, "album", "Atlas", nil); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE items SET part_id = ?, numbers = '{"season": 2, "episode": 3}' WHERE title_id = ?`, season.ID, show)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want := map[database.Subject]string{slotOf(movie): "Copper Valley", slotOf(show): "Low Tide S02E03", {Type: "title", ID: show}: "Low Tide", season: "Low Tide S02", album: "The Harbours · Atlas"}
	ask := []database.Subject{{Type: "slot", ID: 9999}, {Type: "part", ID: 9999}, {Type: "title", ID: 9999}, {Type: "file", ID: movie}, slotOf(movie)}
	for sub := range want {
		ask = append(ask, sub)
	}
	got, err := SubjectNames(ctx, s.Read(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Errorf("named %v, want %v", got, want)
	}
	for sub, name := range want {
		if got[sub].String() != name {
			t.Errorf("%v is named %q, want %q", sub, got[sub], name)
		}
	}
	if got[album].Album != "Atlas" || got[album].TitleID != artist {
		t.Errorf("album: %+v", got[album])
	}
}
