package main

import (
	"encoding/json"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A reported case (#989): the show details default is TVDB (as an import
// from the older apps sets it) but no TVDB key is saved. Search then found
// no shows at all: "Strike 2017", "tmdb:72748" and "tvdb:319742" showed only
// movies or nothing. Search falls back to TMDB for that default.

// route: GET /api/v1/shows/lookup
// route: GET /api/v1/search/suggest
func TestSearchFindsShowsWithKeylessTVDBDefault(t *testing.T) {
	t.Parallel()
	r := strikeRig(t)
	r.asks.Library.Shows["tvdb"] = &metadata.TVDB{} // no key: every call answers ErrNoTVDBKey
	r.owner.call("PUT", "/api/v1/settings/shows", `{"season_choice":"all","new_seasons":"all","episode_order":"aired","details_source":"tvdb","keep_specials":false,"episode_wait_minutes":0}`, 200)
	for _, term := range []string{"Strike+2017", "tmdb:72748", "tvdb:319742"} {
		var look struct {
			Shows []showResult `json:"shows"`
		}
		_ = json.Unmarshal(r.owner.call("GET", "/api/v1/shows/lookup?term="+term, "", 200), &look)
		if len(look.Shows) == 0 || look.Shows[0].Name != "Strike" {
			t.Errorf("show lookup %s: %+v", term, look.Shows)
		}
		got := suggestOf(t, r.owner.call("GET", "/api/v1/search/suggest?q="+term+"&kind=all", "", 200))
		if !hasRow(got, "show", "Strike", "72748") {
			t.Errorf("suggest %s: %+v", term, got.Items)
		}
	}
	// Asking for TVDB by name still says the key is missing.
	r.owner.call("GET", "/api/v1/shows/lookup?term=Strike&source=tvdb", "", 503)
}
