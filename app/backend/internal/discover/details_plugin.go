package discover

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// pluginDetails builds a details page for a Library title from what a
// plugin read on the owner's media server. Name and year come from the
// Library, never from the plugin, so naming and release matching stay put.
// Only a title the Library holds gets one; others fail as before.
func (h *Handlers) pluginDetails(ctx context.Context, kind, tmdbID string) (*metadata.Details, bool) {
	if h.PluginDetails == nil || h.Store == nil {
		return nil, false
	}
	f, found, err := mediafiles.TitleFactsByTMDB(ctx, h.Store.Read(), kind, tmdbID)
	if err != nil || !found {
		return nil, false
	}
	fb, ok := h.PluginDetails(ctx, kind, f.IDs)
	if !ok {
		return nil, false
	}
	d := &metadata.Details{
		DiscoverItem: metadata.DiscoverItem{TMDBID: tmdbID, Kind: kind, Name: f.Name, Year: f.Year, Overview: fb.Overview, Genres: fb.Genres},
		Tagline:      fb.Tagline, Rating: fb.Rating, RuntimeMinutes: fb.RuntimeMinutes, Score: fb.Score, Votes: fb.Votes, People: fb.People,
	}
	if d.Genres == nil {
		d.Genres = []string{}
	}
	return d, true
}
