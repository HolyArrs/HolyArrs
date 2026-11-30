package games

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// Searcher asks the Sources for a game (sources.Searcher).
type Searcher interface {
	SearchGames(ctx context.Context, q sources.GameQuery) (sources.GameAnswer, error)
}

// Sender sends a Release that belongs to no Library title and follows it
// (downloads.Manager).
type Sender interface {
	SendLoose(ctx context.Context, rel domain.Release, category string, skip map[string]bool) (domain.Downloader, string, error)
	LooseJob(ctx context.Context, downloaderID int64, id string) (domain.Downloader, downloads.Job, error)
	LooseContent(d domain.Downloader, j downloads.Job) (string, bool)
}

// Service is the Games module's logic. Search and Downloads are looked up on
// each use, as the program builds them after the routes.
type Service struct {
	Store     *database.Store
	Secrets   SecretStore
	Lookup    *Lookup
	Search    func() Searcher
	Downloads func() Sender
	// SourcesOn says the Sources part is on; off, only searches a person
	// starts run. Nil means on.
	SourcesOn func() bool
	Now       func() time.Time

	mu   sync.Mutex
	busy map[int64]bool
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// ErrBusy is a game already being searched or placed.
var ErrBusy = errors.New("that game is being searched already; try again in a moment")

// hold marks a game busy for one search; the func frees it.
func (s *Service) hold(id int64) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy == nil {
		s.busy = map[int64]bool{}
	}
	if s.busy[id] {
		return nil, false
	}
	s.busy[id] = true
	return func() {
		s.mu.Lock()
		delete(s.busy, id)
		s.mu.Unlock()
	}, true
}

// Find looks games up on IGDB or RAWG and marks the platforms each is kept for.
func (s *Service) Find(ctx context.Context, q string) ([]Found, error) {
	k, err := s.lookupKeys(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.Lookup.Search(ctx, k, q)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return []Found{}, nil
	}
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.SourceID
	}
	kept, err := keptFor(ctx, s.Store.Read(), found[0].Source, ids)
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].Kept = kept[found[i].SourceID]
		if found[i].Genres == nil {
			found[i].Genres = []string{}
		}
		if found[i].Platforms == nil {
			found[i].Platforms = []string{}
		}
	}
	return found, nil
}

// AddInput is a game to keep: its id on IGDB or RAWG and the platform.
type AddInput struct {
	Source     string `json:"source"`
	SourceID   string `json:"source_id"`
	Platform   string `json:"platform"`
	AutoSearch *bool  `json:"auto_search"`
	// SearchNow looks for it on the Sources at once and sends the best Release.
	SearchNow bool `json:"search_now"`
}

// Add keeps a game for one platform, with the details its service gives.
func (s *Service) Add(ctx context.Context, in AddInput) (Game, error) {
	st, err := s.readSettings(ctx)
	if err != nil {
		return Game{}, err
	}
	if in.Platform == "" {
		in.Platform = st.Platform
	}
	if _, ok := PlatformBySlug(in.Platform); !ok {
		return Game{}, fmt.Errorf("unknown platform %q", in.Platform)
	}
	k, err := s.keys(ctx, st)
	if err != nil {
		return Game{}, err
	}
	f, err := s.Lookup.Get(ctx, k, in.Source, strings.TrimSpace(in.SourceID))
	if err != nil {
		return Game{}, err
	}
	g := Game{Source: f.Source, SourceID: f.SourceID, Name: f.Name, Year: f.Year, Released: f.Released, Summary: f.Summary, CoverURL: f.CoverURL,
		Genres: f.Genres, Platforms: f.Platforms, Platform: in.Platform, State: StateWanted, AutoSearch: st.AutoSearch}
	if g.Genres == nil {
		g.Genres = []string{}
	}
	if g.Platforms == nil {
		g.Platforms = []string{}
	}
	if in.AutoSearch != nil {
		g.AutoSearch = *in.AutoSearch
	}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return insertGame(tx, &g, s.now()) }); err != nil {
		return Game{}, err
	}
	if in.SearchNow {
		go func(id int64) {
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if _, err := s.SearchGame(sctx, id, true, true); err != nil && !errors.Is(err, ErrBusy) {
				log.Printf("games: first search for %q: %v", g.Name, err)
			}
		}(g.ID)
	}
	return g, nil
}

// Refresh reads a game's details again from its service.
func (s *Service) Refresh(ctx context.Context, id int64) (Game, error) {
	g, err := getGame(ctx, s.Store.Read(), id)
	if err != nil {
		return g, err
	}
	k, err := s.lookupKeys(ctx)
	if err != nil {
		return g, err
	}
	f, err := s.Lookup.Get(ctx, k, g.Source, g.SourceID)
	if err != nil {
		return g, err
	}
	g.Name, g.Year, g.Released, g.Summary, g.CoverURL, g.Genres, g.Platforms = f.Name, f.Year, f.Released, f.Summary, f.CoverURL, f.Genres, f.Platforms
	if g.Genres == nil {
		g.Genres = []string{}
	}
	if g.Platforms == nil {
		g.Platforms = []string{}
	}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return updateDetails(tx, g, s.now()) }); err != nil {
		return g, err
	}
	return getGame(ctx, s.Store.Read(), id)
}

// GameView is a game with its downloads and kept Releases, for its page.
type GameView struct {
	Game
	PlatformLabel string     `json:"platform_label"`
	Downloads     []Download `json:"downloads"`
	Releases      []Release  `json:"releases"`
	Searching     bool       `json:"searching"`
}

// View reads a game for its page.
func (s *Service) View(ctx context.Context, id int64) (GameView, error) {
	g, err := getGame(ctx, s.Store.Read(), id)
	if err != nil {
		return GameView{}, err
	}
	v := GameView{Game: g}
	if p, ok := PlatformBySlug(g.Platform); ok {
		v.PlatformLabel = p.Label
	}
	if v.Downloads, err = gameDownloads(ctx, s.Store.Read(), id); err != nil {
		return v, err
	}
	if v.Releases, err = gameReleases(ctx, s.Store.Read(), id); err != nil {
		return v, err
	}
	s.mu.Lock()
	v.Searching = s.busy[id]
	s.mu.Unlock()
	return v, nil
}

// ListItem is one game on the Games page, with its newest download.
type ListItem struct {
	Game
	PlatformLabel string    `json:"platform_label"`
	Download      *Download `json:"download,omitempty"`
}

// List reads every kept game.
func (s *Service) List(ctx context.Context) ([]ListItem, error) {
	gs, err := listGames(ctx, s.Store.Read())
	if err != nil {
		return nil, err
	}
	latest, err := latestDownloads(ctx, s.Store.Read())
	if err != nil {
		return nil, err
	}
	out := make([]ListItem, 0, len(gs))
	for _, g := range gs {
		it := ListItem{Game: g}
		if p, ok := PlatformBySlug(g.Platform); ok {
			it.PlatformLabel = p.Label
		}
		if d, ok := latest[g.ID]; ok {
			it.Download = &d
		}
		out = append(out, it)
	}
	return out, nil
}

// SetAutoSearch turns a game's automatic search on or off.
func (s *Service) SetAutoSearch(ctx context.Context, id int64, on bool) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error { return setAutoSearch(tx, id, on, s.now()) })
}

// Remove forgets a game, its Releases and its download records. Files it
// placed stay where they are, and so does anything still in a Downloader.
func (s *Service) Remove(ctx context.Context, id int64) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error { return deleteGame(tx, id) })
}

// Wanted puts a game back to being looked for, as when its files are gone.
func (s *Service) Wanted(ctx context.Context, id int64) error {
	g, err := getGame(ctx, s.Store.Read(), id)
	if err != nil {
		return err
	}
	if g.State == StateDownloading {
		return errors.New("the game is downloading; wait for it to finish or fail")
	}
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		return setGameState(tx, id, StateWanted, "Looked for again.", s.now())
	})
}

// Outcome is what one search found and did.
type Outcome struct {
	Releases []Release `json:"releases"`
	Skipped  []string  `json:"skipped"`
	Asked    int       `json:"asked"`
	Answered int       `json:"answered"`
	Sent     *Download `json:"sent,omitempty"`
	Note     string    `json:"note"`
}

// SearchGame asks the Sources for a game, scores and keeps what they found,
// and with pick sends the best Release that passes when the game has no
// copy and nothing downloading.
func (s *Service) SearchGame(ctx context.Context, id int64, hand, pick bool) (Outcome, error) {
	free, ok := s.hold(id)
	if !ok {
		return Outcome{}, ErrBusy
	}
	defer free()
	g, err := getGame(ctx, s.Store.Read(), id)
	if err != nil {
		return Outcome{}, err
	}
	st, err := s.readSettings(ctx)
	if err != nil {
		return Outcome{}, err
	}
	var sr Searcher
	if s.Search != nil {
		sr = s.Search()
	}
	if sr == nil {
		return Outcome{}, errors.New("searching is not ready yet; try again in a moment")
	}
	p, _ := PlatformBySlug(g.Platform)
	ans, err := sr.SearchGames(ctx, sources.GameQuery{Name: g.Name, Categories: p.Categories, Sources: st.Sources, Hand: hand})
	now := s.now()
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return markSearched(tx, id, now) })
	if err != nil {
		_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return setGameNote(tx, id, "Search failed: "+err.Error(), now) })
		return Outcome{}, err
	}
	out := Outcome{Skipped: ans.Skipped, Asked: ans.Asked, Answered: ans.Answered}
	if out.Skipped == nil {
		out.Skipped = []string{}
	}
	rules := st.rules()
	found := make([]Release, 0, len(ans.Results))
	seen := map[string]bool{}
	for _, r := range ans.Results {
		key := fmt.Sprintf("%d\x00%s", r.SourceID, r.Name)
		if seen[key] || (r.Protocol != "torrent" && r.Protocol != "usenet") {
			continue
		}
		seen[key] = true
		v := Judge(g, Candidate{Name: r.Name, Protocol: r.Protocol, Size: r.Size, Seeders: r.Seeders}, rules)
		x := Release{GameID: id, SourceID: r.SourceID, SourceName: r.SourceName, Name: r.Name, LinkRef: r.LinkRef, InfoURL: r.InfoURL, Protocol: r.Protocol,
			Size: r.Size, Seeders: r.Seeders, Peers: r.Peers, InfoHash: r.InfoHash, Score: v.Score, Reasons: v.Reasons, Refused: v.Refused}
		if x.Reasons == nil {
			x.Reasons = []string{}
		}
		if !r.Published.IsZero() {
			t := r.Published.UTC()
			x.Published = &t
		}
		found = append(found, x)
	}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error { return saveReleases(tx, id, found, now) }); err != nil {
		return out, err
	}
	if out.Releases, err = gameReleases(ctx, s.Store.Read(), id); err != nil {
		return out, err
	}
	passing := slices.DeleteFunc(slices.Clone(out.Releases), func(x Release) bool { return x.Refused != "" || x.TurnedDown })
	out.Note = fmt.Sprintf("Found %d Releases, %d fit.", len(out.Releases), len(passing))
	if ans.Answered == 0 && ans.Asked > 0 {
		out.Note = "No Source answered: " + strings.Join(ans.Skipped, "; ")
	}
	g, _ = getGame(ctx, s.Store.Read(), id)
	if pick && g.State == StateWanted && len(passing) > 0 && passing[0].Score >= PickAt {
		d, err := s.send(ctx, g, passing[0], st)
		if err != nil {
			out.Note = "The best Release could not be sent: " + err.Error()
		} else {
			out.Sent = &d
			out.Note = "Sent " + d.ReleaseName + "."
		}
	} else if pick && g.State == StateWanted && len(passing) > 0 {
		out.Note += fmt.Sprintf(" The best scores %d; an automatic pick needs %d, so pick one by hand.", passing[0].Score, PickAt)
	}
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return setGameNote(tx, id, out.Note, s.now()) })
	return out, nil
}

// Pick sends one kept Release for its game, even one the score refused: a
// person decided.
func (s *Service) Pick(ctx context.Context, releaseID int64) (Download, error) {
	x, err := getRelease(ctx, s.Store.Read(), releaseID)
	if err != nil {
		return Download{}, err
	}
	g, err := getGame(ctx, s.Store.Read(), x.GameID)
	if err != nil {
		return Download{}, err
	}
	if g.State == StateDownloading {
		return Download{}, errors.New("the game is downloading already; wait for it, or remove that download in the Downloader first")
	}
	st, err := s.readSettings(ctx)
	if err != nil {
		return Download{}, err
	}
	d, err := s.send(ctx, g, x, st)
	if err != nil {
		return Download{}, err
	}
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error { return setGameNote(tx, g.ID, "Sent "+d.ReleaseName+".", s.now()) })
	return d, nil
}

// TurnDown keeps a Release from ever being picked for its game.
func (s *Service) TurnDown(ctx context.Context, releaseID int64) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error { return turnDownRelease(tx, releaseID) })
}

// send hands a Release to a Downloader and records the download; the game
// is downloading from then on.
func (s *Service) send(ctx context.Context, g Game, x Release, st Settings) (Download, error) {
	var dl Sender
	if s.Downloads != nil {
		dl = s.Downloads()
	}
	if dl == nil {
		return Download{}, errors.New("downloads are not ready yet; try again in a moment")
	}
	rel := domain.Release{SourceID: x.SourceID, Name: x.Name, LinkRef: x.LinkRef, Protocol: x.Protocol, Size: x.Size, Seeders: x.Seeders, Peers: x.Peers}
	if x.InfoHash != "" {
		h := x.InfoHash
		rel.InfoHash = &h
	}
	// The jobs other games wait on are never taken for this one.
	skip := map[string]bool{}
	if active, err := activeDownloads(ctx, s.Store.Read()); err == nil {
		for _, a := range active {
			skip[a.ExternalID] = true
		}
	}
	d, ext, err := dl.SendLoose(ctx, rel, st.Category, skip)
	if err != nil {
		return Download{}, err
	}
	rec := Download{GameID: g.ID, DownloaderID: d.ID, ExternalID: ext, ReleaseName: x.Name, Protocol: x.Protocol, Size: x.Size, Downloader: d.Name}
	err = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		if err := insertDownload(tx, &rec, s.now()); err != nil {
			return err
		}
		return setGameState(tx, g.ID, StateDownloading, "Sent "+x.Name+" to "+d.Name+".", s.now())
	})
	if err != nil {
		return Download{}, err
	}
	log.Printf("games: sent %q for %s (%s) to %s", x.Name, g.Name, g.Platform, d.Name)
	return rec, nil
}

// SearchPass searches the games that are due (wanted, searched
// automatically, not searched within the set hours), a few at a time.
func (s *Service) SearchPass(ctx context.Context) error {
	if s.SourcesOn != nil && !s.SourcesOn() {
		return nil
	}
	st, err := s.readSettings(ctx)
	if err != nil {
		return err
	}
	if !st.AutoSearch {
		return nil
	}
	due, err := dueGames(ctx, s.Store.Read(), s.now().Add(-time.Duration(st.SearchHours)*time.Hour), 5)
	if err != nil {
		return err
	}
	for _, g := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := s.SearchGame(ctx, g.ID, false, true); err != nil && !errors.Is(err, ErrBusy) {
			log.Printf("games: search for %q: %v", g.Name, err)
		}
	}
	return nil
}
