package arrapi

import (
	"context"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A search by name finds a show's name and little else, while Sonarr's
// answers carry the TVDB id and the seasons, and apps like Doplarr ask for
// a season straight from them. So a lookup by name reads each new result's
// details too.

const (
	lookupFresh  = 24 * time.Hour   // how long a kept answer spares the source
	lookupWait   = 15 * time.Second // an app waiting on a lookup gets what has come
	lookupAtOnce = 8
	lookupMost   = 25 // what a Discord menu can list; TheTVDB answers 50
)

// showSummarizer is a source that can give a show's ids and seasons in one
// request, without all of its details.
type showSummarizer interface {
	ShowSummary(ctx context.Context, id string) (metadata.Show, error)
}

// fillShows completes the search results at these places in list. A result
// whose details cannot be read stays as the search gave it.
func (h *handler) fillShows(ctx context.Context, list []metadata.Show, places []int) {
	ctx, cancel := context.WithTimeout(ctx, lookupWait)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, lookupAtOnce)
	for _, i := range places[:min(len(places), lookupMost)] {
		sh := &list[i]
		if sh.IDs[sh.Source] == "" || len(sh.Seasons) > 0 || len(sh.Episodes) > 0 {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if full, ok := h.showDetails(ctx, sem, sh.Source, sh.Source+":"+sh.IDs[sh.Source]); ok {
				mergeShow(sh, full)
			}
		}()
	}
	wg.Wait()
}

// showDetails is one result's details, kept for a day so that the same
// search does not ask the source again. Only asking the source takes one of
// sem's turns, so a kept answer does not wait behind slow reads.
func (h *handler) showDetails(ctx context.Context, sem chan struct{}, source, id string) (metadata.Show, bool) {
	key := "arrseries|" + id
	kept, have := metadata.LoadKept[metadata.Show](ctx, h.Store, key)
	if have && time.Since(kept.At) < lookupFresh {
		return kept.V, true
	}
	sem <- struct{}{}
	defer func() { <-sem }()
	p, err := h.Library.Shows.Get(source)
	if err != nil || ctx.Err() != nil {
		return kept.V, have
	}
	var full metadata.Show
	if s, ok := p.(showSummarizer); ok {
		full, err = s.ShowSummary(ctx, id)
	} else {
		full, err = p.Show(ctx, id)
	}
	if err != nil {
		return kept.V, have
	}
	// Only what a lookup answers is kept: the seasons, not every episode.
	seen := map[int]bool{}
	for _, se := range full.Seasons {
		seen[se.Number] = true
	}
	for _, e := range full.Episodes {
		if !seen[e.Season] {
			seen[e.Season] = true
			full.Seasons = append(full.Seasons, metadata.Season{Number: e.Season})
		}
	}
	full.Episodes, full.People, full.OtherNames = nil, nil, nil
	metadata.KeepOnDisk(ctx, h.Store, key, full)
	return full, true
}

// mergeShow puts the details onto a search result. The name and year stay
// as the search found them.
func mergeShow(sh *metadata.Show, full metadata.Show) {
	name, year, ids := sh.Name, sh.Year, sh.IDs
	for k, v := range full.IDs {
		if ids[k] == "" {
			ids[k] = v
		}
	}
	source, status, poster, backdrop, overview := sh.Source, sh.Status, sh.Poster, sh.Backdrop, sh.Overview
	*sh = full
	sh.Name, sh.Year, sh.IDs, sh.Source = name, year, ids, source
	if sh.Status == "" {
		sh.Status = status
	}
	if poster != "" {
		sh.Poster = poster
	}
	if backdrop != "" {
		sh.Backdrop = backdrop
	}
	if overview != "" {
		sh.Overview = overview
	}
}
