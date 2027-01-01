package discover

import (
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// CalendarTitles reads the titles filter of the calendar: all (the
// default), movies, shows, music, or books (while the books switch is on).
func CalendarTitles(v string) (string, bool) {
	switch v {
	case "", library.CalendarAll:
		return library.CalendarAll, true
	case library.CalendarMovies, library.CalendarShows, library.CalendarMusic:
		return v, true
	case library.CalendarBooks:
		if startup.FeatureOn(startup.Books) {
			return v, true
		}
	}
	return "", false
}
