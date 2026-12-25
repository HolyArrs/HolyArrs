package arrapi

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestAddOneSeries_TMDBFallback(t *testing.T) {
	r := newPinRig(t)
	h := &handler{Deps: Deps{Store: r.st}, side: "sonarr"}

	// Neither id present is rejected.
	_, f, err := h.addOneSeries(context.Background(), seriesIn{}, domain.System)
	if err != nil || f == nil || f.PropertyName != "TvdbId" || f.ErrorMessage != "send the show's TVDB or TMDB id" {
		t.Fatalf("missing ids: fail=%+v err=%v", f, err)
	}

	// A show already in the library with only a TMDB id is detected via the fallback.
	r.exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state, keep_up_to_date) VALUES (?, '{}', ?, '{}', 'show', 'TMDB Only Show', 'tmdb only show', '{"tmdb":"555"}', 'tmdb', 'by_hand', 'active', 1)`,
		pinStamp, pinStamp)
	_, f, err = h.addOneSeries(context.Background(), seriesIn{TmdbID: 555}, domain.System)
	if err != nil || f == nil || f.PropertyName != "TmdbId" || f.ErrorCode != "AlreadyInLibrary" || f.AttemptedValue != int64(555) {
		t.Fatalf("existing tmdb show: fail=%+v err=%v", f, err)
	}
}
