package shows

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// SeasonFollowsEpisode switches an episode's season on while any of its
// episodes is kept up to date and off when none is (HolyArrsDev), so a
// ticked episode on a show's page is looked for. See
// mediafiles.SeasonFollowsEpisodeTx.
func (s *Service) SeasonFollowsEpisode(ctx context.Context, itemID int64, by domain.Actor) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		return mediafiles.SeasonFollowsEpisodeTx(ctx, tx, itemID, database.FormatTime(s.Clock()), library.ActorText(by))
	})
}
