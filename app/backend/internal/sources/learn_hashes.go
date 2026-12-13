package sources

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const (
	learnMost   = 12
	learnAtOnce = 4
)

// learnBudget is the time all the link reads together may take.
var learnBudget = 10 * time.Second

// ErrLinkSlowDown is what LinkHash returns when the site answers 429. The words are the same as for any other refusal.
var ErrLinkSlowDown = errors.New("the Source refused the Release file")

// learnHashes finds the info hash of torrent listings that gave none, by reading their link, so the seeder check can ask trackers about them. The sites that invent seeder counts are often these. The listings with the highest claimed counts go first, at most learnMost of them, learnAtOnce at a time, within learnBudget in all. A private torrent, a link that fails, or one that is too slow is left alone and keeps the site's number. A Source whose listings state a seeding duty is private and none of its links is read. A Source found to be private is not read again until the app restarts, and one with a pick limit is never read. all is changed in place.
func (s *Searcher) learnHashes(ctx context.Context, all []found) { s.learnTier(ctx, all, nil) }

// learnTier is learnHashes for the listings want accepts (all of them when want is nil); the cap of learnMost counts only those.
func (s *Searcher) learnTier(ctx context.Context, all []found, want func(int) bool) {
	if s.LinkHash == nil {
		return
	}
	for _, f := range all {
		if f.item.Private {
			s.privateLinks.Store(linkSite(f.src), true)
		}
	}
	var todo []int
	for i, f := range all {
		// A Source with a pick limit counts every file read, and a private one's hash is of no use.
		if _, private := s.privateLinks.Load(linkSite(f.src)); private || f.src.Limits.GrabsPerWindow > 0 || builtInPrivate(f.src) {
			continue
		}
		if (want == nil || want(i)) && needsLinkRead(f) {
			todo = append(todo, i)
		}
	}
	claimed := func(i int) int {
		if p := all[i].item.Seeders; p != nil {
			return *p
		}
		return 0
	}
	sort.SliceStable(todo, func(a, b int) bool { return claimed(todo[a]) > claimed(todo[b]) })
	if len(todo) > learnMost {
		todo = todo[:learnMost]
	}
	if len(todo) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, learnBudget)
	defer cancel()
	sem := make(chan struct{}, learnAtOnce)
	// read reads one listing's link and says whether its Source may be asked for another.
	read := func(i int) bool {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return false
		}
		h, private, err := s.LinkHash(ctx, all[i].item.Link, all[i].src)
		if private {
			s.privateLinks.Store(linkSite(all[i].src), true)
		}
		if err != nil || private || len(h) != 40 {
			return !private && !errors.Is(err, ErrLinkSlowDown)
		}
		all[i].item.InfoHash = strings.ToLower(h)
		return true
	}
	bySource := map[int64][]int{}
	for _, i := range todo {
		bySource[all[i].src.ID] = append(bySource[all[i].src.ID], i)
	}
	var wg sync.WaitGroup
	for _, idx := range bySource {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// One link goes first: reading a file can count as a download on the site, and a private torrent or a 429 means the rest are not worth asking for.
			// A slow first link holds the others back only for a quarter of the budget.
			first := make(chan bool, 1)
			wg.Add(1)
			go func() {
				defer wg.Done()
				first <- read(idx[0])
			}()
			select {
			case more := <-first:
				if !more {
					return
				}
			case <-time.After(learnBudget / 4):
			}
			for _, i := range idx[1:] {
				wg.Add(1)
				go func() {
					defer wg.Done()
					read(i)
				}()
			}
		}()
	}
	wg.Wait()
}

// builtInPrivate says the Source is a built-in site known to be private, so none of its links is read.
func builtInPrivate(src domain.Source) bool {
	id := src.Extra[extraSiteKind]
	for _, s := range Sites {
		if id != "" && s.ID == id {
			return s.Private
		}
	}
	return false
}

// linkSite names a Source for the memory of private ones. A changed address is asked again.
func linkSite(src domain.Source) string { return strconv.FormatInt(src.ID, 10) + " " + src.URL }
