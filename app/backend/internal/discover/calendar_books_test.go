package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

func TestCalendarBooksSeparateDaysFeedFollowsAndGates(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "db.sqlite"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	booksDir := filepath.Join(t.TempDir(), "books")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := database.Insert(tx, "users", &domain.User{Name: "Owner", Role: "owner", State: "active"}, domain.System); err != nil {
			return err
		}
		lf := &mediafiles.LibraryFolder{Kind: "book", Path: booksDir, Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		_, err := database.Insert(tx, "library_folders", lf, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)
	ebDay := today.AddDate(0, 0, 10)
	auDay := today.AddDate(0, 0, 35)
	ebStr, auStr := ebDay.Format("2006-01-02"), auDay.Format("2006-01-02")

	src := &stubBookSrc{
		books: map[string]metadata.Book{
			"bk-glass": {
				ID:             "bk-glass",
				Title:          "The Glass Harbour",
				FirstPublished: ebStr,
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Series:         []metadata.BookPlace{{ID: "se-tide", Name: "Tidewater Lamps", Position: "3", Main: true}},
				Editions: []metadata.BookEdition{
					{ID: "ed-eb", Format: "ebook", Published: ebStr},
					{ID: "ed-au", Format: "audiobook", Published: auStr},
				},
			},
			"bk-adult": {
				ID:             "bk-adult",
				Title:          "The Velvet Tide",
				FirstPublished: ebStr,
				Adult:          true,
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Editions: []metadata.BookEdition{
					{ID: "ed-ad-eb", Format: "ebook", Published: ebStr},
				},
			},
			"bk-year-only": {
				ID:             "bk-year-only",
				Title:          "Year Only Almanac",
				FirstPublished: today.Format("2006"),
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Editions: []metadata.BookEdition{
					{ID: "ed-yr-eb", Format: "ebook", Published: today.Format("2006")},
				},
			},
		},
	}
	lib := &library.Service{Store: st, Queue: jobs.New(st, jobs.Options{}), Books: src}
	if _, _, err := lib.AddBook(ctx, "holyarrs:bk-glass", library.BookAddOptions{
		Forms: []library.BookForm{{Format: "ebook"}, {Format: "audiobook"}},
	}, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.AddBook(ctx, "holyarrs:bk-adult", library.BookAddOptions{
		Forms: []library.BookForm{{Format: "ebook"}},
	}, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.AddBook(ctx, "holyarrs:bk-year-only", library.BookAddOptions{
		Forms: []library.BookForm{{Format: "ebook"}},
	}, domain.System); err != nil {
		t.Fatal(err)
	}

	// Follow the series as user 1 (no direct title follow) and verify Calendar marks The Glass Harbour as following.
	reqSvc := &requests.Service{Store: st, Library: lib}
	if _, err := reqSvc.FollowBookSet(ctx, requests.Person{UserID: 1, Name: "Owner"}, "series", "holyarrs:se-tide", requests.BookSetFollowInput{}); err != nil {
		t.Fatal(err)
	}

	view := metadata.View{}
	h := &Handlers{
		Store:  st,
		PartOn: func(parts.Part) bool { return true },
		KidMax: func(*http.Request) metadata.View { return view },
		AllowedTitleIDs: func(ctx context.Context, v metadata.View, ids []int64) (map[int64]bool, error) {
			return mediafiles.AllowedTitles(ctx, st.Read(), v, ids)
		},
	}

	// 1. Regular user sees ebook on ebDay and audiobook on auDay via titles=books.
	rec := httptest.NewRecorder()
	fromStr := today.Format("2006-01-02")
	toStr := today.AddDate(0, 0, 60).Format("2006-01-02")
	h.calendar(rec, httptest.NewRequest("GET", "/api/v1/calendar?titles=books&from="+fromStr+"&to="+toStr, nil))
	if rec.Code != 200 {
		t.Fatalf("calendar status %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Dates     []calendarRow `json:"dates"`
		MyFollows int           `json:"my_follows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var gotEb, gotAu bool
	for _, d := range body.Dates {
		if d.Name == "The Glass Harbour" && d.Kind == "ebook" && d.Date.Format("2006-01-02") == ebStr {
			gotEb = true
			if !d.Following {
				t.Fatalf("expected Glass Harbour ebook to be marked following via series follow")
			}
		}
		if d.Name == "The Glass Harbour" && d.Kind == "audiobook" && d.Date.Format("2006-01-02") == auStr {
			gotAu = true
			if !d.Following {
				t.Fatalf("expected Glass Harbour audiobook to be marked following via series follow")
			}
		}
	}
	if !gotEb || !gotAu {
		t.Fatalf("expected both ebook (%s) and audiobook (%s) on separate days, got %+v", ebStr, auStr, body.Dates)
	}
	if body.MyFollows < 1 {
		t.Fatalf("expected my_follows >= 1, got %d", body.MyFollows)
	}

	// 2. iCal feed contains both ebook and audiobook VEVENTs on their own dates.
	frec := httptest.NewRecorder()
	h.calendarFeed(frec, httptest.NewRequest("GET", "/api/v1/calendar.ics?titles=books", nil))
	if frec.Code != 200 {
		t.Fatalf("calendar.ics status %d: %s", frec.Code, frec.Body.String())
	}
	ics := frec.Body.String()
	if !strings.Contains(ics, "SUMMARY:The Glass Harbour (Ebook)") || !strings.Contains(ics, "DTSTART;VALUE=DATE:"+ebDay.Format("20060102")) {
		t.Fatalf("expected ebook VEVENT in ics:\n%s", ics)
	}
	if !strings.Contains(ics, "SUMMARY:The Glass Harbour (Audiobook)") || !strings.Contains(ics, "DTSTART;VALUE=DATE:"+auDay.Format("20060102")) {
		t.Fatalf("expected audiobook VEVENT in ics:\n%s", ics)
	}

	// 3. Kid account hides adult book (The Velvet Tide) but keeps The Glass Harbour.
	view = metadata.View{Max: "PG"}
	krec := httptest.NewRecorder()
	h.calendar(krec, httptest.NewRequest("GET", "/api/v1/calendar?titles=books&from="+fromStr+"&to="+toStr, nil))
	if strings.Contains(krec.Body.String(), "The Velvet Tide") || !strings.Contains(krec.Body.String(), "The Glass Harbour") {
		t.Fatalf("kid calendar should hide adult book and keep non-adult book: %s", krec.Body.String())
	}

	// 4. User with Books hidden gets zero book dates on Calendar and feed, and my_follows excludes book follows.
	view = metadata.View{Hidden: []string{"books"}}
	hrec := httptest.NewRecorder()
	h.calendar(hrec, httptest.NewRequest("GET", "/api/v1/calendar?titles=all&from="+fromStr+"&to="+toStr, nil))
	if strings.Contains(hrec.Body.String(), "The Glass Harbour") || !strings.Contains(hrec.Body.String(), `"my_follows":0`) {
		t.Fatalf("hidden books user should see no book dates and my_follows=0: %s", hrec.Body.String())
	}

	// 4b. Year-only book must NOT appear on a fabricated Dec 31 calendar day.
	view = metadata.View{}
	yrRec := httptest.NewRecorder()
	yr := today.Format("2006")
	h.calendar(yrRec, httptest.NewRequest("GET", "/api/v1/calendar?titles=books&from="+yr+"-12-01&to="+today.AddDate(1, 0, 0).Format("2006")+"-01-15", nil))
	if strings.Contains(yrRec.Body.String(), "Year Only Almanac") {
		t.Fatalf("year-only book leaked onto fabricated calendar day: %s", yrRec.Body.String())
	}

	// 5. With books switch off, titles=books is rejected and titles=all / feed emit zero books.
	t.Setenv("HOLYARRS_FLAGS", "")
	view = metadata.View{}
	offRec := httptest.NewRecorder()
	h.calendar(offRec, httptest.NewRequest("GET", "/api/v1/calendar?titles=books&from="+fromStr+"&to="+toStr, nil))
	if offRec.Code != 400 {
		t.Fatalf("expected 400 for titles=books when books is off, got %d", offRec.Code)
	}
	offFeed := httptest.NewRecorder()
	h.calendarFeed(offFeed, httptest.NewRequest("GET", "/api/v1/calendar.ics", nil))
	if strings.Contains(offFeed.Body.String(), "Glass Harbour") {
		t.Fatalf("calendar.ics leaked book while books switch is off:\n%s", offFeed.Body.String())
	}
}
