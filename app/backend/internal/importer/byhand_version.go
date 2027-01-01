package importer

import (
	"context"
	"database/sql"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// guessSlot puts the Slot of item on the guess: the main Version's, or, when
// its Quality Rules do not allow the file's quality and exactly one other
// Version's do, that one's. So a 4K copy goes to the 4K Version.
func (bt *byHandTitle) guessSlot(ctx context.Context, db *sql.DB, f *ByHandFile, item int64) {
	s, ok := bt.slots[item]
	if !ok || item == 0 {
		return
	}
	f.Guess.SlotID, f.Guess.HasFile = s.ID, s.FileID != nil
	vers, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ?", bt.t.ID)
	if err != nil || len(vers) < 2 || f.Quality == "" {
		return
	}
	var fits []int64
	for _, v := range vers {
		var pr mediafiles.PickRules
		if database.Get(ctx, db, "pick_rules", v.PickRulesID, &pr) != nil || !stepAllowed(pr.Body, f.Quality) {
			continue
		}
		if v.ID == bt.main {
			return
		}
		fits = append(fits, v.ID)
	}
	if len(fits) != 1 {
		return
	}
	var id int64
	var has bool
	if db.QueryRowContext(ctx, "SELECT id, file_id IS NOT NULL FROM slots WHERE version_id = ? AND item_id = ?", fits[0], item).Scan(&id, &has) == nil {
		f.Guess.VersionID, f.Guess.SlotID, f.Guess.HasFile = fits[0], id, has
	}
}
