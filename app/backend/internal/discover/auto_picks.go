package discover

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediaservers"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

// AutoPicksResult summarizes one auto-picks pass for a single member.
type AutoPicksResult struct {
	Outcome   string         `json:"outcome"`
	Requested []string       `json:"requested,omitempty"`
	Skipped   int            `json:"skipped,omitempty"`
	Failed    int            `json:"failed,omitempty"`
	Error     string         `json:"error,omitempty"`
	State     AutoPicksState `json:"state"`
}

// RunAutoPicks evaluates one member's watch-gated auto-picks and submits up
// to MaxPerRun requests from their cached Explore top_picks row. When manual
// is true, the enabled flag, interval, and watch gate are bypassed.
func (h *Handlers) RunAutoPicks(ctx context.Context, userID int64, manual bool) (AutoPicksResult, error) {
	now := h.Explore.Now().UTC()
	db := h.Store.Read()
	cfg, err := loadAutoPicksSettings(ctx, db, userID)
	if err != nil {
		return AutoPicksResult{}, err
	}
	st, err := loadAutoPicksState(ctx, db, userID)
	if err != nil {
		return AutoPicksResult{}, err
	}
	if !cfg.Enabled && !manual {
		return AutoPicksResult{Outcome: "disabled", State: st}, nil
	}
	if !manual && cfg.EveryHours > 0 && st.LastRunAt != "" {
		if lastRun, err := time.Parse(time.RFC3339, st.LastRunAt); err == nil {
			if now.Sub(lastRun) < time.Duration(cfg.EveryHours)*time.Hour {
				return AutoPicksResult{Outcome: "skipped_not_due", State: st}, nil
			}
		}
	}
	latestWatch, hasWatch, err := mediaservers.LatestWatchedAt(ctx, db, userID)
	if err != nil {
		return AutoPicksResult{}, err
	}
	if cfg.RequireNewWatch && !manual {
		var prevWatch time.Time
		if st.LastWatchAt != "" {
			prevWatch, _ = time.Parse(time.RFC3339, st.LastWatchAt)
		}
		if !hasWatch || latestWatch.IsZero() || (!prevWatch.IsZero() && !latestWatch.After(prevWatch)) {
			st.LastRunAt = now.Format(time.RFC3339)
			st.LastOutcome = "skipped_no_new_watch"
			st.LastRequested = 0
			st.LastError = ""
			_ = saveAutoPicksState(ctx, h.Store, userID, st, now)
			return AutoPicksResult{Outcome: st.LastOutcome, State: st}, nil
		}
	}
	if h.Asks == nil {
		return AutoPicksResult{Outcome: "unavailable", State: st}, nil
	}
	person, err := requests.PersonForUser(ctx, db, userID)
	if err != nil {
		return AutoPicksResult{}, err
	}
	if person == nil {
		st.LastRunAt = now.Format(time.RFC3339)
		st.LastOutcome = "skipped_cannot_ask"
		st.LastRequested = 0
		st.LastError = ""
		_ = saveAutoPicksState(ctx, h.Store, userID, st, now)
		return AutoPicksResult{Outcome: st.LastOutcome, State: st}, nil
	}
	day := engine.Day(now)
	pool, _, err := h.Explore.ReadPool(ctx, userID, "all", day, false)
	if err != nil {
		return AutoPicksResult{}, err
	}
	if pool == nil {
		if pool, _, err = h.Explore.ReadPool(ctx, userID, "all", day, true); err != nil {
			return AutoPicksResult{}, err
		}
	}
	if pool == nil {
		st.LastRunAt = now.Format(time.RFC3339)
		st.LastOutcome = "skipped_no_pool"
		st.LastRequested = 0
		st.LastError = ""
		_ = saveAutoPicksState(ctx, h.Store, userID, st, now)
		return AutoPicksResult{Outcome: st.LastOutcome, State: st}, nil
	}
	candidates := topPickCandidates(*pool)
	if len(candidates) == 0 {
		st.LastRunAt = now.Format(time.RFC3339)
		st.LastOutcome = "skipped_no_candidates"
		st.LastRequested = 0
		st.LastError = ""
		if !latestWatch.IsZero() {
			st.LastWatchAt = latestWatch.Format(time.RFC3339)
		}
		_ = saveAutoPicksState(ctx, h.Store, userID, st, now)
		return AutoPicksResult{Outcome: st.LastOutcome, State: st}, nil
	}
	hides, err := hiddenFor(ctx, h.Store)
	if err != nil {
		return AutoPicksResult{}, err
	}
	res := AutoPicksResult{}
	var firstErr string
	for _, it := range candidates {
		if len(res.Requested) >= cfg.MaxPerRun {
			break
		}
		if !autoPickEligible(ctx, db, userID, cfg, hides, it) {
			res.Skipped++
			continue
		}
		var err error
		if it.Kind == "show" {
			var seasons []int
			if cfg.FirstSeasonOnly {
				seasons = []int{1}
			}
			_, err = h.Asks.AskShow(ctx, *person, "tmdb:"+it.TMDBID, seasons)
		} else {
			_, err = h.Asks.Ask(ctx, *person, it.TMDBID)
		}
		var in *requests.InLibraryError
		switch {
		case errors.As(err, &in), errors.Is(err, library.ErrNeverAdd), errors.Is(err, shows.ErrShowNeverAdd):
			res.Skipped++
		case err != nil:
			res.Failed++
			if firstErr == "" {
				firstErr = err.Error()
			}
		default:
			res.Requested = append(res.Requested, it.Name)
		}
	}
	st.LastRunAt = now.Format(time.RFC3339)
	st.LastRequested = len(res.Requested)
	st.LastError = firstErr
	switch {
	case len(res.Requested) > 0:
		st.LastOutcome = "requested"
		if !latestWatch.IsZero() {
			st.LastWatchAt = latestWatch.Format(time.RFC3339)
		}
	case res.Failed > 0:
		st.LastOutcome = "error"
		// Do not advance LastWatchAt on transient failure.
	default:
		st.LastOutcome = "skipped_no_candidates"
		if !latestWatch.IsZero() {
			st.LastWatchAt = latestWatch.Format(time.RFC3339)
		}
	}
	if err := saveAutoPicksState(ctx, h.Store, userID, st, now); err != nil {
		return res, err
	}
	res.Outcome = st.LastOutcome
	res.Error = firstErr
	res.State = st
	return res, nil
}

// StartAutoPicksLoop runs RunAutoPicksAll hourly until ctx is cancelled.
func (h *Handlers) StartAutoPicksLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.RunAutoPicksAll(ctx)
		}
	}
}

// RunAutoPicksAll runs one watch-gated pass for every opted-in member.
func (h *Handlers) RunAutoPicksAll(ctx context.Context) {
	ids, err := enabledAutoPicksUsers(ctx, h.Store.Read())
	if err != nil {
		log.Printf("auto_picks: list users: %v", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if res, err := h.RunAutoPicks(ctx, id, false); err != nil {
			log.Printf("auto_picks: user %d: %v", id, err)
		} else if len(res.Requested) > 0 {
			log.Printf("auto_picks: user %d requested %d title(s)", id, len(res.Requested))
		}
	}
}

func topPickCandidates(pool engine.Pool) []engine.Item {
	for _, r := range pool.Rows {
		if r.Type == engine.TypeTopPicks {
			return r.Items
		}
	}
	return nil
}

func autoPickEligible(ctx context.Context, db database.Querier, userID int64, cfg AutoPicksSettings, hides *hiddenSet, it engine.Item) bool {
	if it.TMDBID == "" || it.Owned || (it.Kind != "movie" && it.Kind != "show") {
		return false
	}
	if cfg.Kinds != "both" && cfg.Kinds != it.Kind {
		return false
	}
	if it.Vote < cfg.MinRating || it.Votes < cfg.MinVotes {
		return false
	}
	if hides != nil && hides.For(userID).hides(it.Kind, it.TMDBID, it.Genres) {
		return false
	}
	ids := map[string]string{"tmdb": it.TMDBID}
	if it.Kind == "show" {
		if id, err := library.ShowByIDs(ctx, db, ids); err != nil || id != 0 {
			return false
		}
		if on, err := library.ShowOnNeverAdd(ctx, db, ids); err != nil || on {
			return false
		}
	} else {
		if id, err := library.TitleByTMDB(ctx, db, it.TMDBID); err != nil || id != 0 {
			return false
		}
		if on, err := library.OnNeverAdd(ctx, db, it.TMDBID); err != nil || on {
			return false
		}
	}
	if asked, err := requests.HasAnyAskFor(ctx, db, it.Kind, ids); err != nil || asked {
		return false
	}
	return true
}
