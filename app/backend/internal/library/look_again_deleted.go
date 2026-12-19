package library

import (
	"context"
	"database/sql"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// lookAgainDeleted makes what a main File gone from disk filled wanted
// again, when the owner chose that for its kind (the old apps' behaviour
// with their "unmonitor deleted" switch off). Only a rescan calls it, after
// the mass-gone guard, so a dropped mount never starts downloads; a file
// deleted through HolyArrs already empties its Slots.
func (s *Service) lookAgainDeleted(ctx context.Context, lf mediafiles.LibraryFolder, f mediafiles.File, by domain.Actor) error {
	if f.Role != "main" || lf.Kind != "movie" && lf.Kind != "show" && lf.Kind != "music" {
		return nil
	}
	if lf.Kind == "music" {
		// Music has no deleted-file switch: an album kept up to date is
		// wanted again, one the owner stopped keeping is left alone.
		return s.lookAgainFree(ctx, f, by)
	}
	rules, err := importer.ReadFileRules(ctx, s.Store.Read())
	if err != nil {
		return err
	}
	if lf.Kind == "movie" && !rules.LookAgainDeletedMovies || lf.Kind == "show" && !rules.LookAgainDeletedEpisodes {
		return nil
	}
	return s.lookAgainFree(ctx, f, by)
}

func (s *Service) lookAgainFree(ctx context.Context, f mediafiles.File, by domain.Actor) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := mediafiles.LookAgainMissingTx(ctx, tx, f.ID, s.now(), by)
		return err
	})
}
