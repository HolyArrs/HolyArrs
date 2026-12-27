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
	lookupMost   = 20 // one page of search results
	// TheTVDB answers 50 results, and all installs share the metadata
	// server's small hourly allowance for it.
	lookupMostTVDB = 10
)

// showSummarizer is a source that can give a show's ids and seasons in one
// request, without all of its details.
type showSummarizer interface {
	ShowSummary(ctx context.Context, id string) (metadata.Show, error)
}

// fillShows completes the search results at these places in list, best match
// first, so when time runs out only the last ones miss their details. A
// result whose details cannot be read stays as the search gave it.
func (h *handler) fillShows(ctx context.Context, list []metadata.Show, places []int) {
	ctx, cancel := context.WithTimeout(ctx, lookupWait)
	defer cancel()
	var ask []*metadata.Show
	for n, i := range places {
		sh := &list[i]
		if n >= lookupMost || sh.Source == "tvdb" && n >= lookupMostTVDB {
			break
		}
		if sh.IDs[sh.Source] == "" || len(sh.Seasons) > 0 || len(sh.Episodes) > 0 {
			continue
		}
		kept, have := metadata.LoadKept[metadata.Show](ctx, h.Store, lookupKey(sh))
		if !have || time.Since(kept.At) >= lookupFresh {
			ask = append(ask, sh)
		}
		if have {
			mergeShow(sh, kept.V)
		}
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	turns := make(chan struct{}, lookupAtOnce)
	for _, sh := range ask {
		select {
		case turns <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			return
		}
		wg.Go(func() {
			defer func() { <-turns }()
			if full, ok := h.showDetails(ctx, sh); ok {
				mergeShow(sh, full)
			}
		})
	}
}

func lookupKey(sh *metadata.Show) string {
	return "arrseries|" + sh.Source + ":" + sh.IDs[sh.Source]
}

// showDetails asks the source for one result's details and keeps them, so
// that the same search does not ask again.
func (h *handler) showDetails(ctx context.Context, sh *metadata.Show) (metadata.Show, bool) {
	p, err := h.Library.Shows.Get(sh.Source)
	if err != nil {
		return metadata.Show{}, false
	}
	var full metadata.Show
	id := sh.Source + ":" + sh.IDs[sh.Source]
	if s, ok := p.(showSummarizer); ok {
		full, err = s.ShowSummary(ctx, id)
	} else {
		full, err = p.Show(ctx, id)
	}
	if err != nil {
		return metadata.Show{}, false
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
	metadata.KeepOnDisk(ctx, h.Store, lookupKey(sh), full)
	return full, true
}

// mergeShow puts the details onto a search result. The name and year stay
// as the search found them, but TheTVDB's search names a show in its original
// language and its details in English, the name the add uses.
func mergeShow(sh *metadata.Show, full metadata.Show) {
	name, year, ids := sh.Name, sh.Year, sh.IDs
	for k, v := range full.IDs {
		if ids[k] == "" {
			ids[k] = v
		}
	}
	if sh.Source == "tvdb" && full.Name != "" {
		name = full.Name
		if full.Overview != "" {
			sh.Overview = full.Overview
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
