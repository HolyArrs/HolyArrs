package library

import (
	"context"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// calendarBooks lists each ebook and audiobook Version of Library books whose
// own release day falls in [from, to). Month-only or year-only dates are left
// out so every entry sits on its real release day.
func calendarBooks(ctx context.Context, db Reader, from, to time.Time) ([]CalendarEntry, error) {
	if !startup.FeatureOn(startup.Books) {
		return nil, nil
	}
	rows, err := mediafiles.BookCalendarRows(ctx, db)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := make([]CalendarEntry, 0, len(rows))
	for _, r := range rows {
		at, ok := bookCalendarDay(r.Version, r.Editions, r.ItemAirDate)
		if !ok || at.Before(from) || !at.Before(to) {
			continue
		}
		out = append(out, CalendarEntry{
			TitleID:      r.Title.ID,
			Name:         r.Title.Name,
			Year:         r.Title.Year,
			Kind:         r.Version.BookFormat,
			Date:         at,
			BookID:       r.Title.SourceIDs[mediafiles.BookIDKey],
			VersionID:    r.Version.ID,
			State:        r.SlotState,
			KeepUpToDate: r.Title.KeepUpToDate && r.Version.KeepUpToDate,
			Poster:       posterOf(r.Title),
			Genres:       r.Title.Genres,
			Authors:      r.Authors,
		})
	}
	return out, nil
}

// bookCalendarDay returns the day-precision UTC midnight release day of one
// book Version, matching BookOutAt's edition choice while skipping month-only,
// year-only, or undated fallback dates that have no day precision.
func bookCalendarDay(v mediafiles.Version, editions []mediafiles.BookEdition, first *time.Time) (time.Time, bool) {
	out := mediafiles.BookOutAt(v, editions, first)
	if out == nil {
		return time.Time{}, false
	}
	isDay := func(p *string) bool { return p == nil || *p == "" || *p == "day" }
	for _, e := range editions {
		if e.ReleaseDate == nil || !e.ReleaseDate.Equal(*out) {
			continue
		}
		if v.BookEditionID != nil && e.ID == *v.BookEditionID {
			if !isDay(e.ReleaseDatePrecision) {
				return time.Time{}, false
			}
			return out.UTC().Truncate(24 * time.Hour), true
		}
		if e.Format == v.BookFormat && e.DroppedAt == nil {
			if isDay(e.ReleaseDatePrecision) {
				return out.UTC().Truncate(24 * time.Hour), true
			}
			return time.Time{}, false
		}
	}
	// No matching edition carries this date: items.air_date loses precision for
	// year-only or month-only FirstPublished strings, so do not guess a day.
	return time.Time{}, false
}
