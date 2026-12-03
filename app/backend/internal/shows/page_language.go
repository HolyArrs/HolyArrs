package shows

import (
	"context"
	"net/http"
	"sort"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Library lists and History keep the English record (matching and file names
// use it) and show names in the language the page is shown in on the way out,
// as Explore does: kept texts for a title, TMDB season text for episodes.

// seasonNames is the page language's episode names of a trusted TMDB show,
// by TMDB season and episode number. A season TMDB cannot read keeps English.
func seasonNames(ctx context.Context, md metadata.Provider, tmdbID, lang string, seasons []int) map[[2]int]string {
	st, ok := metadata.SeasonTexterFor(ctx, md)
	if !ok || md == nil || lang == "en" || tmdbID == "" {
		return nil
	}
	out := map[[2]int]string{}
	for _, s := range seasons {
		texts, err := st.SeasonText(ctx, tmdbID, s, lang)
		if err != nil {
			continue
		}
		for n, x := range texts {
			if x.Name != "" {
				out[[2]int{s, n}] = x.Name
			}
		}
	}
	return out
}

// tmdbNumbers are an episode's own TMDB season and episode numbers: the
// chosen order's numbers differ only when TMDBSeason/TMDBEpisode say so.
func (v EpisodeView) tmdbNumbers() (int, int) {
	if v.TMDBSeason != nil && v.TMDBEpisode != nil {
		return *v.TMDBSeason, *v.TMDBEpisode
	}
	return v.Season, v.Episode
}

// localizeEpisodes puts listed episodes' names in the page language, on the
// views only; a show not on TMDB, or without text, keeps its names.
func localizeEpisodes(ctx context.Context, md metadata.Provider, r *http.Request, tmdbID string, vs []EpisodeView) {
	lang := metadata.TextLanguage(r)
	if lang == "en" || len(vs) == 0 {
		return
	}
	have := map[int]bool{}
	var seasons []int
	for _, v := range vs {
		if s, _ := v.tmdbNumbers(); !have[s] {
			have[s] = true
			seasons = append(seasons, s)
		}
	}
	sort.Ints(seasons)
	names := seasonNames(ctx, md, tmdbID, lang, seasons)
	for i := range vs {
		s, e := vs[i].tmdbNumbers()
		if n := names[[2]int{s, e}]; n != "" {
			vs[i].Name = n
		}
	}
}

// localizeTitles puts History's title names in the page language from the
// texts kept with each title's details; it never asks outside.
func (p *EventPage) localizeTitles(ctx context.Context, md metadata.Provider, lang string) {
	if lang == "en" || md == nil {
		return
	}
	x, ok := metadata.TexterFor(ctx, md)
	if !ok {
		return
	}
	for id, t := range p.titles {
		if t.tmdb == "" || t.source != "tmdb" || t.kind != "movie" && t.kind != "show" {
			continue
		}
		if k, kept := x.KeptText(ctx, t.kind, t.tmdb, lang); kept && k.Name != "" {
			t.name = k.Name
			p.titles[id] = t
		}
	}
}
