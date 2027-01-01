package alerts

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// How an email to one person went, as stored and as the plugin reads it.
const (
	mailSending = "sending"
	mailSent    = "sent"
	mailUnclear = "unclear" // handed over, but no answer: it may have arrived
	mailRefused = "refused"
	mailAgain   = "again"
)

const (
	pluginEmailsPerDay = 100
	pluginEmailKeep    = 40 * 24 * time.Hour
)

var errDayFull = errors.New("this plugin sent too many emails in the last 24 hours")

// claimEmail marks an email as being sent. A state other than "" means it
// must not go out: it did already, or it may have. The caller sends one email
// at a time, so a row still marked as being sent is from before a stop.
func claimEmail(ctx context.Context, s *database.Store, plugin, sendID, person string, now time.Time) (state string, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT state FROM plugin_email_sent WHERE plugin_id = ? AND send_id = ? AND person = ?", plugin, sendID, person).Scan(&state)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		switch state {
		case mailSent, mailUnclear:
			return nil
		case mailSending:
			state = mailUnclear
			return putEmailState(tx, plugin, sendID, person, mailUnclear, now)
		}
		state = ""
		if _, err := tx.Exec("DELETE FROM plugin_email_sent WHERE at < ?", database.FormatTime(now.Add(-pluginEmailKeep))); err != nil {
			return err
		}
		n, err := emailsToday(ctx, tx, plugin, now)
		if err != nil {
			return err
		}
		if n >= pluginEmailsPerDay {
			return errDayFull
		}
		return putEmailState(tx, plugin, sendID, person, mailSending, now)
	})
	return state, err
}

func putEmailState(tx *sql.Tx, plugin, sendID, person, state string, now time.Time) error {
	_, err := tx.Exec(`INSERT INTO plugin_email_sent (plugin_id, send_id, person, state, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (plugin_id, send_id, person) DO UPDATE SET state = excluded.state, at = excluded.at`, plugin, sendID, person, state, database.FormatTime(now))
	return err
}

// emailsToday counts the emails that reached someone, or may have, in the
// last 24 hours.
func emailsToday(ctx context.Context, q database.Querier, plugin string, now time.Time) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM plugin_email_sent WHERE plugin_id = ? AND at > ? AND state IN (?, ?, ?)",
		plugin, database.FormatTime(now.Add(-24*time.Hour)), mailSending, mailSent, mailUnclear).Scan(&n)
	return n, err
}
