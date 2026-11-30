package discover

import (
	"context"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// waitingShowTTL is how long a followed show's episode list is kept, so the
// calendar does not ask the metadata source on every page open.
const waitingShowTTL = 6 * time.Hour

type waitingShow struct {
	at   time.Time
	show metadata.Show
	ok   bool
}

type waitingShows struct {
	mu sync.Mutex
	by map[string]waitingShow
}

func (c *waitingShows) get(ctx context.Context, src func(string) (metadata.ShowProvider, error), tmdb string) (metadata.Show, bool) {
	c.mu.Lock()
	w, hit := c.by[tmdb]
	c.mu.Unlock()
	if hit && time.Since(w.at) < waitingShowTTL {
		return w.show, w.ok
	}
	p, err := src("tmdb")
	if err != nil {
		return w.show, w.ok // keep an older answer when there is one
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	s, err := p.Show(cctx, "tmdb:"+tmdb)
	if err != nil {
		return w.show, w.ok
	}
	c.mu.Lock()
	if c.by == nil {
		c.by = map[string]waitingShow{}
	}
	c.by[tmdb] = waitingShow{at: time.Now(), show: s, ok: true}
	c.mu.Unlock()
	return s, true
}

// waitingEpisodes are the episodes in [from, to) of the shows the viewer
// follows that are not in the Library yet (the follow waits for the show to
// be added). They have no title or item id; the show's TMDB id names them.
func (h *Handlers) waitingEpisodes(ctx context.Context, from, to time.Time) []calendarRow {
	if h.ShowSource == nil {
		return nil
	}
	rows, err := h.Store.Read().QueryContext(ctx, `SELECT tmdb_id FROM tmdb_follows WHERE user_id = ? AND kind = 'show' ORDER BY created_at LIMIT 30`, viewer(ctx))
	if err != nil {
		return nil
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	var out []calendarRow
	for _, id := range ids {
		s, ok := h.waiting.get(ctx, h.ShowSource, id)
		if !ok {
			continue
		}
		year := s.Year
		for _, ep := range s.Episodes {
			if ep.AirDate == nil && ep.AirDay == "" {
				continue
			}
			e := library.CalendarEntry{Name: s.Name, Kind: "episode", TMDB: id, Poster: s.Poster, Backdrop: s.Backdrop,
				Season: intp(ep.Season), Episode: intp(ep.Number), EpisodeName: ep.Name, AirDay: ep.AirDay, Timed: ep.Timed,
				Runtime: ep.Runtime, Network: s.Network, Still: ep.Still}
			if year > 0 {
				e.Year = &year
			}
			if e.Runtime == 0 {
				e.Runtime = s.Runtime
			}
			if ep.Timed && ep.AirDate != nil {
				e.Date = ep.AirDate.UTC()
				if e.AirDay == "" {
					e.AirDay = e.Date.Format("2006-01-02")
				}
			} else {
				d, err := time.Parse("2006-01-02", e.AirDay)
				if err != nil {
					continue
				}
				e.Date = d
			}
			end := e.Date
			if !e.Timed {
				end = e.Date.AddDate(0, 0, 1)
			}
			if !e.Date.Before(to) || !end.After(from) {
				continue
			}
			out = append(out, calendarRow{CalendarEntry: e, Following: true})
		}
	}
	return out
}

func intp(n int) *int { return &n }
