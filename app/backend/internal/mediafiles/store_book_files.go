package mediafiles

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// The files of a book's Version. Its Slot names one File, the first: part 1
// of an audiobook, the best type of an ebook. The other parts, and the same
// ebook in other types, are main Files too, with the first as their parent
// and the same Slot in slot_ids. A companion PDF, a cover or a cue sheet that
// goes with them is a child File with another role: it moves and goes with
// the book and counts as no part.

// What media_info holds for a file of a book. All are left out when unknown.
const (
	BookPartKey    = "part"      // its place, from 1; audiobooks only
	BookLengthKey  = "length_ms" // how long it plays
	BookBitrateKey = "bitrate"
	BookCodecKey   = "codec"
	BookDoubtsKey  = "doubts" // on the first File: what was unsure when it was read
)

// bookFileOrder sorts the main files of one Version, the first one first: what
// is on disk before what is not, then the part, the type and the name.
const bookFileOrder = `f.state != 'present', coalesce(json_extract(f.media_info, '$.part'), 0),
	CASE WHEN lower(f.relative_path) LIKE '%.epub' THEN 0 WHEN lower(f.relative_path) LIKE '%.azw3' THEN 1
		WHEN lower(f.relative_path) LIKE '%.mobi' THEN 2 WHEN lower(f.relative_path) LIKE '%.pdf' THEN 4 ELSE 3 END,
	f.relative_path, f.id`

// OfFileSQL is true for the row slot whose File is file, or is the first of
// the files file belongs to.
func OfFileSQL(slot, file string) string {
	return slot + ".file_id IN (" + file + ".id, " + file + ".parent_file_id)"
}

// ChildrenSizeSQL is the size on disk of the main files that hang on the File
// file; its own is not in it.
func ChildrenSizeSQL(file string) string {
	return "COALESCE((SELECT sum(ch.size) FROM files ch WHERE ch.parent_file_id = " + file + ".id AND ch.state = 'present' AND ch.role = 'main'), 0)"
}

// SetBookFirstFileTx makes the first of a book's files the one its Slot names
// and the parent of the rest. It runs after any change to which of them are
// there. Other Versions are left as they are.
func SetBookFirstFileTx(ctx context.Context, tx *sql.Tx, versionID int64) error {
	var first int64
	err := tx.QueryRowContext(ctx, `SELECT f.id FROM files f JOIN versions v ON v.id = f.version_id
		WHERE f.version_id = ? AND v.book_format != '' AND f.role = 'main' AND f.state IN ('present', 'missing') AND f.slot_ids != '[]'
		ORDER BY `+bookFileOrder+` LIMIT 1`, versionID).Scan(&first)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE files SET parent_file_id = NULL WHERE id = ?1 AND version_id = ?2 AND parent_file_id IS NOT NULL`,
		`UPDATE files SET parent_file_id = ?1 WHERE version_id = ?2 AND id != ?1 AND parent_file_id IS NOT ?1 AND state IN ('present', 'missing') AND slot_ids != '[]'`,
		`UPDATE slots SET file_id = ?1 WHERE version_id = ?2 AND file_id IS NOT NULL AND file_id != ?1`,
	} {
		if _, err := tx.ExecContext(ctx, q, first, versionID); err != nil {
			return err
		}
	}
	return nil
}

// BookFiles are the files of a book's Version in the order they are read or
// played.
type BookFiles struct {
	Files    []File
	Missing  int   // how many of them are not on disk
	Size     int64 // of those on disk
	LengthMS int64 // of all, 0 when one is not known
}

// BookFilesOf reads the files of a book's Version, without those that only go
// along with it, such as a cover.
func BookFilesOf(ctx context.Context, q database.Lister, versionID int64) (BookFiles, error) {
	var out BookFiles
	// Here the part goes first, so that a missing one keeps its place.
	files, err := database.Select[File](ctx, q, "files", `version_id = ? AND role = 'main' AND state IN ('present', 'missing') AND slot_ids != '[]'
		ORDER BY coalesce(json_extract(media_info, '$.part'), 0), parent_file_id IS NOT NULL, relative_path`, versionID)
	if err != nil {
		return out, err
	}
	out.Files = files
	known := true
	for _, f := range files {
		ms := f.BookLength()
		out.LengthMS += ms
		known = known && ms > 0
		if f.State == "missing" {
			out.Missing++
		} else {
			out.Size += f.Size
		}
	}
	if !known {
		out.LengthMS = 0
	}
	return out, nil
}

// BookPart is the place of an audiobook's file, 0 for an ebook's.
func (f File) BookPart() int { return int(f.infoNumber(BookPartKey)) }

// BookDoubt is something unsure about an audiobook's parts, such as one that is
// not there. Detail can name a file.
type BookDoubt struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// partDoubts are the doubts a copy's page shows. The others are about which
// book the files are, and that was settled when they were brought in.
var partDoubts = []string{"part_missing", "part_refused", "order_differs", "order_unsure"}

// PartDoubts are the doubts about its parts stored with the file.
func (f File) PartDoubts() []BookDoubt {
	var out []BookDoubt
	list, _ := f.MediaInfo[BookDoubtsKey].([]any)
	for _, x := range list {
		m, _ := x.(map[string]any)
		kind, _ := m["kind"].(string)
		if detail, _ := m["detail"].(string); slices.Contains(partDoubts, kind) {
			out = append(out, BookDoubt{kind, detail})
		}
	}
	return out
}

// BookLength is how long an audiobook's file plays in milliseconds, 0 when it
// is not known.
func (f File) BookLength() int64 { return int64(f.infoNumber(BookLengthKey)) }

func (f File) infoNumber(key string) float64 {
	switch n := f.MediaInfo[key].(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

// BookType is the type of a book's file, such as epub or mp3.
func (f File) BookType() string {
	return strings.TrimPrefix(strings.ToLower(path.Ext(f.RelativePath)), ".")
}

// SaveBookFileTx writes a file of a book: a new row, or the one the Version
// has at this path already. f.ID and f.Meta are filled in.
func SaveBookFileTx(ctx context.Context, tx *sql.Tx, libraryFolderID int64, f *File, now time.Time, by database.Actor) error {
	have, err := database.Select[File](ctx, tx, "files", "version_id = ? AND relative_path = ?", f.VersionID, f.RelativePath)
	if err != nil {
		return err
	}
	if len(have) == 0 {
		_, err = InsertFoundTx(ctx, tx, libraryFolderID, f, by)
		return err
	}
	was := have[0]
	f.Meta, f.AddedAt, f.Protected, f.ParentFileID = was.Meta, was.AddedAt, was.Protected, was.ParentFileID
	if was.Origin == "imported" {
		f.Origin, f.PlacedBy, f.ReleaseName, f.Group = was.Origin, was.PlacedBy, was.ReleaseName, was.Group
	}
	f.CheckedAt = &now
	return database.Update(tx, "files", f, by)
}

// IsBookVersion says a Version holds an ebook or audiobook.
func IsBookVersion(ctx context.Context, q database.Lister, versionID int64) (yes bool, err error) {
	rows, err := q.QueryContext(ctx, "SELECT book_format != '' FROM versions WHERE id = ?", versionID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&yes)
	}
	return yes, errors.Join(err, rows.Err())
}

// ShareBookFolderTx marks the Versions of books in one folder of a Library
// folder as sharing it when they are two or more: the ebook and the audiobook
// side by side, or an author's books in one folder.
func ShareBookFolderTx(tx *sql.Tx, libraryFolderID int64, folder string) error {
	_, err := tx.Exec(`UPDATE versions AS o SET shared_folder = EXISTS (SELECT 1 FROM versions v WHERE v.library_folder_id = o.library_folder_id
		AND lower(v.folder_name) = lower(o.folder_name) AND v.id != o.id AND `+inLibrary+`)
		WHERE library_folder_id = ? AND lower(folder_name) = lower(?) AND folder_name != '' AND book_format != ''`, libraryFolderID, folder)
	return err
}

// ShareBookFoldersTx looks at the folder Version versionID is in now and at the
// marks of the other Versions of its book, which it may have left alone.
func ShareBookFoldersTx(tx *sql.Tx, versionID int64) error {
	rows, err := tx.Query(`SELECT DISTINCT library_folder_id, folder_name FROM versions WHERE book_format != '' AND title_id = (SELECT title_id FROM versions WHERE id = ?)`, versionID)
	if err != nil {
		return err
	}
	defer rows.Close()
	at := map[int64][]string{}
	for rows.Next() {
		var lf int64
		var folder string
		if err := rows.Scan(&lf, &folder); err != nil {
			return err
		}
		at[lf] = append(at[lf], folder)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for lf, folders := range at {
		for _, folder := range folders {
			if err := ShareBookFolderTx(tx, lf, folder); err != nil {
				return err
			}
		}
	}
	return nil
}

// OnlyThisBookIn says every Version in v's folder is one of v's own book.
func OnlyThisBookIn(ctx context.Context, q database.Querier, v Version) (bool, error) {
	if v.BookFormat == "" {
		return false, nil
	}
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM versions v WHERE v.library_folder_id = ? AND lower(v.folder_name) = lower(?) AND v.title_id != ? AND `+inLibrary,
		v.LibraryFolderID, v.FolderName, v.TitleID).Scan(&n)
	return n == 0, err
}

// BookFileOwner says whose a file of a books folder is.
type BookFileOwner struct {
	FileID, VersionID, TitleID int64
	Format                     string // what its Version holds
}

// BookFilesUnder lists the Files the Library has in dir of a books folder and
// below, by their path; loose lists only those directly in dir. "" is the
// Library folder itself.
func BookFilesUnder(ctx context.Context, q database.Lister, libraryFolderID int64, dir string, loose bool) (map[string]BookFileOwner, error) {
	query := `SELECT f.id, f.relative_path, v.id, v.title_id, v.book_format FROM files f JOIN versions v ON v.id = f.version_id
		WHERE v.library_folder_id = ?1 AND f.state IN ('present', 'missing') AND f.slot_ids != '[]' AND ` + inLibrary
	args := []any{libraryFolderID}
	if dir != "" {
		// '0' comes right after '/', so this reads one stretch of the index.
		query += ` AND lower(f.relative_path) > lower(?2) || '/' AND lower(f.relative_path) < lower(?2) || '0'`
		args = append(args, dir)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]BookFileOwner{}
	for rows.Next() {
		var o BookFileOwner
		var rel string
		if err := rows.Scan(&o.FileID, &rel, &o.VersionID, &o.TitleID, &o.Format); err != nil {
			return nil, err
		}
		if in := path.Dir(rel); !loose || in == dir || in == "." && dir == "" {
			out[rel] = o
		}
	}
	return out, rows.Err()
}

// BookCopy is a Version of a book with what its files are now.
type BookCopy struct {
	Version
	SlotID    int64
	SlotState SlotState
	SourceID  string // the source's id of the edition picked for it, "" for any
	Files     int    // on disk, without what only goes along
}

// BookCopies lists the Versions of a book, the main one first.
func BookCopies(ctx context.Context, q database.Lister, titleID int64) ([]BookCopy, error) {
	vs, err := database.Select[Version](ctx, q, "versions", "title_id = ? ORDER BY is_main DESC, id", titleID)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT v.id, s.id, s.state, coalesce(e.source_id, ''),
			(SELECT count(*) FROM files f WHERE f.version_id = v.id AND f.role = 'main' AND f.state = 'present' AND f.slot_ids != '[]')
		FROM versions v JOIN slots s ON s.version_id = v.id LEFT JOIN book_editions e ON e.id = v.book_edition_id WHERE v.title_id = ?`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[int64]BookCopy{}
	for rows.Next() {
		var id int64
		var c BookCopy
		if err := rows.Scan(&id, &c.SlotID, &c.SlotState, &c.SourceID, &c.Files); err != nil {
			return nil, err
		}
		by[id] = c
	}
	var out []BookCopy
	for _, v := range vs {
		c := by[v.ID]
		c.Version = v
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutBookInFolderTx says where a book's Version, which has no file yet, finds
// the ones that are there already.
func PutBookInFolderTx(ctx context.Context, tx *sql.Tx, versionID, libraryFolderID int64, folder string) error {
	_, err := tx.ExecContext(ctx, "UPDATE versions SET library_folder_id = ?, folder_name = ? WHERE id = ?", libraryFolderID, folder, versionID)
	return err
}

// FillBookTx gives a book's Version files that are on disk: each becomes a File
// of its Slot, or is brought up to date, and the Slot is in the Library.
func FillBookTx(ctx context.Context, tx *sql.Tx, c BookCopy, files []File, why string, now time.Time, by database.Actor) error {
	for i := range files {
		f := files[i]
		f.VersionID, f.SlotIDs = c.ID, []int64{c.SlotID}
		if err := SaveBookFileTx(ctx, tx, c.LibraryFolderID, &f, now, by); err != nil {
			return err
		}
		if i == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE slots SET file_id = coalesce(file_id, ?), good_enough = 1, state = 'in_library', last_reason = ?, held_release_id = NULL, updated_at = ?, updated_by = ?
				WHERE id = ? AND state IN ('not_out_yet', 'wanted', 'chosen', 'held', 'failed', 'rejected', 'needs_a_decision', 'removed', 'in_library', 'better_wanted')`,
				f.ID, why, database.FormatTime(now), actorJSON(by), c.SlotID); err != nil {
				return err
			}
		}
	}
	return SetBookFirstFileTx(ctx, tx, c.ID)
}

// MoveBookFilesTx follows files of a book's Version to where they are now: to
// gives each File's new path. A file another record has stays where it was.
// When folder is given the Version is in that folder now.
func MoveBookFilesTx(ctx context.Context, tx *sql.Tx, v Version, to map[int64]string, folder *string, now time.Time, by database.Actor) error {
	for id, rel := range to {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET relative_path = ?1, state = 'present', checked_at = ?2, updated_at = ?2, updated_by = ?3 WHERE id = ?4 AND version_id = ?5
			AND NOT EXISTS (SELECT 1 FROM files f JOIN versions v ON v.id = f.version_id WHERE v.library_folder_id = ?6 AND f.relative_path = ?1 AND f.state IN ('present', 'missing'))`,
			rel, database.FormatTime(now), actorJSON(by), id, v.ID, v.LibraryFolderID); err != nil {
			return err
		}
	}
	if folder != nil {
		if err := PutBookInFolderTx(ctx, tx, v.ID, v.LibraryFolderID, *folder); err != nil {
			return err
		}
		for _, f := range []string{v.FolderName, *folder} {
			if err := ShareBookFolderTx(tx, v.LibraryFolderID, f); err != nil {
				return err
			}
		}
	}
	return SetBookFirstFileTx(ctx, tx, v.ID)
}

// SetBookFilesStateTx marks files of a book's Version present or missing.
func SetBookFilesStateTx(ctx context.Context, tx *sql.Tx, versionID int64, ids []int64, state string, now time.Time, by database.Actor) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE files SET state = ?1, checked_at = ?2, updated_at = ?2, updated_by = ?3 WHERE id = ?4 AND version_id = ?5",
			state, database.FormatTime(now), actorJSON(by), id, versionID); err != nil {
			return err
		}
	}
	return SetBookFirstFileTx(ctx, tx, versionID)
}

// DropMissingBookFilesTx takes out the missing files of a book's Version that
// others took the place of: those with an id in ids, or all when it is nil.
func DropMissingBookFilesTx(ctx context.Context, tx *sql.Tx, versionID int64, ids []int64) error {
	files, err := database.Select[File](ctx, tx, "files", "version_id = ? AND state = 'missing' AND slot_ids != '[]'", versionID)
	if err != nil {
		return err
	}
	for _, f := range files {
		if ids != nil && !slices.Contains(ids, f.ID) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE id = ?", f.ID); err != nil {
			return err
		}
	}
	return SetBookFirstFileTx(ctx, tx, versionID)
}

// BookNamesOf are the names a book goes by, its title first, its authors
// and its places in series.
func BookNamesOf(ctx context.Context, q database.Lister, titleID int64) (names, authors []string, series []BookInSeries, err error) {
	rows, err := q.QueryContext(ctx, `SELECT 0, name, '' FROM titles WHERE id = ?1 UNION ALL SELECT 1, name, '' FROM book_editions WHERE title_id = ?1 AND name != ''
		UNION ALL SELECT 2, a.name, '' FROM book_authors a JOIN book_author_titles l ON l.author_id = a.id WHERE l.title_id = ?1
		UNION ALL SELECT 3, s.name, coalesce(l.position, '') FROM book_series s JOIN book_series_titles l ON l.series_id = s.id WHERE l.title_id = ?1`, titleID)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind int
		var name, place string
		if err := rows.Scan(&kind, &name, &place); err != nil {
			return nil, nil, nil, err
		}
		switch {
		case kind == 2:
			authors = append(authors, name)
		case kind == 3:
			series = append(series, BookInSeries{BookSeries: BookSeries{Name: name}, Place: BookSeriesTitle{Position: place}})
		case !slices.Contains(names, name):
			names = append(names, name)
		}
	}
	return names, authors, series, rows.Err()
}

// BookNamingMeta holds the first author, main series and editions of a book
// for building its folder and file names.
type BookNamingMeta struct {
	Author       string
	AuthorSort   string
	Series       string
	SeriesNumber string
	Editions     []BookEdition
}

// BookNamingMetaOf reads the author, main series and editions of a book.
func BookNamingMetaOf(ctx context.Context, q database.Lister, titleID int64) (BookNamingMeta, error) {
	var out BookNamingMeta
	rows, err := q.QueryContext(ctx, `SELECT a.name, a.sort_name FROM book_authors a
		JOIN book_author_titles l ON l.author_id = a.id WHERE l.title_id = ? ORDER BY l.position, a.id LIMIT 1`, titleID)
	if err != nil {
		return out, err
	}
	if rows.Next() {
		err = rows.Scan(&out.Author, &out.AuthorSort)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	rows, err = q.QueryContext(ctx, `SELECT s.name, l.position FROM book_series s
		JOIN book_series_titles l ON l.series_id = s.id WHERE l.title_id = ? AND l.is_main = 1 LIMIT 1`, titleID)
	if err != nil {
		return out, err
	}
	if rows.Next() {
		err = rows.Scan(&out.Series, &out.SeriesNumber)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	out.Editions, err = BookEditions(ctx, q, titleID)
	return out, err
}

// BookRenameFolderTx updates a book Version's folder when a rename moves its
// files to another folder, and updates shared_folder marks on both folders.
func BookRenameFolderTx(ctx context.Context, tx *sql.Tx, versionID int64, oldDir, newDir string) (bool, error) {
	if oldDir == newDir || newDir == "" || newDir == "." {
		return false, nil
	}
	var lfID int64
	var bookFmt, cur string
	err := tx.QueryRowContext(ctx, "SELECT library_folder_id, book_format, folder_name FROM versions WHERE id = ?", versionID).Scan(&lfID, &bookFmt, &cur)
	if err != nil || bookFmt == "" {
		return false, err
	}
	if cur != oldDir {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE versions SET folder_name = ? WHERE id = ?", newDir, versionID); err != nil {
		return false, err
	}
	if err := ShareBookFolderTx(tx, lfID, oldDir); err != nil {
		return false, err
	}
	if err := ShareBookFolderTx(tx, lfID, newDir); err != nil {
		return false, err
	}
	return true, nil
}

// BookFolderMoveInfo checks whether toRel belongs to a book Version whose
// folder is now path.Dir(toRel), returning its Library folder id and root.
func BookFolderMoveInfo(ctx context.Context, q database.Querier, toRel string) (lfID int64, root string, ok bool) {
	err := q.QueryRowContext(ctx, `SELECT v.library_folder_id, lf.path FROM files f JOIN versions v ON v.id = f.version_id
		JOIN library_folders lf ON lf.id = v.library_folder_id
		WHERE lower(f.relative_path) = lower(?) AND f.relative_path = ? AND v.folder_name = ? AND lf.kind = 'book' LIMIT 1`,
		toRel, toRel, path.Dir(toRel)).Scan(&lfID, &root)
	return lfID, root, err == nil
}

// BookFolderHasLiveMain reports whether any live main File still sits under
// dir (relative to the Library folder lfID).
func BookFolderHasLiveMain(ctx context.Context, q database.Querier, lfID int64, dir string) (bool, error) {
	esc := strings.NewReplacer(`!`, `!!`, "%", `!%`, "_", `!_`).Replace(dir)
	var has bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM files f JOIN versions v ON v.id = f.version_id
		WHERE v.library_folder_id = ? AND f.role = 'main' AND f.state IN ('present', 'missing') AND f.slot_ids != '[]'
		AND lower(f.relative_path) LIKE lower(?) ESCAPE '!')`, lfID, esc+"/%").Scan(&has)
	return has, err
}

// BookCompanionRowsIn lists non-main or unlinked found Files under dir of lfID.
func BookCompanionRowsIn(ctx context.Context, q database.Lister, lfID int64, dir string) (map[int64]string, error) {
	esc := strings.NewReplacer(`!`, `!!`, "%", `!%`, "_", `!_`).Replace(dir)
	rows, err := q.QueryContext(ctx, `SELECT f.id, f.relative_path FROM files f JOIN versions v ON v.id = f.version_id
		WHERE v.library_folder_id = ? AND (f.role != 'main' OR (f.origin = 'found' AND f.slot_ids = '[]'))
		AND lower(f.relative_path) LIKE lower(?) ESCAPE '!'`, lfID, esc+"/%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// MoveFileRowsTx updates relative_path for moved companion or note files.
func MoveFileRowsTx(ctx context.Context, tx *sql.Tx, moved map[int64]string) error {
	for id, np := range moved {
		if _, err := tx.ExecContext(ctx, "UPDATE files SET relative_path = ? WHERE id = ?", np, id); err != nil {
			return err
		}
	}
	return nil
}

// PresentBookFilesOfVersion lists all live (present) Files belonging to a
// book's Version, main files first, then companion extras.
func PresentBookFilesOfVersion(ctx context.Context, q database.Lister, versionID int64) ([]File, error) {
	return database.Select[File](ctx, q, "files", `version_id = ? AND state = 'present' AND slot_ids != '[]'
		ORDER BY role != 'main', coalesce(json_extract(media_info, '$.part'), 0), id`, versionID)
}

// ReplaceBookImport describes the atomic database update after every file of a
// book download has been placed on disk.
type ReplaceBookImport struct {
	VersionID       int64
	LibraryFolderID int64
	SlotID          int64
	OldFolder       string
	NewFolder       string
	NewMain         []File
	NewExtras       []File
	OldReplaced     map[int64]string // old file ID -> holding relative path
	GoodEnough      bool
	KeepUpToDate    bool
	Reason          string
	Now             time.Time
	By              database.Actor
}

// ReplaceBookImportTx marks old Files of the Version replaced, inserts all
// newly placed main and companion Files with parent_file_id linked to part 1,
// updates Version.folder_name and shared_folder, and moves the Slot to
// in_library (or better_wanted when below good enough and kept up to date).
// Returns the first inserted File ID and final SlotState.
func ReplaceBookImportTx(ctx context.Context, tx *sql.Tx, in ReplaceBookImport) (firstID int64, slotTo SlotState, err error) {
	nowStr := database.FormatTime(in.Now)
	byStr := actorJSON(in.By)
	for id, rel := range in.OldReplaced {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET state = 'replaced', relative_path = ?, slot_ids = '[]', parent_file_id = NULL, updated_at = ?, updated_by = ? WHERE id = ?`,
			rel, nowStr, byStr, id); err != nil {
			return 0, "", err
		}
	}
	for i := range in.NewMain {
		f := in.NewMain[i]
		f.VersionID = in.VersionID
		f.SlotIDs = []int64{in.SlotID}
		if i > 0 && firstID > 0 {
			pid := firstID
			f.ParentFileID = &pid
		}
		if f.Protected, err = TakeNotesAtTx(ctx, tx, in.VersionID, f.RelativePath); err != nil {
			return 0, "", err
		}
		id, err := database.Insert(tx, "files", &f, in.By)
		if err != nil {
			return 0, "", err
		}
		if i == 0 {
			firstID = id
		}
	}
	for i := range in.NewExtras {
		f := in.NewExtras[i]
		f.VersionID = in.VersionID
		f.SlotIDs = []int64{in.SlotID}
		if firstID > 0 {
			pid := firstID
			f.ParentFileID = &pid
		}
		if _, err := database.Insert(tx, "files", &f, in.By); err != nil {
			return 0, "", err
		}
	}
	if in.NewFolder != "" && in.NewFolder != in.OldFolder {
		if err := PutBookInFolderTx(ctx, tx, in.VersionID, in.LibraryFolderID, in.NewFolder); err != nil {
			return 0, "", err
		}
	}
	for _, folder := range []string{in.OldFolder, in.NewFolder} {
		if folder != "" {
			if err := ShareBookFolderTx(tx, in.LibraryFolderID, folder); err != nil {
				return 0, "", err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE slots SET file_id = ?, active_download_id = NULL, good_enough = ?, held_release_id = NULL WHERE id = ?`,
		firstID, in.GoodEnough, in.SlotID); err != nil {
		return 0, "", err
	}
	slotTo = SlotInLibrary
	if err := MoveSlotTx(tx, in.SlotID, slotTo, in.Reason, in.By); err != nil {
		return 0, "", err
	}
	if !in.GoodEnough && in.KeepUpToDate {
		slotTo = SlotBetterWanted
		if err := MoveSlotTx(tx, in.SlotID, slotTo, in.Reason+"; below good enough, so a better copy is sought", in.By); err != nil {
			return 0, "", err
		}
	}
	return firstID, slotTo, nil
}
