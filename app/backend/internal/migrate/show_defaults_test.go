package migrate

import (
	"context"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles"
)

// Bazarr's separate series default profile becomes the shows' own default
// languages, and undo puts shows back to following.
func TestBazarrSeriesProfileBecomesShowDefaults(t *testing.T) {
	l := newMoveLabWith(t, func(_, bazarr, _ *Snapshot) {
		bazarr.Subtitles.Profiles = []SubtitleProfile{
			{ID: 1, Name: "Films", Languages: []SubtitleLanguage{{Language: "en"}, {Language: "hr"}}},
			{ID: 2, Name: "Series", Languages: []SubtitleLanguage{{Language: "en"}}},
		}
		bazarr.Subtitles.Defaults = map[string]any{"movie_default_profile": int64(1), "serie_default_profile": int64(2)}
	})
	ctx := context.Background()
	mv := l.move(t, Choices{})
	got := subtitles.ReadSettings(ctx, l.st.Read())
	if len(got.Languages) != 2 || len(got.ShowLanguages) != 1 || got.ShowLanguages[0].Language != "en" {
		t.Fatalf("moved: %+v / %+v", got.Languages, got.ShowLanguages)
	}
	l.undo(t, mv.ID)
	if got = subtitles.ReadSettings(ctx, l.st.Read()); got.ShowLanguages != nil || len(got.Languages) != 0 {
		t.Fatalf("undone: %+v / %+v", got.Languages, got.ShowLanguages)
	}
}
