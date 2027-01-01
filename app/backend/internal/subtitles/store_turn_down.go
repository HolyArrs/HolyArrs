package subtitles

import (
	"context"
	"database/sql"
	"errors"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// takeFound takes the row of a subtitle that is about to be moved, or answers
// ErrNotBeside when another call has it already. The look is marked as made for
// no wish, so the File is looked at and searched later even when the search
// queued after the move is lost: beside one that runs already the queue drops it.
func (s *Service) takeFound(ctx context.Context, row Subtitle) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE subtitles SET state = 'replaced', updated_at = ? WHERE id = ? AND state = 'present'", database.FormatTime(now()), row.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, ErrNotBeside)
		}
		_, err = tx.ExecContext(ctx, "UPDATE subtitle_looks SET wish = '[]' WHERE file_id = ?", row.FileID)
		return err
	})
}

// giveBackFound puts back the row of a subtitle that could not be moved, unless
// a look has just made the file at rel a new one.
func (s *Service) giveBackFound(ctx context.Context, row Subtitle, rel string) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE subtitles SET state = 'present', updated_at = ? WHERE id = ? AND NOT EXISTS
			(SELECT 1 FROM subtitles WHERE file_id = ? AND place = 'beside' AND state = 'present' AND relative_path = ?)`, database.FormatTime(now()), row.ID, row.FileID, rel)
		return err
	})
}
