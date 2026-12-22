package migrate

import (
	"errors"
	"fmt"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// movieRecord reads a movie by the TMDB id the old app kept. TMDB removes
// movies and merges duplicates, and the old app goes on listing the id it
// saw once, so when TMDB no longer knows the id the IMDb id the old app
// kept beside it is tried: it names the movie that survived a merge. An
// answer other than "no such movie" for either id (the server being away)
// is not proof the movie is gone, so it is returned as it is.
func (r *run) movieRecord(t *TitlePlan, tmdb string) (metadata.Movie, error) {
	m, err := r.m.Library.Metadata.Movie(r.ctx, "tmdb:"+tmdb)
	if err == nil || !errors.Is(err, metadata.ErrNotFound) {
		return m, wrapTMDB(tmdb, err)
	}
	if imdb := t.IDs["imdb"]; imdb != "" {
		byIMDb, e := r.m.Library.Metadata.Movie(r.ctx, "imdb:"+imdb)
		if e == nil {
			return byIMDb, nil
		}
		if !errors.Is(e, metadata.ErrNotFound) {
			return metadata.Movie{}, fmt.Errorf("IMDb %s: %w", imdb, e)
		}
	}
	return m, wrapTMDB(tmdb, err)
}

func wrapTMDB(tmdb string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("TMDB %s: %w", tmdb, err)
}

// goneMovie reports a movie TMDB no longer lists as left behind, with the
// reason, rather than as a failure: nothing here can add it, and a failed
// line would keep the old apps' keys for good.
func (r *run) goneMovie(it Item, t *TitlePlan) (string, string) {
	why := "TMDB has no movie with id " + strings.TrimPrefix(t.ID, "tmdb:")
	if t.IDs["imdb"] != "" {
		why += " or IMDb id " + t.IDs["imdb"]
	}
	why += " any more, so there is nothing to add; it stays in the old app"
	r.rep.NotMoved = append(r.rep.NotMoved, NotMoved{Group: GroupTitles, From: it.From, What: it.Name, Why: why})
	return ResSkipped, "left behind: " + why
}
