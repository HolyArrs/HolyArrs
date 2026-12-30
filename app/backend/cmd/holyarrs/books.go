package main

import (
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles"
)

// bookRows asks of the rows that only their own modules read whether they
// are of a book.
func bookRows() map[string]string {
	return map[string]string{
		"download": downloads.OfBookSQL,
		"release":  sources.ReleaseOfBookSQL,
		"report":   requests.ReportOfBookSQL,
		"subtitle": subtitles.OfBookSQL,
	}
}
