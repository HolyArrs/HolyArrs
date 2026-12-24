package library

import (
	"context"
	"database/sql"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// endHeldEpisodes records a delete of some episodes or tracks that stopped
// part way. Each one whose file is already gone stops being kept up to date,
// so what was just deleted is not fetched again, and its Slot no longer says
// it is in the Library. The others keep their file and their choices, and the
// season or album keeps its own: the delete is not done, and trying it again
// plans what is left and ends the whole.
func (s *Service) endHeldEpisodes(ctx context.Context, titleID int64, held []RemoveFile, by domain.Actor) error {
	if len(held) == 0 {
		return nil
	}
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, h := range held {
			if err := mediafiles.EndFileTx(ctx, tx, h.FileID, s.now(), by); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.Publish("title", map[string]any{"id": titleID})
	return nil
}
