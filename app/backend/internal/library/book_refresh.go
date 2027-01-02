package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// KindRefreshBooks is the 12-hour book refresh, or every book by hand.
const KindRefreshBooks = "refresh_books"

// BooksRefreshEvery is how often the timed refresh runs, as for artists.
const BooksRefreshEvery = 12 * time.Hour

// bookStale is the age at which a book's details are always fetched again.
const bookStale = 30 * 24 * time.Hour

// refreshBook fetches fresh details for one book, stores them and works out
// each form's gate again. When the active book source changed (HolyArrs server
// <-> Open Library), it matches using saved IDs and ISBNs only when certain;
// an unmatchable or ambiguous book is left completely untouched with a plain
// note on its page. A book the same source no longer knows is flagged
// (dropped_at), never deleted.
func (s *Service) refreshBook(ctx context.Context, t mediafiles.Title, by domain.Actor, jobID *int64) (RefreshOutcome, error) {
	out := RefreshOutcome{GateDriver: "release_date"}
	p, err := s.books()
	if err != nil {
		return out, err
	}
	if t.State == "removed" {
		return out, nil // removed while queued: nothing left to refresh
	}
	active := activeBookSource(p)
	if active == "" {
		return out, metadata.ErrSourceOff
	}
	lctx := ctx
	if ctx.Value(useCacheKey{}) == nil {
		lctx = metadata.NoCache(ctx)
	}
	sameSource := metadata.BookSourceKind(t.MetadataSource) == active
	b, directUsed, err := s.resolveBookForRefresh(lctx, p, active, t)
	now := s.now()
	if errors.Is(err, metadata.ErrNotFound) && sameSource && directUsed {
		out.Dropped = true
		return out, s.dropTitle(ctx, t, now, by, jobID)
	}
	if errors.Is(err, metadata.ErrNotFound) || errors.Is(err, metadata.ErrAmbiguousBook) {
		note := bookMismatchNote(active, errors.Is(err, metadata.ErrAmbiguousBook))
		if err := s.saveBookMatchNote(ctx, t.ID, note); err != nil {
			return out, err
		}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var moves []bookSlotGate
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		if err := StillMatchedTx(ctx, tx, &t); err != nil {
			return err
		}
		if t.State == "removed" {
			return database.ErrNotFound
		}
		// The source merged this book into one that is in the Library too: it
		// keeps its own id, or two Titles would be the same book.
		other, err := findBookInLibrary(ctx, tx, t.ID, b)
		if err != nil {
			return err
		}
		applyBook(&t, b, other == 0, now)
		t.DroppedAt, t.RefreshedAt = nil, &now
		moves, err = s.saveBookTx(ctx, tx, &t, b, now, by)
		return err
	})
	if err != nil {
		return out, err
	}
	out.Opened, out.Closed = splitMoves(moves)
	s.CachePoster(ctx, t.ID, p.Cover(b), by)
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventTitleRefreshed, TitleID: &t.ID, JobID: jobID,
		Summary: "Refreshed details of " + t.Name, GroupKey: GroupKey(t.ID), Data: map[string]any{"editions": len(b.Editions)}})
	s.bookGateEvents(ctx, t, moves, by, jobID)
	return out, nil
}

// resolveBookForRefresh finds the saved book on the currently active source
// (HolyArrs server or Open Library). It tries the active source's own ID
// first, then cross-site IDs and saved ISBNs without guessing on ambiguity.
func (s *Service) resolveBookForRefresh(ctx context.Context, p BookSource, active string, t mediafiles.Title) (b metadata.Book, directUsed bool, err error) {
	if active == metadata.OpenLibrarySource {
		if olid := t.SourceIDs[mediafiles.BookOpenLibraryKey]; olid != "" {
			got, err := p.Book(ctx, olid, bookLanguage)
			if err == nil {
				return got, true, nil
			}
			if !errors.Is(err, metadata.ErrNotFound) {
				return metadata.Book{}, true, err
			}
			// If this title was already an Open Library book and its OL work
			// is gone, check saved ISBNs only when switching from another source.
			if metadata.BookSourceKind(t.MetadataSource) == metadata.OpenLibrarySource {
				return metadata.Book{}, true, metadata.ErrNotFound
			}
		}
		got, err := s.resolveBookByISBNs(ctx, p, t)
		return got, false, err
	}

	// Active source is the HolyArrs metadata server.
	if hid := t.SourceIDs[mediafiles.BookIDKey]; hid != "" {
		got, err := p.Book(ctx, hid, bookLanguage)
		if err == nil {
			return got, true, nil
		}
		if !errors.Is(err, metadata.ErrNotFound) {
			return metadata.Book{}, true, err
		}
		if metadata.BookSourceKind(t.MetadataSource) == metadata.HolyArrsBookSource {
			return metadata.Book{}, true, metadata.ErrNotFound
		}
	}
	if olid := t.SourceIDs[mediafiles.BookOpenLibraryKey]; olid != "" {
		got, err := p.BookBy(ctx, "openlibrary", olid, bookLanguage)
		if err == nil {
			return got, false, nil
		}
		if !errors.Is(err, metadata.ErrNotFound) {
			return metadata.Book{}, false, err
		}
	}
	got, err := s.resolveBookByISBNs(ctx, p, t)
	if err == nil || !errors.Is(err, metadata.ErrNotFound) {
		return got, false, err
	}
	for _, pair := range [][2]string{
		{"goodreads", t.SourceIDs["goodreads"]},
		{"asin", t.SourceIDs[mediafiles.BookASINKey]},
	} {
		if pair[1] == "" {
			continue
		}
		got, err := p.BookBy(ctx, pair[0], pair[1], bookLanguage)
		if err == nil {
			return got, false, nil
		}
		if !errors.Is(err, metadata.ErrNotFound) {
			return metadata.Book{}, false, err
		}
	}
	return metadata.Book{}, false, metadata.ErrNotFound
}

// resolveBookByISBNs checks saved ISBNs against p.BookBy("isbn", ...). If two
// saved ISBNs point to different books, it refuses with ErrAmbiguousBook rather
// than guessing.
func (s *Service) resolveBookByISBNs(ctx context.Context, p BookSource, t mediafiles.Title) (metadata.Book, error) {
	isbns, err := mediafiles.BookSavedISBNs(ctx, s.Store.Read(), t.ID, t.SourceIDs)
	if err != nil {
		return metadata.Book{}, err
	}
	const maxCheck = 5
	if len(isbns) > maxCheck {
		isbns = isbns[:maxCheck]
	}
	var matched *metadata.Book
	for _, isbn := range isbns {
		got, err := p.BookBy(ctx, "isbn", isbn, bookLanguage)
		if errors.Is(err, metadata.ErrNotFound) {
			continue
		}
		if err != nil {
			return metadata.Book{}, err
		}
		if matched == nil {
			cp := got
			matched = &cp
		} else if matched.ID != got.ID && !slices.Contains(got.MergedFrom, matched.ID) && !slices.Contains(matched.MergedFrom, got.ID) {
			return metadata.Book{}, metadata.ErrAmbiguousBook
		}
	}
	if matched == nil {
		return metadata.Book{}, metadata.ErrNotFound
	}
	return *matched, nil
}

func bookMismatchNote(active string, ambiguous bool) string {
	where := "the HolyArrs server"
	if active == metadata.OpenLibrarySource {
		where = "Open Library"
	}
	if ambiguous {
		return "More than one book matched on " + where + "; your saved details, files and choices were left unchanged."
	}
	return "Could not match this book on " + where + " using its saved ISBNs or IDs; your saved details, files and choices were left unchanged."
}

func (s *Service) saveBookMatchNote(ctx context.Context, titleID int64, note string) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE titles SET book_match_note = ? WHERE id = ? AND state != 'removed'", note, titleID)
		return err
	})
}

// saveBookTx writes a book's Title with everything its details hold.
func (s *Service) saveBookTx(ctx context.Context, tx *sql.Tx, t *mediafiles.Title, b metadata.Book, now time.Time, by domain.Actor) ([]bookSlotGate, error) {
	if err := database.Update(tx, "titles", t, by); err != nil {
		return nil, err
	}
	if err := mediafiles.SetBookFirstOutTx(ctx, tx, t.ID, musicDate(b.FirstPublished)); err != nil {
		return nil, err
	}
	if err := mediafiles.SyncBookTx(ctx, tx, t.ID, bookDetails(b), now, by); err != nil {
		return nil, err
	}
	return bookGatesTx(ctx, tx, *t, now, by)
}

// shouldRefreshBook applies the refresh rules to one book. waiting says one
// of its forms is not out yet.
func shouldRefreshBook(t mediafiles.Title, waiting bool, now time.Time) (bool, string) {
	if t.RefreshedAt == nil {
		return true, "never fetched"
	}
	switch age := now.Sub(*t.RefreshedAt); {
	case age > bookStale:
		return true, "last fetch over 30 days ago"
	case age < refreshFresh:
		return false, "last fetch under 12 hours ago"
	case waiting:
		return true, "not out yet"
	}
	return false, "nothing new expected"
}

// bookRefreshPlan picks the books a refresh-all run covers.
func (s *Service) bookRefreshPlan(ctx context.Context, byHand bool) (ids []int64, why map[string]int, err error) {
	db := s.Store.Read()
	ts, err := database.Select[mediafiles.Title](ctx, db, "titles", "kind = 'book' AND state != 'removed' ORDER BY sort_name, id")
	if err != nil {
		return nil, nil, err
	}
	waiting, err := mediafiles.BooksWithClosedSlots(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	why = map[string]int{}
	for _, t := range ts {
		yes, reason := true, "by hand"
		if !byHand {
			yes, reason = shouldRefreshBook(t, slices.Contains(waiting, t.ID), s.now())
		}
		if yes {
			ids = append(ids, t.ID)
			why[reason]++
		}
	}
	return ids, why, nil
}

// handleRefreshBooks refreshes the planned books one by one. A failure on one
// is recorded and the run goes on, except when the source is switched off or
// keeps refusing: then the books left wait for the next run.
func (s *Service) handleRefreshBooks(ctx context.Context, r *jobs.Run) error {
	if _, err := s.books(); err != nil {
		r.SetResult(map[string]any{"refreshed": 0, "stopped": "books_off"})
		return nil
	}
	byHand, _ := r.Job.Params["by_hand"].(bool)
	ids, why, err := s.bookRefreshPlan(ctx, byHand)
	if err != nil {
		return err
	}
	failed, dropped, refused := []string{}, 0, 0
	for i, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = r.Progress(ctx, float64(i)/float64(len(ids)), fmt.Sprintf("refreshing book %d of %d", i+1, len(ids)))
		out, err := s.RefreshTitle(ctx, id, JobActor(r), &r.Job.ID)
		if err != nil {
			failed = append(failed, fmt.Sprintf("title %d: %v", id, err))
			if stop, again := AgainIfDown(r, err, i+1, len(ids), len(failed)); stop {
				return again
			}
			if metadata.SourceOff(err) {
				r.SetResult(map[string]any{"refreshed": i + 1 - len(failed), "failed": failed, "dropped": dropped, "stopped": "source_off"})
				return nil
			}
			if !errors.Is(err, metadata.ErrNoAccess) {
				refused = 0
			} else if refused++; refused >= noAccessInARow {
				r.SetResult(map[string]any{"refreshed": i + 1 - len(failed), "failed": failed, "dropped": dropped, "stopped": "metadata_no_access"})
				return nil
			}
			continue
		}
		refused = 0
		if out.Dropped {
			dropped++
		}
	}
	if s.SyncBookFollows != nil && ctx.Err() == nil {
		if _, err := s.SyncBookFollows(ctx); err != nil {
			_ = err // logged by SyncBookFollows; never fails the refresh
		}
	}
	r.SetResult(map[string]any{"refreshed": len(ids) - len(failed), "failed": failed, "dropped": dropped, "why": why})
	return nil
}

// changeBookMatch makes the Title another book. Its Versions, their files and
// choices stay; a picked edition is kept when the new book lists the same one
// (by ISBN or ASIN) and otherwise stays marked as no longer listed.
func (s *Service) changeBookMatch(ctx context.Context, titleID int64, id string, by domain.Actor) error {
	p, err := s.books()
	if err != nil {
		return err
	}
	b, err := lookupBook(ctx, p, id)
	if err != nil {
		return err
	}
	unlock, err := s.Store.LockFilesCtx(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	now := s.now()
	var was, t mediafiles.Title
	var moves []bookSlotGate
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		if err := database.Get(ctx, tx, "titles", titleID, &was); err != nil {
			return err
		}
		if slices.Contains(b.MergedFrom, was.SourceIDs[mediafiles.BookIDKey]) {
			return ErrSameMatch
		}
		if err := refuseBook(ctx, tx, titleID, b); err != nil {
			return err
		}
		key := mediafiles.BookIDKey
		if metadata.BookSourceKind(b.Source) == metadata.OpenLibrarySource {
			key = mediafiles.BookOpenLibraryKey
		}
		var err error
		if was, t, _, err = s.StartMatchTx(ctx, tx, titleID, map[string]string{key: b.ID}, by); err != nil {
			return err
		}
		if err := mediafiles.ForgetBookTx(ctx, tx, titleID, now, by); err != nil {
			return err
		}
		applyBook(&t, b, true, now)
		t.RefreshedAt = &now
		moves, err = s.saveBookTx(ctx, tx, &t, b, now, by)
		return err
	})
	if err != nil {
		return err
	}
	// Saved: what follows happens even when the person closes the page.
	ctx = context.WithoutCancel(ctx)
	s.CachePoster(ctx, titleID, p.Cover(b), by)
	s.MatchChanged(ctx, was, t, by)
	s.bookGateEvents(ctx, t, moves, by, nil)
	return nil
}
