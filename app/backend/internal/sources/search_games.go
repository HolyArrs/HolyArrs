package sources

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// GameQuery is one game search: a text search by name in the given Torznab
// or Newznab categories. Sources limits the search to those Source ids;
// empty asks every Source that takes searches. Hand is a search a person
// started, which uses the Sources set for searches by hand.
type GameQuery struct {
	Name       string
	Categories []int
	Sources    []int64
	Hand       bool
}

// GameResult is one Release a game search found. LinkRef is the link with
// the Source's keys taken out, as Releases keep it; GrabLink puts them back.
type GameResult struct {
	SourceID   int64
	SourceName string
	Name       string
	LinkRef    string
	Protocol   string
	Size       int64
	Seeders    *int
	Peers      *int
	InfoHash   string
	Published  time.Time
	InfoURL    string
}

// GameAnswer is what a game search found, and which Sources could not be
// asked or failed (by name, with the reason).
type GameAnswer struct {
	Results  []GameResult
	Asked    int
	Answered int
	Skipped  []string
}

// ErrNoGameSources is a game search with no Source left to ask.
var ErrNoGameSources = errors.New("no Source can be searched for games: add a Torznab or Newznab Source (Jackett or Prowlarr) under Settings > Sources")

// SearchGames asks the Sources for a game by name. Games are not Library
// titles, so nothing is judged, stored or chosen here: the caller scores the
// results. Only Torznab and Newznab Sources are asked; feeds and built-in
// sites have no game categories. A failing Source is paused as for any
// other search.
func (s *Searcher) SearchGames(ctx context.Context, q GameQuery) (GameAnswer, error) {
	var out GameAnswer
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return out, ErrNothingToSearch
	}
	srcs, err := database.Select[domain.Source](ctx, s.Store.Read(), "sources", anyState+" ORDER BY priority, id")
	if err != nil {
		return out, err
	}
	now := time.Now().UTC()
	srcs = slices.DeleteFunc(srcs, func(src domain.Source) bool {
		if len(q.Sources) > 0 && !slices.Contains(q.Sources, src.ID) {
			return true
		}
		return !gameSource(src, q.Hand)
	})
	if len(srcs) == 0 {
		return out, ErrNoGameSources
	}
	for _, src := range srcs {
		if pausedNow(src, now) {
			why := "paused"
			if src.PauseReason != nil && *src.PauseReason != "" {
				why = *src.PauseReason
			}
			out.Skipped = append(out.Skipped, src.Name+": "+why)
			continue
		}
		out.Asked++
		cl, err := s.client(ctx, src)
		var items []Item
		if err == nil {
			items, _, err = cl.search(ctx, Query{Title: name, Game: true, Categories: gameCategories(src, q.Categories)})
		}
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			out.Skipped = append(out.Skipped, src.Name+": "+failWhy(err))
			// A Source that is down or limited rests as for any search; one that only
			// lacks a text search keeps serving movies and shows.
			var se *Error
			if !errors.Is(err, ErrNothingToSearch) && !(errors.As(err, &se) && se.Kind == KindBroken) {
				s.pause(ctx, src, err)
			}
			continue
		}
		out.Answered++
		s.recovered(ctx, src)
		keys := secretValues(cl.cfg)
		for _, it := range items {
			if it.Title == "" || it.Link == "" {
				continue
			}
			r := GameResult{SourceID: src.ID, SourceName: src.Name, Name: it.Title, LinkRef: cleanLink(it.Link, keys),
				Protocol: it.Protocol, Size: it.Size, Seeders: it.Seeders, Peers: it.Peers, InfoHash: it.InfoHash,
				Published: it.Published, InfoURL: hideKeys(it.InfoURL, keys)}
			if r.Protocol == "" {
				r.Protocol = src.Protocol
			}
			out.Results = append(out.Results, r)
		}
	}
	return out, nil
}

// gameSource says whether a Source may be asked for games: a Torznab or
// Newznab Source that is not turned off and is used for this kind of search.
func gameSource(src domain.Source, hand bool) bool {
	if src.State == "disabled" || src.Format == "rss" || src.Format == "site" || strings.HasPrefix(src.URL, "plugin://") {
		return false
	}
	if hand {
		return src.UseFor.HandSearch
	}
	return src.UseFor.AutoSearch
}

// gameCategories are the Source's own game categories when set (Settings >
// Sources, kind "game"), else the ones the search asks for.
func gameCategories(src domain.Source, asked []int) []int {
	if c := src.Categories["game"]; len(c) > 0 {
		return c
	}
	return asked
}
