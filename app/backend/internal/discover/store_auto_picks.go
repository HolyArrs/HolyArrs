package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const (
	autoPicksGroup    = "this_app"
	autoPicksUserKey  = "auto_picks:user:"
	autoPicksStateKey = "auto_picks:state:"
)

// AutoPicksSettings holds one member's opt-in watch-gated auto-picks config.
type AutoPicksSettings struct {
	Enabled         bool    `json:"enabled"`
	MaxPerRun       int     `json:"max_per_run"`
	Kinds           string  `json:"kinds"`
	MinRating       float64 `json:"min_rating"`
	MinVotes        int     `json:"min_votes"`
	FirstSeasonOnly bool    `json:"first_season_only"`
	RequireNewWatch bool    `json:"require_new_watch"`
	EveryHours      int     `json:"every_hours"`
}

// AutoPicksState records a member's last auto-pick run and watch watermark.
// Stored separately from settings so updating settings never resets the gate.
type AutoPicksState struct {
	LastWatchAt   string `json:"last_watch_at,omitempty"`
	LastRunAt     string `json:"last_run_at,omitempty"`
	LastOutcome   string `json:"last_outcome,omitempty"`
	LastRequested int    `json:"last_requested,omitempty"`
	LastError     string `json:"last_error,omitempty"`
}

// AutoPicksView combines a member's settings and persisted run state.
type AutoPicksView struct {
	Settings AutoPicksSettings `json:"settings"`
	State    AutoPicksState    `json:"state"`
}

// DefaultAutoPicksSettings returns the safe, opt-in defaults for a member.
func DefaultAutoPicksSettings() AutoPicksSettings {
	return AutoPicksSettings{
		Enabled:         false,
		MaxPerRun:       2,
		Kinds:           "both",
		MinRating:       7.0,
		MinVotes:        100,
		FirstSeasonOnly: true,
		RequireNewWatch: true,
		EveryHours:      24,
	}
}

// Normalize clamps and fills defaults on s.
func (s AutoPicksSettings) Normalize() AutoPicksSettings {
	if s.MaxPerRun <= 0 {
		s.MaxPerRun = 2
	}
	if s.MaxPerRun > 10 {
		s.MaxPerRun = 10
	}
	switch s.Kinds {
	case "movie", "show", "both":
	default:
		s.Kinds = "both"
	}
	if s.MinRating < 0 {
		s.MinRating = 0
	}
	if s.MinRating > 10 {
		s.MinRating = 10
	}
	if s.MinVotes < 0 {
		s.MinVotes = 0
	}
	if s.EveryHours <= 0 {
		s.EveryHours = 24
	}
	if s.EveryHours > 168 {
		s.EveryHours = 168
	}
	return s
}

func loadAutoPicksSettings(ctx context.Context, q database.Querier, userID int64) (AutoPicksSettings, error) {
	def := DefaultAutoPicksSettings()
	raw := database.SettingOr(ctx, q, autoPicksGroup, autoPicksUserKey+strconv.FormatInt(userID, 10), "")
	if raw == "" {
		return def, nil
	}
	var got AutoPicksSettings
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return def, err
	}
	return got.Normalize(), nil
}

func saveAutoPicksSettings(ctx context.Context, s *database.Store, userID int64, cfg AutoPicksSettings, by domain.Actor, at time.Time) (AutoPicksSettings, error) {
	cfg = cfg.Normalize()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		return database.PutSetting(tx, autoPicksGroup, autoPicksUserKey+strconv.FormatInt(userID, 10), string(raw), by, at)
	})
	return cfg, err
}

func loadAutoPicksState(ctx context.Context, q database.Querier, userID int64) (AutoPicksState, error) {
	var st AutoPicksState
	raw := database.SettingOr(ctx, q, autoPicksGroup, autoPicksStateKey+strconv.FormatInt(userID, 10), "")
	if raw == "" {
		return st, nil
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return AutoPicksState{}, err
	}
	return st, nil
}

func saveAutoPicksState(ctx context.Context, s *database.Store, userID int64, st AutoPicksState, at time.Time) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		return database.PutSetting(tx, autoPicksGroup, autoPicksStateKey+strconv.FormatInt(userID, 10), string(raw), domain.System, at)
	})
}

// enabledAutoPicksUsers lists user IDs that have auto-picks settings stored.
func enabledAutoPicksUsers(ctx context.Context, q database.Lister) ([]int64, error) {
	var ids []int64
	err := database.EachSetting(ctx, q, autoPicksGroup, func(k, v string) {
		if !strings.HasPrefix(k, autoPicksUserKey) {
			return
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(k, autoPicksUserKey), 10, 64)
		if err != nil || id <= 0 {
			return
		}
		var cfg AutoPicksSettings
		if json.Unmarshal([]byte(v), &cfg) == nil && cfg.Enabled {
			ids = append(ids, id)
		}
	})
	return ids, err
}
