package main

import (
	"context"
	"log"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles"
)

// addBookWork adds the timed work of books: the details refresh and the
// release gates. While the books switch is off there is none, so nothing of
// it is listed with the other timed work.
func addBookWork(ctx context.Context, q *jobs.Queue, lib *library.Service, add func(jobs.Loop)) {
	if !startup.FeatureOn(startup.Books) {
		return
	}
	if err := q.AddSchedule(ctx, library.KindRefreshBooks, library.BooksRefreshEvery); err != nil {
		log.Printf("library: the timed refresh of books could not be added: %v", err)
	}
	add(jobs.Loop{Name: "book_gates", Label: "Book release gates", Every: time.Minute, Run: lib.BookGatesPass})
}

// wireBookFollows connects book release-gate opens and refresh passes to the
// requests service's follow notices and author/series auto-add sync.
func wireBookFollows(lib *library.Service, asks *requests.Service) {
	lib.OnBookGateOpened = asks.TellBookGateOpened
	lib.SyncBookFollows = asks.SyncBookFollows
}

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
