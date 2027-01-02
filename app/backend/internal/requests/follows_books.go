package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/alerts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// ErrBadBookSetFollow says the requested author or book series could not be
// resolved or is invalid.
var ErrBadBookSetFollow = errors.New("unknown book author or series")

// BookSetFollowInput is what PUT /api/v1/books/{authors|series}/{id}/follow accepts.
type BookSetFollowInput struct {
	Formats          []string `json:"formats"`
	AutoAdd          *bool    `json:"auto_add,omitempty"`
	LibraryFolderID  int64    `json:"library_folder_id,omitempty"`
	EbookRulesID     int64    `json:"ebook_rules_id,omitempty"`
	AudiobookRulesID int64    `json:"audiobook_rules_id,omitempty"`
}

// BookSetFollow is the follow state of an author or book series for a viewer.
type BookSetFollow struct {
	Kind             string   `json:"kind"` // author or series
	SourceID         string   `json:"source_id"`
	Name             string   `json:"name"`
	Following        bool     `json:"following"`
	AutoAdd          bool     `json:"auto_add"`
	Formats          []string `json:"formats"`
	LibraryFolderID  int64    `json:"library_folder_id,omitempty"`
	EbookRulesID     int64    `json:"ebook_rules_id,omitempty"`
	AudiobookRulesID int64    `json:"audiobook_rules_id,omitempty"`
	FollowedAt       string   `json:"followed_at,omitempty"`
}

type bookSetFollowRow struct {
	id               int64
	userID           int64
	kind             string
	sourceID         string
	name             string
	autoAdd          bool
	formats          []string
	libraryFolderID  int64
	ebookRulesID     int64
	audiobookRulesID int64
	createdAt        string
}

func cleanBookID(raw string) string {
	_, id := mediafiles.SplitBookRef(raw)
	return id
}

func cleanBookFormats(in []string) []string {
	out := make([]string, 0, 2)
	for _, f := range in {
		f = strings.ToLower(strings.TrimSpace(f))
		if (f == mediafiles.BookEbook || f == mediafiles.BookAudiobook) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return []string{mediafiles.BookEbook, mediafiles.BookAudiobook}
	}
	return out
}

func decodeBookFormats(raw string) []string {
	var fs []string
	if err := json.Unmarshal([]byte(raw), &fs); err != nil {
		return []string{mediafiles.BookEbook, mediafiles.BookAudiobook}
	}
	return cleanBookFormats(fs)
}

// resolveBookSet turns a route {id} (numeric DB row id, "holyarrs:<id>", or raw
// metadata id) into its canonical metadata source_id and display name.
func (s *Service) resolveBookSet(ctx context.Context, kind, rawID string) (sourceID, name string, err error) {
	isSeries := kind == "series"
	rawID = strings.TrimSpace(rawID)
	if rawID == "" {
		return "", "", ErrBadBookSetFollow
	}
	if rowID, parseErr := strconv.ParseInt(rawID, 10, 64); parseErr == nil && rowID > 0 {
		src, nm, dbErr := mediafiles.BookSetSourceID(ctx, s.Store.Read(), isSeries, rowID)
		if dbErr != nil {
			if errors.Is(dbErr, database.ErrNotFound) {
				return "", "", ErrBadBookSetFollow
			}
			return "", "", dbErr
		}
		if src == "" {
			return "local:" + rawID, nm, nil
		}
		return src, nm, nil
	}
	site, src := mediafiles.SplitBookRef(rawID)
	if !metadata.ValidBookID(src) {
		return "", "", ErrBadBookSetFollow
	}
	if s.Library != nil && s.Library.Books != nil {
		if set, setErr := s.Library.BookSetOf(ctx, isSeries, site+":"+src, nil); setErr == nil {
			if id := cleanBookID(set.ID); id != "" && metadata.ValidBookID(id) {
				src = id
			}
			name = set.Name
		}
	}
	return src, name, nil
}

// FollowBookID follows a book by its metadata id. If the book is already in
// the Library, the follow goes on its Library title; otherwise it is stored in
// book_follows until the book lands.
func (s *Service) FollowBookID(ctx context.Context, p Person, rawID string) (int64, error) {
	if !startup.FeatureOn(startup.Books) {
		return 0, ErrNotFollowable
	}
	if err := partHidden(p, "book"); err != nil {
		return 0, err
	}
	bid := cleanBookID(rawID)
	if !metadata.ValidBookID(bid) {
		return 0, ErrNotFollowable
	}
	if tid, err := mediafiles.BookByIDs(ctx, s.Store.Read(), 0, []string{bid}, nil); err != nil {
		return 0, err
	} else if tid > 0 {
		return tid, s.Follow(ctx, p, tid)
	}
	name := ""
	if s.Library != nil && s.Library.Books != nil {
		site, id := mediafiles.SplitBookRef(rawID)
		b, err := s.Library.LookupBook(ctx, site+":"+id)
		if err != nil {
			return 0, err
		}
		if p.MaxRating != "" && b.Adult {
			return 0, overLimit(p, "book", "adult")
		}
		name = b.Title
		if b.ID != "" {
			bid = b.ID
		}
	}
	now := database.FormatTime(s.now())
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(upsertBookFollowSQL, p.UserID, bid, name, now)
		return err
	})
	return 0, err
}

// UnfollowBookID stops a person's follow of a book by its metadata id (and its
// Library title if present).
func (s *Service) UnfollowBookID(ctx context.Context, userID int64, rawID string) error {
	bid := cleanBookID(rawID)
	if !metadata.ValidBookID(bid) {
		return ErrNotFollowable
	}
	if tid, err := mediafiles.BookByIDs(ctx, s.Store.Read(), 0, []string{bid}, nil); err == nil && tid > 0 {
		if err := s.Unfollow(ctx, userID, tid); err != nil {
			return err
		}
	}
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(deleteBookFollowSQL, userID, bid)
		return err
	})
}

// BookAllowedFor reports whether a viewer with an age-rating limit may view
// the follow state of book rawID. Unknown or adult books are hidden.
func (s *Service) BookAllowedFor(ctx context.Context, p Person, rawID string) bool {
	if p.MaxRating == "" {
		return true
	}
	bid := cleanBookID(rawID)
	if !metadata.ValidBookID(bid) {
		return false
	}
	if tid, err := mediafiles.BookByIDs(ctx, s.Store.Read(), 0, []string{bid}, nil); err == nil && tid > 0 {
		var t mediafiles.Title
		if database.Get(ctx, s.Store.Read(), "titles", tid, &t) == nil {
			return metadata.RatingAllows(p.MaxRating, t.Kind, t.Rating)
		}
	}
	if s.Library != nil && s.Library.Books != nil {
		site, id := mediafiles.SplitBookRef(rawID)
		b, err := s.Library.LookupBook(ctx, site+":"+id)
		return err == nil && !b.Adult
	}
	return false
}

// IsFollowingBookID reports whether userID follows the book (either in Library
// or via book_follows).
func (s *Service) IsFollowingBookID(ctx context.Context, userID int64, rawID string) (bool, error) {
	bid := cleanBookID(rawID)
	if !metadata.ValidBookID(bid) {
		return false, ErrNotFollowable
	}
	if tid, err := mediafiles.BookByIDs(ctx, s.Store.Read(), 0, []string{bid}, nil); err == nil && tid > 0 {
		if on, err := s.IsFollowing(ctx, userID, tid); err != nil || on {
			return on, err
		}
	}
	var n int
	err := s.Store.Read().QueryRowContext(ctx, hasBookFollowSQL, userID, bid).Scan(&n)
	return n > 0, err
}

// BookSetFollowState reads a viewer's follow state for an author or book series.
func (s *Service) BookSetFollowState(ctx context.Context, userID int64, kind, rawID string) (BookSetFollow, error) {
	if kind != "author" && kind != "series" {
		return BookSetFollow{}, ErrBadBookSetFollow
	}
	src, name, err := s.resolveBookSet(ctx, kind, rawID)
	if err != nil {
		return BookSetFollow{}, err
	}
	out := BookSetFollow{Kind: kind, SourceID: src, Name: name, Formats: []string{mediafiles.BookEbook, mediafiles.BookAudiobook}}
	var autoInt int
	var rawForms string
	err = s.Store.Read().QueryRowContext(ctx, getBookSetFollowSQL, userID, kind, src).Scan(
		&out.Kind, &out.SourceID, &out.Name, &autoInt, &rawForms,
		&out.LibraryFolderID, &out.EbookRulesID, &out.AudiobookRulesID, &out.FollowedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return BookSetFollow{}, err
	}
	out.Following = true
	out.AutoAdd = autoInt != 0
	out.Formats = decodeBookFormats(rawForms)
	if out.Name == "" {
		out.Name = name
	}
	return out, nil
}

// FollowBookSet starts or updates a follow on a book author or book series.
// Owners and managers (ManageLibrary) may choose forms and auto-add new or
// unreleased books once; members always have auto_add = false and only get
// Calendar dates and release-open notices.
func (s *Service) FollowBookSet(ctx context.Context, p Person, kind, rawID string, in BookSetFollowInput) (BookSetFollow, error) {
	if !startup.FeatureOn(startup.Books) {
		return BookSetFollow{}, ErrNotFollowable
	}
	if kind != "author" && kind != "series" {
		return BookSetFollow{}, ErrBadBookSetFollow
	}
	if err := partHidden(p, "book"); err != nil {
		return BookSetFollow{}, err
	}
	src, name, err := s.resolveBookSet(ctx, kind, rawID)
	if err != nil {
		return BookSetFollow{}, err
	}
	autoAdd := false
	if p.ManageLibrary {
		autoAdd = true
		if in.AutoAdd != nil {
			autoAdd = *in.AutoAdd
		}
	}
	formats := cleanBookFormats(in.Formats)
	rawForms, _ := json.Marshal(formats)
	autoInt := 0
	if autoAdd {
		autoInt = 1
	}
	var folderID, ebookRulesID, audioRulesID int64
	if autoAdd {
		folderID, ebookRulesID, audioRulesID = in.LibraryFolderID, in.EbookRulesID, in.AudiobookRulesID
	}
	now := database.FormatTime(s.now())
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(upsertBookSetFollowSQL, p.UserID, kind, src, name, autoInt, string(rawForms), folderID, ebookRulesID, audioRulesID, now)
		return err
	})
	if err != nil {
		return BookSetFollow{}, err
	}
	if autoAdd {
		row := bookSetFollowRow{
			userID:           p.UserID,
			kind:             kind,
			sourceID:         src,
			name:             name,
			autoAdd:          true,
			formats:          formats,
			libraryFolderID:  folderID,
			ebookRulesID:     ebookRulesID,
			audiobookRulesID: audioRulesID,
		}
		if _, syncErr := s.syncOneBookSetFollow(ctx, row); syncErr != nil {
			log.Printf("requests: book %s follow sync (%s): %v", kind, src, syncErr)
		}
	}
	return s.BookSetFollowState(ctx, p.UserID, kind, rawID)
}

// UnfollowBookSet stops following a book author or book series. Deletes by both
// the resolved canonical id and the raw cleaned id so follows survive metadata
// merges cleanly.
func (s *Service) UnfollowBookSet(ctx context.Context, userID int64, kind, rawID string) error {
	if kind != "author" && kind != "series" {
		return ErrBadBookSetFollow
	}
	src, _, err := s.resolveBookSet(ctx, kind, rawID)
	if err != nil {
		return err
	}
	rawClean := cleanBookID(rawID)
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(deleteBookSetFollowSQL, userID, kind, src); err != nil {
			return err
		}
		if rawClean != "" && rawClean != src {
			if _, err := tx.Exec(deleteBookSetFollowSQL, userID, kind, rawClean); err != nil {
				return err
			}
		}
		return nil
	})
}

// FindBookAuthorFollow reports whether userID already follows an author by
// sourceID or name, returning the row id and saved formats.
func FindBookAuthorFollow(ctx context.Context, q database.Querier, userID int64, sourceID, name string) (id int64, formats []string, found bool, err error) {
	src := cleanBookID(sourceID)
	var rawForms string
	if src != "" {
		err = q.QueryRowContext(ctx, findBookAuthorFollowBySrcSQL, userID, src).Scan(&id, &rawForms)
		if err == nil {
			return id, decodeBookFormats(rawForms), true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, false, err
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		err = q.QueryRowContext(ctx, findBookAuthorFollowByNameSQL, userID, name).Scan(&id, &rawForms)
		if err == nil {
			return id, decodeBookFormats(rawForms), true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, false, err
		}
	}
	return 0, nil, false, nil
}

// AddBookAuthorFollowTx inserts an author follow row inside tx for an import
// move and returns its id and created_at fingerprint.
func AddBookAuthorFollowTx(tx *sql.Tx, userID int64, sourceID, name string, formats []string, autoAdd bool, now time.Time) (id int64, fp string, err error) {
	src := cleanBookID(sourceID)
	if src == "" {
		return 0, "", ErrBadBookSetFollow
	}
	forms := cleanBookFormats(formats)
	rawForms, _ := json.Marshal(forms)
	autoInt := 0
	if autoAdd {
		autoInt = 1
	}
	ts := database.FormatTime(now)
	res, err := tx.Exec(insertBookAuthorFollowMoveSQL, userID, src, strings.TrimSpace(name), autoInt, string(rawForms), ts)
	if err != nil {
		return 0, "", err
	}
	id, err = res.LastInsertId()
	return id, ts + "\x1f" + src, err
}

// DeleteBookAuthorFollowByMark removes an imported author follow row when its
// created_at + source_id fingerprint still matches.
func DeleteBookAuthorFollowByMark(ctx context.Context, st *database.Store, id int64, fp string) (removed, gone, replaced bool, err error) {
	var cur string
	err = st.Read().QueryRowContext(ctx, bookAuthorFollowMarkSQL, id).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return false, true, false, nil
	}
	if err != nil {
		return false, false, false, err
	}
	if cur != fp {
		return false, false, true, nil
	}
	var n int64
	err = st.Write(ctx, func(tx *sql.Tx) error {
		res, e := tx.Exec(deleteBookAuthorFollowSQL, id, fp)
		if e != nil {
			return e
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n > 0, false, n == 0 && err == nil, err
}

// SyncBookFollows checks every manager follow of an author or book series with
// auto_add enabled and adds missing/unreleased books once with the chosen forms,
// skipping books already in the Library, removed, or on Never-add.
func (s *Service) SyncBookFollows(ctx context.Context) (int, error) {
	if !startup.FeatureOn(startup.Books) || s.Library == nil || s.Library.Books == nil {
		return 0, nil
	}
	rows, err := s.Store.Read().QueryContext(ctx, autoAddBookSetFollowsSQL)
	if err != nil {
		return 0, err
	}
	var list []bookSetFollowRow
	for rows.Next() {
		var r bookSetFollowRow
		var autoInt int
		var rawForms string
		if err := rows.Scan(&r.id, &r.userID, &r.kind, &r.sourceID, &r.name, &autoInt, &rawForms, &r.libraryFolderID, &r.ebookRulesID, &r.audiobookRulesID, &r.createdAt); err != nil {
			_ = rows.Close()
			return 0, err
		}
		r.autoAdd = autoInt != 0
		r.formats = decodeBookFormats(rawForms)
		list = append(list, r)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	added := 0
	for _, r := range list {
		if ctx.Err() != nil {
			return added, ctx.Err()
		}
		n, err := s.syncOneBookSetFollow(ctx, r)
		if err != nil {
			log.Printf("requests: book %s follow sync (%s): %v", r.kind, r.sourceID, err)
			continue
		}
		added += n
	}
	return added, nil
}

func (s *Service) syncOneBookSetFollow(ctx context.Context, r bookSetFollowRow) (int, error) {
	if !startup.FeatureOn(startup.Books) || !r.autoAdd || s.Library == nil || s.Library.Books == nil {
		return 0, nil
	}
	if strings.HasPrefix(r.sourceID, "local:") {
		return 0, nil
	}
	site, srcID := mediafiles.SplitBookRef(r.sourceID)
	set, err := s.Library.BookSetOf(ctx, r.kind == "series", site+":"+srcID, nil)
	if err != nil {
		return 0, err
	}
	why := "author_follow"
	if r.kind == "series" {
		why = "series_follow"
	}
	added := 0
	seen := map[string]bool{}
	for _, g := range set.Groups {
		for _, b := range g.Books {
			if b.TitleID > 0 {
				continue
			}
			bid := cleanBookID(b.ID)
			if bid == "" || seen[bid] {
				continue
			}
			seen[bid] = true
			skip, err := mediafiles.BookAlreadyOrSkipped(ctx, s.Store.Read(), bid)
			if err != nil {
				return added, err
			}
			if skip {
				continue
			}
			chosen := pickBookFollowForms(r.formats, b.Forms)
			if len(chosen) == 0 {
				continue
			}
			forms := make([]library.BookForm, 0, len(chosen))
			for _, f := range chosen {
				bf := library.BookForm{Format: f}
				if f == mediafiles.BookEbook && r.ebookRulesID > 0 {
					bf.PickRulesID = r.ebookRulesID
				} else if f == mediafiles.BookAudiobook && r.audiobookRulesID > 0 {
					bf.PickRulesID = r.audiobookRulesID
				}
				forms = append(forms, bf)
			}
			keep := true
			opt := library.BookAddOptions{
				Forms:           forms,
				LibraryFolderID: r.libraryFolderID,
				KeepUpToDate:    &keep,
				ReleaseGate:     library.GateReleased,
				WhyAdded:        why,
			}
			if _, _, err := s.Library.AddBook(ctx, b.ID, opt, domain.System); err != nil {
				var dup *library.BookAlreadyAddedError
				if errors.As(err, &dup) || errors.Is(err, library.ErrBookNeverAdd) {
					continue
				}
				log.Printf("requests: follow add book %s (%s): %v", b.Name, b.ID, err)
				continue
			}
			added++
		}
	}
	return added, nil
}

func pickBookFollowForms(wanted, available []string) []string {
	if len(available) == 0 {
		return cleanBookFormats(wanted)
	}
	out := make([]string, 0, len(wanted))
	for _, f := range wanted {
		if slices.Contains(available, f) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// TellBookGateOpened notifies followers of a book, its authors, or its book
// series once when one of its forms (ebook or audiobook) opens on its release
// day. Safe to call repeatedly; book_gate_notices guarantees at-most-once
// delivery per (title_id, book_format, user_id). Kid age-rating limits and
// hidden Books are enforced so restricted accounts never receive blocked notices.
func (s *Service) TellBookGateOpened(ctx context.Context, titleID int64, format string) {
	if !startup.FeatureOn(startup.Books) || (format != mediafiles.BookEbook && format != mediafiles.BookAudiobook) {
		return
	}
	db := s.Store.Read()
	bookID, titleName, titleRating, authors, series, err := mediafiles.BookTitleSourceIDs(ctx, db, titleID)
	if err != nil {
		return
	}
	peopleByID := map[int64]person{}
	collect := func(query string, args ...any) {
		rows, qerr := db.QueryContext(ctx, query, args...)
		if qerr != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var p person
			var maxRating, hiddenJSON string
			if rows.Scan(&p.ID, &p.Name, &p.Email, &p.DiscordID, &p.PushoverKey, &maxRating, &hiddenJSON) == nil {
				var hidden []string
				_ = json.Unmarshal([]byte(hiddenJSON), &hidden)
				if !(metadata.View{Max: maxRating, Hidden: hidden}).Allows("book", titleRating) {
					continue
				}
				p.Name = strings.TrimSpace(p.Name)
				peopleByID[p.ID] = p
			}
		}
	}
	collect(bookFollowersByTitleSQL, titleID)
	if bookID != "" {
		collect(bookFollowersByBookIDSQL, bookID)
	}
	for _, aid := range authors {
		collect(bookFollowersBySetSQL, "author", aid)
	}
	for _, sid := range series {
		collect(bookFollowersBySetSQL, "series", sid)
	}
	if len(peopleByID) == 0 {
		return
	}
	formLabel := "ebook"
	if format == mediafiles.BookAudiobook {
		formLabel = "audiobook"
	}
	msgText := titleName + " (" + formLabel + ") is out now."
	now := database.FormatTime(s.now())
	var newlyTold []person
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		if bookID != "" {
			if _, err := tx.Exec(promoteBookFollowSQL, titleID, bookID); err != nil {
				return err
			}
			if _, err := tx.Exec(clearPromotedBookSQL, bookID); err != nil {
				return err
			}
		}
		for _, p := range peopleByID {
			res, err := tx.Exec(insertBookGateNoticeSQL, titleID, format, p.ID, now)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			if n == 0 {
				continue
			}
			if _, err := tx.Exec(insertBookReadyMsgSQL, now, p.ID, msgText, titleID); err != nil {
				return err
			}
			newlyTold = append(newlyTold, p)
		}
		return nil
	})
	if err != nil || len(newlyTold) == 0 {
		return
	}
	m := alerts.Message{
		Moment:  alerts.MomentReady,
		Subject: titleName + " (" + formLabel + ") is out",
		Text:    msgText,
		TitleID: titleID,
	}
	for _, p := range newlyTold {
		m.People = append(m.People, alerts.Person{Name: p.Name, Email: p.Email, DiscordID: p.DiscordID, PushoverKey: p.PushoverKey})
	}
	s.send(ctx, m)
}

// BookFollowsForCalendar reads a viewer's unowned book follows and author/series
// follows so Calendar can count them toward my_follows and mark matching Library
// books as followed.
func BookFollowsForCalendar(ctx context.Context, db database.Lister, userID int64) (count int, books, authors, series map[string]bool, err error) {
	books = map[string]bool{}
	authors = map[string]bool{}
	series = map[string]bool{}
	if !startup.FeatureOn(startup.Books) {
		return 0, books, authors, series, nil
	}
	bRows, err := db.QueryContext(ctx, myBookFollowsSQL, userID)
	if err != nil {
		return 0, nil, nil, nil, err
	}
	for bRows.Next() {
		var bid, name, at string
		if err := bRows.Scan(&bid, &name, &at); err != nil {
			_ = bRows.Close()
			return 0, nil, nil, nil, err
		}
		if bid != "" {
			books[bid] = true
			count++
		}
	}
	if err := bRows.Close(); err != nil {
		return 0, nil, nil, nil, err
	}
	if err := bRows.Err(); err != nil {
		return 0, nil, nil, nil, err
	}
	sets, err := BookSetFollowsOfUser(ctx, db, userID)
	if err != nil {
		return 0, nil, nil, nil, err
	}
	for _, sf := range sets {
		count++
		if sf.Kind == "author" {
			authors[sf.SourceID] = true
		} else if sf.Kind == "series" {
			series[sf.SourceID] = true
		}
	}
	return count, books, authors, series, nil
}

// BookSetFollowsOfUser lists a user's followed book authors and book series.
func BookSetFollowsOfUser(ctx context.Context, db database.Lister, userID int64) ([]BookSetFollow, error) {
	if !startup.FeatureOn(startup.Books) {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, myBookSetFollowsSQL, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BookSetFollow
	for rows.Next() {
		var f BookSetFollow
		var autoInt int
		var rawForms string
		if err := rows.Scan(&f.Kind, &f.SourceID, &f.Name, &autoInt, &rawForms, &f.LibraryFolderID, &f.EbookRulesID, &f.AudiobookRulesID, &f.FollowedAt); err != nil {
			return nil, err
		}
		f.Following = true
		f.AutoAdd = autoInt != 0
		f.Formats = decodeBookFormats(rawForms)
		out = append(out, f)
	}
	return out, rows.Err()
}

// appendBookFollows adds a user's unowned book follows and author/series
// follows to Following when the books switch is on.
func (s *Service) appendBookFollows(ctx context.Context, userID int64, existing []Followed) ([]Followed, error) {
	if !startup.FeatureOn(startup.Books) {
		return existing, nil
	}
	db := s.Store.Reader(ctx)
	bRows, err := db.QueryContext(ctx, myBookFollowsSQL, userID)
	if err != nil {
		return existing, err
	}
	for bRows.Next() {
		var bid, name, at string
		if err := bRows.Scan(&bid, &name, &at); err != nil {
			_ = bRows.Close()
			return existing, err
		}
		existing = append(existing, Followed{
			Kind:       "book",
			Name:       name,
			BookID:     bid,
			FollowedAt: at,
			Unfollow:   "/books/details/" + url.PathEscape(bid) + "/follow",
		})
	}
	if err := bRows.Close(); err != nil {
		return existing, err
	}
	if err := bRows.Err(); err != nil {
		return existing, err
	}
	sets, err := BookSetFollowsOfUser(ctx, db, userID)
	if err != nil {
		return existing, err
	}
	for _, sf := range sets {
		kind, seg := "book_author", "authors"
		if sf.Kind == "series" {
			kind, seg = "book_series", "series"
		}
		site, sid := mediafiles.SplitBookRef(sf.SourceID)
		idPath := site + ":" + sid
		if strings.HasPrefix(sf.SourceID, "local:") {
			idPath = strings.TrimPrefix(sf.SourceID, "local:")
		}
		existing = append(existing, Followed{
			Kind:       kind,
			Name:       sf.Name,
			BookSetID:  idPath,
			Formats:    sf.Formats,
			AutoAdd:    sf.AutoAdd,
			FollowedAt: sf.FollowedAt,
			Unfollow:   "/books/" + seg + "/" + url.PathEscape(idPath) + "/follow",
		})
	}
	return existing, nil
}
