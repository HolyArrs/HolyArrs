package requests

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// ErrBadBookFormat refuses a book request that does not name ebook or audiobook.
var ErrBadBookFormat = errors.New("format must be ebook or audiobook")

func bookFormatLabel(format string) string {
	switch format {
	case mediafiles.BookAudiobook:
		return "Audiobook"
	case mediafiles.BookEbook:
		return "Ebook"
	}
	return ""
}

// AskBook asks for one copy form ("ebook" or "audiobook") of a book by id
// ("holyarrs:<id>", "isbn:<number>", etc.). Each form is its own ask: an open
// ask for the same book and form joins it, while the other form stays open to
// ask for. An already-owned copy of the same form is refused; the other form
// may still be asked for.
func (s *Service) AskBook(ctx context.Context, p Person, id, format string) (Result, error) {
	if !startup.FeatureOn(startup.Books) {
		return Result{}, library.ErrNoBookSource
	}
	if err := partHidden(p, "book"); err != nil {
		return Result{}, err
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format != mediafiles.BookEbook && format != mediafiles.BookAudiobook {
		return Result{}, ErrBadBookFormat
	}
	return s.askBook(ctx, p, id, format, false)
}

func (s *Service) askBook(ctx context.Context, p Person, id, format string, retried bool) (Result, error) {
	if s.Library == nil || s.Library.Books == nil {
		return Result{}, library.ErrNoBookSource
	}
	b, err := s.Library.LookupBook(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if p.MaxRating != "" {
		if err := overLimit(p, "book", metadata.BookAgeRating(b.Adult)); err != nil {
			return Result{}, err
		}
	}
	db := s.Store.Read()
	allIDs := append([]string{b.ID}, b.MergedFrom...)
	tid, err := mediafiles.BookByIDs(ctx, db, 0, allIDs, b.IDs)
	if err != nil {
		return Result{}, err
	}
	if tid == 0 {
		var isbns []string
		for _, ed := range b.Editions {
			isbns = append(isbns, ed.ISBNs...)
		}
		if tid, err = mediafiles.BookByISBNs(ctx, db, 0, isbns); err != nil {
			return Result{}, err
		}
	}
	if tid != 0 {
		hasForm, ready, err := mediafiles.BookFormInLibrary(ctx, db, tid, format)
		if err != nil {
			return Result{}, err
		}
		if hasForm {
			return Result{}, &InLibraryError{TitleID: tid, Ready: ready, Book: true, BookFormat: format}
		}
	}
	openID, err := openBookAskID(ctx, db, allIDs, format)
	if err != nil {
		return Result{}, err
	}
	if openID != 0 {
		return s.join(ctx, p, openID)
	}
	if never, err := library.BookOnNeverAdd(ctx, db, allIDs); err != nil {
		return Result{}, err
	} else if never {
		return Result{}, library.ErrBookNeverAdd
	}
	if err := s.checkLimit(ctx, db, p, KindBooks); err != nil {
		return Result{}, err
	}
	now := s.now()
	src := metadata.BookSourceKind(b.Source)
	sourceIDs := map[string]string{src: b.ID}
	for k, v := range b.IDs {
		if v != "" {
			sourceIDs[k] = v
		}
	}
	a := domain.Ask{
		Kind:       "book",
		Ref:        mediafiles.BookQualifiedID(src, b.ID),
		SourceIDs:  sourceIDs,
		Seasons:    []int{},
		Albums:     []domain.AskAlbum{},
		Episodes:   []domain.AskEpisodes{},
		BookFormat: format,
		Name:       b.Title,
		Poster:     library.CoverLink(s.Library.Books.Cover(b)),
		State:      domain.AskAsked,
		AskedBy:    p.UserID,
		AskedAt:    now,
	}
	if len(b.FirstPublished) >= 4 {
		if y, err := strconv.Atoi(b.FirstPublished[:4]); err == nil && y > 0 {
			a.Year = &y
		}
	}
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		if oid, err := openBookAskID(ctx, tx, allIDs, format); err != nil {
			return err
		} else if oid != 0 {
			return errAskedMeanwhile
		}
		if err := s.checkLimit(ctx, tx, p, KindBooks); err != nil {
			return err
		}
		if _, err := database.Insert(tx, "asks", viaPlugin(ctx, withFolder(ctx, &a)), p.actor()); err != nil {
			return err
		}
		_, err = tx.Exec(askBookSQL, a.ID, p.UserID, database.FormatTime(now))
		return err
	})
	if (errors.Is(err, errAskedMeanwhile) || openAskConflict(err)) && !retried {
		return s.askBook(ctx, p, id, format, true)
	}
	if err != nil {
		return Result{}, err
	}
	s.event(ctx, &domain.Event{Actor: p.actor(), Kind: domain.EventAskMade, Summary: p.Name + " asked for " + label(a),
		Data: map[string]any{"ask_id": a.ID, "book": a.Ref, "format": a.BookFormat, "asked_by": p.Name, "asked_by_ids": []int64{p.UserID}}, GroupKey: groupKey(a.ID)})
	if s.autoApproves(ctx, p, false, false) {
		if got, _, err := s.decide(ctx, a.ID, p, ApproveOptions{}, true); err == nil {
			return Result{Ask: got}, nil
		} else {
			log.Printf("asks: auto-approve %s: %v", a.Name, err)
		}
	}
	s.tellStaff(ctx, a, p, b.Overview)
	s.changed(ctx, a.ID)
	return Result{Ask: a}, nil
}

func openBookAskID(ctx context.Context, db database.Querier, bookIDs []string, format string) (int64, error) {
	for _, bid := range bookIDs {
		if bid == "" {
			continue
		}
		var id int64
		err := db.QueryRowContext(ctx, openBookAskByIDSQL, bid, format).Scan(&id)
		if err == nil && id != 0 {
			return id, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return 0, nil
}

// OpenBookAsks returns open asks (asked or approved) for a book, keyed by
// book_format ("ebook" / "audiobook").
func OpenBookAsks(ctx context.Context, db *sql.DB, bookID string, me int64) (map[string]*AskBrief, error) {
	if !startup.FeatureOn(startup.Books) || bookID == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, openBookAsksSQL, me, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*AskBrief{}
	for rows.Next() {
		var format string
		var b AskBrief
		if err := rows.Scan(&format, &b.ID, &b.State, &b.Mine, &b.People); err != nil {
			return nil, err
		}
		b.StateLabel = StateLabels[b.State]
		if format != "" {
			out[format] = &b
		}
	}
	if len(out) == 0 {
		return nil, rows.Err()
	}
	return out, rows.Err()
}

// addBookForAsk adds only the requested copy form of a book (or adds that
// Version onto an existing Library book), never crossing ebook and audiobook.
func (s *Service) addBookForAsk(ctx context.Context, a domain.Ask, set Settings, opt ApproveOptions, by Person) (int64, error) {
	if s.Library == nil {
		return 0, library.ErrNoBookSource
	}
	db := s.Store.Read()
	format := a.BookFormat
	if format != mediafiles.BookEbook && format != mediafiles.BookAudiobook {
		return 0, ErrBadBookFormat
	}
	folderID := opt.LibraryFolderID
	if folderID == 0 {
		folderID = set.BookLibraryFolderID
	}
	rulesID := opt.PickRulesID
	if rulesID == 0 {
		if format == mediafiles.BookAudiobook {
			rulesID = set.AudiobookPickRulesID
		} else {
			rulesID = set.EbookPickRulesID
		}
	}
	bookID := a.SourceIDs[mediafiles.BookIDKey]
	if bookID == "" {
		bookID = a.SourceIDs[mediafiles.BookOpenLibraryKey]
	}
	if bookID == "" {
		_, bookID = mediafiles.SplitBookRef(a.Ref)
	}
	bookRef := a.Ref
	if !strings.Contains(bookRef, ":") && bookID != "" {
		site, id := mediafiles.SplitBookRef(bookID)
		bookRef = site + ":" + id
	}
	tid, err := mediafiles.BookByIDs(ctx, db, 0, []string{bookID}, a.SourceIDs)
	if err != nil {
		return 0, err
	}
	if tid == 0 {
		keep := true
		tid, _, err = s.Library.AddBook(ctx, bookRef, library.BookAddOptions{
			Forms: []library.BookForm{{
				Format:          format,
				PickRulesID:     rulesID,
				LibraryFolderID: folderID,
				KeepUpToDate:    &keep,
			}},
			LibraryFolderID: folderID,
			KeepUpToDate:    &keep,
			WhyAdded:        "ask",
		}, by.actor())
		if err != nil {
			var dup *library.BookAlreadyAddedError
			if !errors.As(err, &dup) {
				return 0, err
			}
			tid = dup.TitleID
		}
	}
	// Ensure the requested form has a Version on tid (adds only this form when
	// the book was already in the Library with the other form).
	hasForm, _, err := mediafiles.BookFormInLibrary(ctx, db, tid, format)
	if err != nil {
		return 0, err
	}
	if !hasForm {
		keep := true
		_, err = library.AddVersion(ctx, s.Store, tid, library.VersionInput{
			BookFormat:      format,
			PickRulesID:     rulesID,
			LibraryFolderID: folderID,
			KeepUpToDate:    &keep,
		}, s.Library.DownloadFolders(ctx), s.now(), by.actor())
		if err != nil && !errors.Is(err, library.ErrBookFormTwice) {
			return 0, err
		}
	}
	// Search ONLY the requested form's slot when it is already released/wanted.
	if set.SearchOnApprove && s.Library.Queue != nil {
		if slotID, err := mediafiles.BookWantedSlotID(ctx, db, tid, format); err == nil && slotID != 0 {
			if _, _, err := s.Library.Queue.Enqueue(ctx, library.KindSearchSlot, &domain.Subject{Type: "slot", ID: slotID}, nil,
				"search_slot:"+strconv.FormatInt(slotID, 10), by.actor()); err != nil {
				log.Printf("asks: search book slot %d for ask %d: %v", slotID, a.ID, err)
			}
		}
	}
	return tid, nil
}

// readyBooks lists approved book asks whose requested form now has a file in
// the Library (never crossing ebook and audiobook).
func (s *Service) readyBooks(ctx context.Context) ([]domain.Ask, error) {
	if !startup.FeatureOn(startup.Books) {
		return nil, nil
	}
	db := s.Store.Read()
	as, err := database.Select[domain.Ask](ctx, db, "asks", approvedBookAsksSQL)
	if err != nil {
		return nil, err
	}
	var out []domain.Ask
	for _, a := range as {
		if a.TitleID == nil {
			continue
		}
		_, ready, err := mediafiles.BookFormInLibrary(ctx, db, *a.TitleID, a.BookFormat)
		if err != nil {
			return nil, err
		}
		if ready {
			out = append(out, a)
		}
	}
	return out, nil
}
