package library

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// MainHandover is the Version that becomes main when a person removes the
// main one, or 0 when main stays: it holds a file, an old copy of it could
// not be put back, or the title has no other Version. The oldest Version
// holding a file takes over, else the oldest. The title page asks this too,
// so its menu and question match what removing does.
func MainHandover(ctx context.Context, q database.Lister, titleID int64) (int64, error) {
	holds, err := mediafiles.VersionHolds(ctx, q, titleID, importer.HoldingDir+"/")
	if err != nil {
		return 0, err
	}
	return handover(holds), nil
}

func handover(holds []mediafiles.VersionHold) int64 {
	var next int64
	filled := false
	for _, h := range holds {
		switch {
		case h.Main && (h.Present || h.Stuck):
			return 0
		case h.Main:
		case next == 0 || h.Present && !filled:
			next, filled = h.ID, h.Present
		}
	}
	return next
}
