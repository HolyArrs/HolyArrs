package alerts

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// summaryHour is the server's local hour from which the daily summary goes.
const summaryHour = 8

// summaryLines caps the names listed under each heading.
const summaryLines = 20

// RunSummary sends the daily summary until ctx ends.
func (s *Sender) RunSummary(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		jobs.Guard("alerts", func() {
			if err := s.Summary(ctx, time.Now()); err != nil {
				log.Printf("alerts: %s: %s", MomentSummary, redact(err.Error()))
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Summary tells, once a day from summaryHour, what was imported and what
// failed since the last one. A day with neither sends nothing.
func (s *Sender) Summary(ctx context.Context, now time.Time) error {
	if now.Hour() < summaryHour {
		return nil
	}
	db := s.Store.Read()
	as, err := listEnabled(ctx, db)
	if err != nil || !slices.ContainsFunc(as, func(a domain.Alert) bool { return slices.Contains(a.Moments, MomentSummary) }) {
		return err
	}
	since := now.Add(-24 * time.Hour)
	var v string
	if db.QueryRowContext(ctx, "SELECT value FROM settings WHERE grp = 'alerts' AND key = 'summary_sent'").Scan(&v) == nil {
		if last, err := time.Parse(time.RFC3339, v); err == nil {
			if last.In(now.Location()).Format(time.DateOnly) == now.Format(time.DateOnly) {
				return nil
			}
			if now.Sub(last) < 48*time.Hour {
				since = last
			}
		}
	}
	events, err := database.Select[domain.Event](ctx, s.Store.ReadEvents(), "events",
		"kind IN ('import_done', 'import_partly_done', 'download_failed', ?) AND at > ? AND at <= ? ORDER BY at, id",
		domain.EventNeedsDecision, database.FormatTime(since.UTC()), database.FormatTime(now.UTC()))
	if err != nil {
		return err
	}
	var in, failed tally
	for _, e := range events {
		name := e.Summary
		if e.TitleID != nil {
			_ = db.QueryRowContext(ctx, "SELECT name FROM titles WHERE id = ?", *e.TitleID).Scan(&name)
		}
		if e.Kind == "import_done" || e.Kind == "import_partly_done" {
			in.add(name)
		} else {
			failed.add(name)
		}
	}
	// Marked before sending: a summary that could not go is not sent over
	// and over; the Alert shows why.
	stamp := database.FormatTime(now)
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		const by = `{"kind":"system"}`
		_, err := tx.Exec(`INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('alerts', 'summary_sent', ?, ?, ?, ?, ?)
			ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			now.UTC().Format(time.RFC3339), stamp, by, stamp, by)
		return err
	})
	if err != nil || len(in.names)+len(failed.names) == 0 {
		return err
	}
	lang := s.lang(ctx)
	var parts []string
	if len(in.names) > 0 {
		parts = append(parts, say(lang, "summary_in")+"\n"+in.lines())
	}
	if len(failed.names) > 0 {
		parts = append(parts, say(lang, "summary_failed")+"\n"+failed.lines())
	}
	return s.Send(ctx, Message{lang: lang, Moment: MomentSummary, Text: strings.Join(parts, "\n\n"),
		Subject: say(lang, MomentSummary, "in", strconv.Itoa(len(in.names)), "failed", strconv.Itoa(len(failed.names)))})
}

// tally lists titles once each, with how often each came up.
type tally struct {
	names []string
	count map[string]int
}

func (t *tally) add(name string) {
	if t.count == nil {
		t.count = map[string]int{}
	}
	if t.count[name] == 0 {
		t.names = append(t.names, name)
	}
	t.count[name]++
}

func (t *tally) lines() string {
	var out []string
	for i, n := range t.names {
		if i == summaryLines {
			out = append(out, fmt.Sprintf("+ %d", len(t.names)-i))
			break
		}
		if t.count[n] > 1 {
			n += fmt.Sprintf(" ×%d", t.count[n])
		}
		out = append(out, n)
	}
	return strings.Join(out, "\n")
}
