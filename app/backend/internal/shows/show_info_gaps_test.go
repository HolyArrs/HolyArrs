package shows

import (
	"database/sql"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Gaps counts aired episodes without a file whether or not they are kept up to date.
func TestTallyGapsIgnoresKeep(t *testing.T) {
	now := time.Now()
	past := sql.NullString{String: now.Add(-time.Hour).UTC().Format(database.TimeLayout), Valid: true}
	future := sql.NullString{String: now.Add(time.Hour).UTC().Format(database.TimeLayout), Valid: true}
	ss := &SeasonSummary{}
	ss.tally(past, "", false, string(mediafiles.SlotWanted), false, now)
	ss.tally(past, "", true, string(mediafiles.SlotWanted), false, now)
	ss.tally(future, "", false, string(mediafiles.SlotWanted), false, now)
	ss.tally(past, "", false, string(mediafiles.SlotInLibrary), true, now)
	if ss.Gaps != 2 || ss.Missing != 1 {
		t.Fatalf("gaps %d missing %d", ss.Gaps, ss.Missing)
	}
}
