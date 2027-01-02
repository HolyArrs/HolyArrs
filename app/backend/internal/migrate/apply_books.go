package migrate

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

func (r *run) bookTitleHere(t *TitlePlan) int64 {
	if t == nil {
		return 0
	}
	var hIDs []string
	if h := t.IDs["holyarrs"]; h != "" {
		hIDs = append(hIDs, h)
	}
	id, _ := mediafiles.BookByIDs(r.ctx, r.m.Store.Read(), 0, hIDs, t.IDs)
	return id
}

func (r *run) resolveBook(t *TitlePlan, displayName string) (metadata.Book, error) {
	if r.m.Library == nil || r.m.Library.Books == nil || !startup.FeatureOn(startup.Books) {
		return metadata.Book{}, library.ErrNoBookSource
	}
	bs := r.m.Library.Books
	if h := strings.TrimSpace(t.IDs["holyarrs"]); h != "" {
		if b, err := bs.Book(r.ctx, h, "en"); err == nil && b.ID != "" {
			return b, nil
		}
	}
	for _, site := range []string{"isbn", "asin", "goodreads", "openlibrary"} {
		if v := strings.TrimSpace(t.IDs[site]); v != "" {
			if b, err := bs.BookBy(r.ctx, site, v, "en"); err == nil && b.ID != "" {
				return b, nil
			}
		}
	}
	// Fallback: search by title and author and require an exact normalized match.
	author := ""
	if t.Book != nil {
		author = t.Book.Author
	}
	wantTitle := displayName
	if idx := strings.LastIndex(wantTitle, " by "); idx > 0 && author != "" {
		wantTitle = wantTitle[:idx]
	}
	q := strings.TrimSpace(wantTitle + " " + author)
	if q == "" {
		return metadata.Book{}, errors.New("no book identifier or title to look up")
	}
	page, err := bs.Search(r.ctx, metadata.BookQuery{Text: wantTitle, Author: author, Language: "en"})
	if err != nil {
		return metadata.Book{}, err
	}
	nt, na := normBookKey(wantTitle), normBookKey(author)
	for _, hit := range page.Books {
		if normBookKey(hit.Title) != nt {
			continue
		}
		if na != "" {
			matchedAuthor := false
			for _, a := range hit.Authors {
				if normBookKey(a.Name) == na {
					matchedAuthor = true
					break
				}
			}
			if !matchedAuthor {
				continue
			}
		}
		return bs.Book(r.ctx, hit.ID, "en")
	}
	return metadata.Book{}, errors.New("book was not found in metadata")
}

func (r *run) bookFolderID(lib string) (int64, string) {
	clean := filepath.Clean(filepath.FromSlash(lib))
	if id := r.bookFolderAt(clean); id != 0 {
		return id, clean
	}
	if r.dry && !r.foldersOff && slices.Contains(r.coming["book"], clean) {
		return -1, clean
	}
	if id, here := r.firstBookFolder(); id != 0 {
		return id, here
	}
	if r.dry {
		if c := r.firstComing("book"); c != "" {
			return -1, c
		}
	}
	return 0, ""
}

func hasBookFilesAt(lib, rel string) bool {
	if rel == "" {
		return false
	}
	full := filepath.Join(lib, filepath.FromSlash(rel))
	fi, err := os.Stat(full)
	if err != nil {
		return false
	}
	if !fi.IsDir() {
		return bookFormFromExt(full) != ""
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && bookFormFromExt(e.Name()) != "" {
			return true
		}
	}
	return false
}

func (r *run) bookTitle(it Item) (string, string) {
	t := it.Title
	if t == nil || t.Book == nil || len(t.Book.Copies) == 0 {
		return ResFailed, "no book copies in plan"
	}
	b, err := r.resolveBook(t, it.Name)
	if err != nil {
		return ResFailed, err.Error()
	}
	db := r.m.Store.Read()
	existingID, err := mediafiles.BookByIDs(r.ctx, db, 0, append([]string{b.ID}, b.MergedFrom...), b.IDs)
	if err != nil {
		return ResFailed, err.Error()
	}
	haveForms := map[string]bool{}
	if existingID != 0 {
		copies, _ := mediafiles.BookCopies(r.ctx, db, existingID)
		for _, c := range copies {
			haveForms[c.BookFormat] = true
		}
	}

	var missing []BookCopyPlan
	for _, c := range t.Book.Copies {
		if !haveForms[c.Form] {
			missing = append(missing, c)
		}
	}
	if existingID != 0 && len(missing) == 0 {
		return ResAlready, "already in the Library"
	}

	// Verify folders for all missing copies.
	type plannedCopy struct {
		c       BookCopyPlan
		lfID    int64
		libPath string
		onDisk  bool
	}
	var todo []plannedCopy
	adoptedAny := false
	for _, c := range missing {
		lfID, libPath := r.bookFolderID(c.Library)
		if lfID == 0 {
			r.missing = c.Library
			return ResNotFound, "its Library folder " + c.Library + " is not on this server, and there is no book Library folder here; add one and import again"
		}
		onDisk := hasBookFilesAt(libPath, c.Folder)
		if onDisk {
			adoptedAny = true
		}
		todo = append(todo, plannedCopy{c: c, lfID: lfID, libPath: libPath, onDisk: onDisk})
	}

	if r.dry {
		if adoptedAny {
			return ResAdopt, bookPlanDetail(t.Book) + "; no file is moved or renamed"
		}
		return ResCreate, bookPlanDetail(t.Book) + "; will be added as wanted"
	}

	createdNew := existingID == 0
	titleID := existingID
	downloads, _ := library.DownloadPaths(r.ctx, db, r.m.Library.SavePath)
	for _, pc := range todo {
		// Re-check whether an earlier copy in a shared folder already adopted this form.
		if titleID != 0 {
			copies, _ := mediafiles.BookCopies(r.ctx, r.m.Store.Read(), titleID)
			if slices.ContainsFunc(copies, func(x mediafiles.BookCopy) bool { return x.BookFormat == pc.c.Form }) {
				continue
			}
		}
		prID := r.presetID(pc.c.Preset, "book")
		if pc.onDisk {
			res, err := r.m.Library.Adopt(r.ctx, pc.lfID, []library.AdoptChoice{{
				Folder:   pc.c.Folder,
				ID:       mediafiles.BookIDKey + ":" + b.ID,
				FromMove: true,
			}}, r.by)
			if err != nil {
				return ResFailed, err.Error()
			}
			if len(res) != 1 || res[0].Error != "" {
				msg := "could not adopt book files"
				if len(res) == 1 && res[0].Error != "" {
					msg = res[0].Error
				}
				return ResFailed, msg
			}
			titleID = res[0].TitleID
			adoptedAny = true
		} else if titleID == 0 {
			keep := pc.c.KeepUpToDate
			id, _, err := r.m.Library.AddBook(r.ctx, mediafiles.BookIDKey+":"+b.ID, library.BookAddOptions{
				LibraryFolderID: pc.lfID,
				KeepUpToDate:    &keep,
				WhyAdded:        "import",
				Forms: []library.BookForm{{
					Format:          pc.c.Form,
					LibraryFolderID: pc.lfID,
					KeepUpToDate:    &keep,
					PickRulesID:     prID,
				}},
			}, r.by)
			if err != nil {
				return ResFailed, err.Error()
			}
			titleID = id
		} else {
			keep := pc.c.KeepUpToDate
			_, err := library.AddVersion(r.ctx, r.m.Store, titleID, library.VersionInput{
				BookFormat:      pc.c.Form,
				LibraryFolderID: pc.lfID,
				KeepUpToDate:    &keep,
				PickRulesID:     prID,
			}, downloads, r.m.now(), r.by)
			if err != nil && !errors.Is(err, library.ErrBookFormTwice) {
				return ResFailed, err.Error()
			}
		}
		// Apply KeepUpToDate & PickRulesID on adopted copy when specified.
		if titleID != 0 && pc.onDisk {
			copies, _ := mediafiles.BookCopies(r.ctx, r.m.Store.Read(), titleID)
			for _, cp := range copies {
				if cp.BookFormat != pc.c.Form {
					continue
				}
				keep := pc.c.KeepUpToDate
				ch := library.VersionChange{KeepUpToDate: &keep}
				if prID != 0 {
					ch.PickRulesID = &prID
				}
				_, _ = r.m.Library.EditVersion(r.ctx, titleID, cp.ID, ch, r.by)
			}
		}
	}

	if createdNew && titleID != 0 {
		if mk := r.m.Store.Write(r.ctx, func(tx *sql.Tx) error { return r.markTx(tx, it.Key, "title", titleID, "", "") }); mk != nil {
			_, _ = r.m.Library.Remove(context.WithoutCancel(r.ctx), titleID, library.RemoveChoice{}, true, r.by)
			return ResFailed, "added, but its undo mark was not kept: " + mk.Error()
		}
	}
	if adoptedAny {
		return ResAdopted, bookPlanDetail(t.Book) + "; no file was moved or renamed"
	}
	return ResCreated, bookPlanDetail(t.Book)
}

func (r *run) resolveBookAuthorID(f *BookFollowPlan) (string, string) {
	if s := strings.TrimPrefix(strings.TrimSpace(f.SourceID), mediafiles.BookIDKey+":"); s != "" {
		return s, f.Name
	}
	if src, stored, ok, err := mediafiles.BookAuthorSourceByName(r.ctx, r.m.Store.Read(), f.Name); err == nil && ok {
		if stored != "" {
			return src, stored
		}
		return src, f.Name
	}
	if r.m.Library != nil && r.m.Library.Books != nil && startup.FeatureOn(startup.Books) {
		if page, err := r.m.Library.Books.Search(r.ctx, metadata.BookQuery{Author: f.Name, Language: "en"}); err == nil {
			want := normBookKey(f.Name)
			for _, hit := range page.Books {
				for _, a := range hit.Authors {
					if normBookKey(a.Name) == want && a.ID != "" {
						return a.ID, a.Name
					}
				}
			}
		}
	}
	return "", f.Name
}

func (r *run) bookFollow(it Item) (string, string) {
	f := it.BookFollow
	if f == nil || !startup.FeatureOn(startup.Books) {
		return ResSkipped, "books is off"
	}
	src, resolvedName := r.resolveBookAuthorID(f)
	if _, _, found, err := requests.FindBookAuthorFollow(r.ctx, r.m.Store.Read(), r.owner, src, f.Name); err == nil && found {
		return ResAlready, "already followed"
	}
	if r.dry {
		return ResCreate, "will follow " + f.Name + " (" + strings.Join(f.Formats, ", ") + ")"
	}
	if src == "" {
		return ResFailed, "author " + f.Name + " was not found in metadata"
	}
	var followID int64
	var fp string
	err := r.m.Store.Write(r.ctx, func(tx *sql.Tx) error {
		var err error
		followID, fp, err = requests.AddBookAuthorFollowTx(tx, r.owner, src, resolvedName, f.Formats, true, r.m.now())
		if err != nil {
			return err
		}
		return r.markTx(tx, it.Key, "book_follow", followID, "", fp)
	})
	return result(err, ResCreated, "following "+resolvedName+" ("+strings.Join(f.Formats, ", ")+")")
}

func (m *Mover) undoBookFollow(ctx context.Context, x madeRow) (string, string) {
	if x.after == "" {
		return ResKept, keptUnknown
	}
	removed, gone, replaced, err := requests.DeleteBookAuthorFollowByMark(ctx, m.Store, x.row, x.after)
	switch {
	case err != nil:
		return ResFailed, err.Error()
	case removed:
		return ResRemoved, "unfollowed author"
	case gone:
		return ResKept, "already gone"
	case replaced:
		return ResKept, keptReplaced
	}
	return ResKept, keptChanged
}

// Unused database import guard.
var _ = database.ErrNotFound
