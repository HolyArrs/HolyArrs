package migrate

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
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

func (r *run) bookFolderID(lib string) (id int64, here string, leftOut bool, fallback bool) {
	clean := filepath.Clean(filepath.FromSlash(lib))
	if fid := r.bookFolderAt(clean); fid != 0 {
		return fid, clean, false, false
	}
	if r.dry && !r.foldersOff && slices.Contains(r.coming["book"], clean) {
		return -1, clean, false, false
	}
	if r.left[clean] {
		return 0, clean, true, false
	}
	if fid, found := r.firstBookFolder(); fid != 0 {
		return fid, found, false, true
	}
	if r.dry {
		if c := r.firstComing("book"); c != "" {
			return -1, c, false, true
		}
	}
	return 0, "", false, false
}

func (r *run) bookPresetID(preset, form string) int64 {
	if id := r.presetID(preset, form); id != 0 {
		return id
	}
	if form == mediafiles.BookAudiobook {
		return r.presetID("Audiobook (standard)", mediafiles.BookAudiobook)
	}
	return r.presetID("Ebook (EPUB first)", mediafiles.BookEbook)
}

// findBookFormFiles returns sorted slash-separated paths relative to lib for
// files belonging to form under rel (or listed explicitly in copyFiles).
func findBookFormFiles(lib, rel, form string, copyFiles []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(r string) {
		r = path.Clean(strings.TrimPrefix(filepath.ToSlash(r), "/"))
		if r == "" || r == "." || strings.HasPrefix(r, "..") || seen[r] {
			return
		}
		full := filepath.Join(lib, filepath.FromSlash(r))
		if fi, err := os.Stat(full); err == nil && !fi.IsDir() && bookFormFromExt(full) == form {
			seen[r] = true
			out = append(out, r)
		}
	}
	// First check exact files reported by Readarr/LazyLibrarian (handles
	// shared {Author}/{Book}.epub folders where multiple books sit together).
	for _, fp := range copyFiles {
		base := path.Base(strings.ReplaceAll(fp, `\`, "/"))
		if base != "" && base != "." && base != "/" {
			if rel != "" && rel != "." {
				add(path.Join(rel, base))
			} else {
				add(base)
			}
		}
	}
	if len(out) > 0 {
		sort.Strings(out)
		return out
	}
	if rel == "" {
		return nil
	}
	root := filepath.Join(lib, filepath.FromSlash(rel))
	fi, err := os.Stat(root)
	if err != nil {
		return nil
	}
	if !fi.IsDir() {
		add(rel)
		return out
	}
	baseDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Count(filepath.Clean(p), string(filepath.Separator))-baseDepth > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if bookFormFromExt(d.Name()) != form {
			return nil
		}
		if r, err := filepath.Rel(lib, p); err == nil {
			add(r)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func hasBookFilesAt(lib, rel, form string, copyFiles []string) bool {
	return len(findBookFormFiles(lib, rel, form, copyFiles)) > 0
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
		c         BookCopyPlan
		lfID      int64
		libPath   string
		formFiles []string
		onDisk    bool
	}
	var todo []plannedCopy
	adoptedAny := false
	skippedLeft := ""
	for _, c := range missing {
		lfID, libPath, leftOut, fallback := r.bookFolderID(c.Library)
		if leftOut {
			skippedLeft = filepath.ToSlash(libPath)
			continue
		}
		if lfID == 0 {
			r.missing = c.Library
			return ResNotFound, "its Library folder " + c.Library + " is not on this server, and there is no book Library folder here; add one and import again"
		}
		if fallback {
			r.attn, r.attnFolder = AttnUnreachable, filepath.ToSlash(filepath.Clean(filepath.FromSlash(c.Library)))
		}
		var formFiles []string
		if !fallback {
			formFiles = findBookFormFiles(libPath, c.Folder, c.Form, c.Files)
		}
		onDisk := len(formFiles) > 0
		if onDisk {
			adoptedAny = true
		}
		todo = append(todo, plannedCopy{c: c, lfID: lfID, libPath: libPath, formFiles: formFiles, onDisk: onDisk})
	}
	if len(todo) == 0 && skippedLeft != "" {
		r.attn, r.attnFolder = AttnUnchecked, skippedLeft
		return ResSkipped, "left out: " + skippedLeft + " is set to \"Don't bring them\"; pick a folder for it and import again"
	}

	if r.dry {
		if adoptedAny {
			return ResAdopt, bookPlanDetail(t.Book) + "; no file is moved or renamed"
		}
		return ResCreate, bookPlanDetail(t.Book) + "; will be added as wanted"
	}

	createdNew := existingID == 0
	titleID := existingID
	var addedVersions []int64
	downloads, _ := library.DownloadPaths(r.ctx, db, r.m.Library.SavePath)
	for _, pc := range todo {
		// Re-check whether an earlier copy in a shared folder already adopted this form.
		beforeIDs := map[int64]bool{}
		if titleID != 0 {
			copies, _ := mediafiles.BookCopies(r.ctx, r.m.Store.Read(), titleID)
			for _, x := range copies {
				beforeIDs[x.ID] = true
			}
			if slices.ContainsFunc(copies, func(x mediafiles.BookCopy) bool { return x.BookFormat == pc.c.Form }) {
				continue
			}
		}
		prID := r.bookPresetID(pc.c.Preset, pc.c.Form)
		if pc.onDisk {
			forms := []library.AdoptBookChoice{{Key: pc.formFiles[0]}}
			res, err := r.m.Library.Adopt(r.ctx, pc.lfID, []library.AdoptChoice{{
				Folder:   pc.c.Folder,
				ID:       mediafiles.BookIDKey + ":" + b.ID,
				Forms:    forms,
				FromMove: true,
			}}, r.by)
			// When 2+ books share an Author folder (Readarr's default layout),
			// bookAt keys each book by its first file path rather than the folder.
			if err == nil && len(res) == 1 && res[0].Error != "" && pc.formFiles[0] != pc.c.Folder {
				res, err = r.m.Library.Adopt(r.ctx, pc.lfID, []library.AdoptChoice{{
					Folder:   pc.formFiles[0],
					ID:       mediafiles.BookIDKey + ":" + b.ID,
					Forms:    forms,
					FromMove: true,
				}}, r.by)
			}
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
			if !createdNew && titleID != 0 {
				copies, _ := mediafiles.BookCopies(r.ctx, r.m.Store.Read(), titleID)
				for _, cp := range copies {
					if !beforeIDs[cp.ID] {
						addedVersions = append(addedVersions, cp.ID)
					}
				}
			}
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
			v, err := library.AddVersion(r.ctx, r.m.Store, titleID, library.VersionInput{
				BookFormat:      pc.c.Form,
				LibraryFolderID: pc.lfID,
				KeepUpToDate:    &keep,
				PickRulesID:     prID,
			}, downloads, r.m.now(), r.by)
			if err != nil && !errors.Is(err, library.ErrBookFormTwice) {
				return ResFailed, err.Error()
			}
			if !createdNew && err == nil && v.ID != 0 {
				addedVersions = append(addedVersions, v.ID)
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
				if _, err := r.m.Library.EditVersion(r.ctx, titleID, cp.ID, ch, r.by); err != nil {
					return ResFailed, err.Error()
				}
			}
		}
	}

	if createdNew && titleID != 0 {
		if mk := r.m.Store.Write(r.ctx, func(tx *sql.Tx) error { return r.markTx(tx, it.Key, "title", titleID, "", "") }); mk != nil {
			_, _ = r.m.Library.Remove(context.WithoutCancel(r.ctx), titleID, library.RemoveChoice{}, true, r.by)
			return ResFailed, "added, but its undo mark was not kept: " + mk.Error()
		}
	} else if !createdNew && titleID != 0 && len(addedVersions) > 0 {
		if mk := r.m.Store.Write(r.ctx, func(tx *sql.Tx) error {
			for _, vid := range addedVersions {
				if err := r.markTx(tx, it.Key, "version", vid, "", strconv.FormatInt(titleID, 10)); err != nil {
					return err
				}
			}
			return nil
		}); mk != nil {
			return ResFailed, "added copy, but its undo mark was not kept: " + mk.Error()
		}
	}
	if adoptedAny {
		return ResAdopted, bookPlanDetail(t.Book) + "; no file was moved or renamed"
	}
	return ResCreated, bookPlanDetail(t.Book)
}

func (m *Mover) undoBookItem(ctx context.Context, x madeRow) (string, string) {
	if x.what == "book_follow" {
		return m.undoBookFollow(ctx, x)
	}
	return m.undoBookVersion(ctx, x)
}

func (m *Mover) undoBookVersion(ctx context.Context, x madeRow) (string, string) {
	titleID, _ := strconv.ParseInt(x.after, 10, 64)
	if titleID <= 0 {
		return ResKept, keptUnknown
	}
	var removed, busy bool
	if err := m.Store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		removed, busy, err = mediafiles.RemoveMovedVersionTx(ctx, tx, titleID, x.row)
		return err
	}); err != nil {
		return ResFailed, err.Error()
	}
	if busy {
		return ResKept, "this copy has active downloads or became the main copy, so it stays"
	}
	if !removed {
		return ResKept, "already gone"
	}
	return ResRemoved, "removed the added copy; its files stay where they are"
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
