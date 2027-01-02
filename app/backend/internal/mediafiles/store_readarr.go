package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ReadarrAuthorRow is one author in the Library as the Readarr API lists it.
type ReadarrAuthorRow struct {
	ID            int64
	SourceID      string
	Name          string
	SortName      string
	Overview      string
	BookCount      int
	BooksWithFiles int
	BookFileCount  int
	SizeOnDisk     int64
	Added         time.Time
	RootFolder    string
	Monitored     bool
}

// ReadarrBookRow is one book in the Library as the Readarr API lists it.
type ReadarrBookRow struct {
	ID             int64
	SourceID       string
	Title          string
	Year           int
	Overview       string
	Genres         []string
	Monitored      bool
	Added          time.Time
	AuthorID       int64
	AuthorSourceID string
	AuthorName     string
	AuthorSortName string
	ReleaseDate    string
	PageCount      int
	FileCount      int
	SizeOnDisk     int64
	Missing        bool
	CutoffUnmet    bool
	Grabbed        bool
	FolderPath     string
	QualityID      int64
}

// ReadarrFileRow is one present main book file for `/readarr/api/v1/bookfile`.
type ReadarrFileRow struct {
	ID        int64
	BookID    int64
	AuthorID  int64
	Path      string
	Size      int64
	Format    string
	Added     time.Time
	QualityID int64
}

// ReadarrAuthors lists authors that have at least one active book in the Library.
func ReadarrAuthors(ctx context.Context, db database.Lister, authorID int64) ([]ReadarrAuthorRow, error) {
	where := "t.kind = 'book' AND t.state != 'removed'"
	var args []any
	if authorID > 0 {
		where += " AND a.id = ?"
		args = append(args, authorID)
	}
	rows, err := db.QueryContext(ctx, `SELECT a.id, COALESCE(a.source_id, ''), a.name, COALESCE(a.sort_name, a.name),
		'', COUNT(DISTINCT t.id),
		COALESCE((SELECT COUNT(DISTINCT t2.id) FROM book_author_titles bat2
			JOIN titles t2 ON t2.id = bat2.title_id AND t2.kind = 'book' AND t2.state != 'removed'
			JOIN versions v2 ON v2.title_id = t2.id
			JOIN files f ON f.version_id = v2.id AND f.state = 'present' AND f.role = 'main' AND f.parent_file_id IS NULL
			WHERE bat2.author_id = a.id), 0),
		COALESCE((SELECT COUNT(DISTINCT f.id) FROM book_author_titles bat2
			JOIN titles t2 ON t2.id = bat2.title_id AND t2.kind = 'book' AND t2.state != 'removed'
			JOIN versions v2 ON v2.title_id = t2.id
			JOIN files f ON f.version_id = v2.id AND f.state = 'present' AND f.role = 'main' AND f.parent_file_id IS NULL
			WHERE bat2.author_id = a.id), 0),
		COALESCE((SELECT SUM(f.size) FROM book_author_titles bat2
			JOIN titles t2 ON t2.id = bat2.title_id AND t2.kind = 'book' AND t2.state != 'removed'
			JOIN versions v2 ON v2.title_id = t2.id
			JOIN files f ON f.version_id = v2.id AND f.state = 'present' AND f.role = 'main'
			WHERE bat2.author_id = a.id), 0),
		MIN(t.created_at),
		COALESCE((SELECT lf.path FROM book_author_titles bat3
			JOIN titles t3 ON t3.id = bat3.title_id AND t3.kind = 'book' AND t3.state != 'removed'
			JOIN versions v3 ON v3.title_id = t3.id
			JOIN library_folders lf ON lf.id = v3.library_folder_id
			WHERE bat3.author_id = a.id ORDER BY v3.is_main DESC, v3.id LIMIT 1), ''),
		MAX(t.keep_up_to_date)
		FROM book_authors a
		JOIN book_author_titles bat ON bat.author_id = a.id
		JOIN titles t ON t.id = bat.title_id
		WHERE `+where+`
		GROUP BY a.id
		ORDER BY a.sort_name, a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReadarrAuthorRow{}
	for rows.Next() {
		var r ReadarrAuthorRow
		var added string
		var mon int
		if err := rows.Scan(&r.ID, &r.SourceID, &r.Name, &r.SortName, &r.Overview, &r.BookCount,
			&r.BooksWithFiles, &r.BookFileCount, &r.SizeOnDisk, &added, &r.RootFolder, &mon); err != nil {
			return nil, err
		}
		r.SourceID = strings.TrimPrefix(r.SourceID, BookIDKey+":")
		r.Added, _ = time.Parse(time.RFC3339Nano, added)
		r.Monitored = mon > 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadarrBooks lists books in the Library, optionally filtered by authorID, titleID or foreignBookID.
func ReadarrBooks(ctx context.Context, db database.Lister, authorID, titleID int64, foreignID string) ([]ReadarrBookRow, error) {
	where := "t.kind = 'book' AND t.state != 'removed'"
	var args []any
	if authorID > 0 {
		where += " AND EXISTS (SELECT 1 FROM book_author_titles bx WHERE bx.title_id = t.id AND bx.author_id = ?)"
		args = append(args, authorID)
	}
	if titleID > 0 {
		where += " AND t.id = ?"
		args = append(args, titleID)
	}
	if foreignID != "" {
		clean := strings.TrimPrefix(strings.TrimSpace(foreignID), BookIDKey+":")
		where += " AND COALESCE(json_extract(t.source_ids, '$." + BookIDKey + "'), '') = ?"
		args = append(args, clean)
	}
	rows, err := db.QueryContext(ctx, `SELECT t.id, COALESCE(json_extract(t.source_ids, '$.`+BookIDKey+`'), ''),
		t.name, COALESCE(t.year, 0), COALESCE(t.overview, ''), COALESCE(t.genres, '[]'),
		t.keep_up_to_date, t.created_at,
		COALESCE((SELECT a.id FROM book_author_titles bat JOIN book_authors a ON a.id = bat.author_id WHERE bat.title_id = t.id ORDER BY bat.position, bat.author_id LIMIT 1), 0),
		COALESCE((SELECT a.source_id FROM book_author_titles bat JOIN book_authors a ON a.id = bat.author_id WHERE bat.title_id = t.id ORDER BY bat.position, bat.author_id LIMIT 1), ''),
		COALESCE((SELECT a.name FROM book_author_titles bat JOIN book_authors a ON a.id = bat.author_id WHERE bat.title_id = t.id ORDER BY bat.position, bat.author_id LIMIT 1), ''),
		COALESCE((SELECT COALESCE(a.sort_name, a.name) FROM book_author_titles bat JOIN book_authors a ON a.id = bat.author_id WHERE bat.title_id = t.id ORDER BY bat.position, bat.author_id LIMIT 1), ''),
		COALESCE((SELECT COALESCE(be.release_date, '') FROM book_editions be WHERE be.title_id = t.id AND be.release_date IS NOT NULL AND be.release_date != '' ORDER BY be.id LIMIT 1), ''),
		0,
		COALESCE((SELECT COUNT(*) FROM versions v JOIN files f ON f.version_id = v.id WHERE v.title_id = t.id AND f.state = 'present' AND f.role = 'main' AND f.parent_file_id IS NULL), 0),
		COALESCE((SELECT SUM(f.size) FROM versions v JOIN files f ON f.version_id = v.id WHERE v.title_id = t.id AND f.state = 'present' AND f.role = 'main'), 0),
		EXISTS (SELECT 1 FROM items i JOIN slots s ON s.item_id = i.id WHERE i.title_id = t.id AND s.state IN ('wanted', 'searching', 'held') AND s.file_id IS NULL),
		EXISTS (SELECT 1 FROM items i JOIN slots s ON s.item_id = i.id WHERE i.title_id = t.id AND s.state = 'better_wanted'),
		EXISTS (SELECT 1 FROM items i JOIN slots s ON s.item_id = i.id WHERE i.title_id = t.id AND s.active_download_id IS NOT NULL),
		COALESCE((SELECT lf.path FROM versions v JOIN library_folders lf ON lf.id = v.library_folder_id WHERE v.title_id = t.id ORDER BY v.is_main DESC, v.id LIMIT 1), ''),
		COALESCE((SELECT v.pick_rules_id FROM versions v WHERE v.title_id = t.id ORDER BY v.is_main DESC, v.id LIMIT 1), 0)
		FROM titles t
		WHERE `+where+`
		ORDER BY t.sort_name, t.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReadarrBookRow{}
	for rows.Next() {
		var r ReadarrBookRow
		var genresRaw, added string
		var mon int
		if err := rows.Scan(&r.ID, &r.SourceID, &r.Title, &r.Year, &r.Overview, &genresRaw, &mon, &added,
			&r.AuthorID, &r.AuthorSourceID, &r.AuthorName, &r.AuthorSortName,
			&r.ReleaseDate, &r.PageCount, &r.FileCount, &r.SizeOnDisk,
			&r.Missing, &r.CutoffUnmet, &r.Grabbed, &r.FolderPath, &r.QualityID); err != nil {
			return nil, err
		}
		r.AuthorSourceID = strings.TrimPrefix(r.AuthorSourceID, BookIDKey+":")
		r.Monitored = mon > 0
		r.Added, _ = time.Parse(time.RFC3339Nano, added)
		_ = json.Unmarshal([]byte(genresRaw), &r.Genres)
		if r.Genres == nil {
			r.Genres = []string{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadarrBookFiles lists present main book files, optionally filtered by bookID or authorID.
func ReadarrBookFiles(ctx context.Context, db database.Lister, bookID, authorID int64) ([]ReadarrFileRow, error) {
	where := "t.kind = 'book' AND t.state != 'removed' AND f.state = 'present' AND f.role = 'main' AND f.parent_file_id IS NULL"
	var args []any
	if bookID > 0 {
		where += " AND t.id = ?"
		args = append(args, bookID)
	}
	if authorID > 0 {
		where += " AND EXISTS (SELECT 1 FROM book_author_titles bat WHERE bat.title_id = t.id AND bat.author_id = ?)"
		args = append(args, authorID)
	}
	rows, err := db.QueryContext(ctx, `SELECT f.id, t.id,
		COALESCE((SELECT bat.author_id FROM book_author_titles bat WHERE bat.title_id = t.id ORDER BY bat.position, bat.author_id LIMIT 1), 0),
		lf.path, f.relative_path,
		f.size + COALESCE((SELECT SUM(c.size) FROM files c WHERE c.parent_file_id = f.id AND c.state = 'present'), 0),
		COALESCE(v.book_format, ''), f.added_at, v.pick_rules_id
		FROM files f
		JOIN versions v ON v.id = f.version_id
		JOIN library_folders lf ON lf.id = v.library_folder_id
		JOIN titles t ON t.id = v.title_id
		WHERE `+where+`
		ORDER BY f.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReadarrFileRow{}
	for rows.Next() {
		var r ReadarrFileRow
		var root, rel, added string
		if err := rows.Scan(&r.ID, &r.BookID, &r.AuthorID, &root, &rel, &r.Size, &r.Format, &added, &r.QualityID); err != nil {
			return nil, err
		}
		r.Path = filepath.Join(root, filepath.FromSlash(rel))
		r.Added, _ = time.Parse(time.RFC3339Nano, added)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReadarrBookSlots lists the Slots of books (by bookIDs or authorID) for Readarr search commands.
func ReadarrBookSlots(ctx context.Context, db database.Lister, bookIDs []int64, authorID int64) ([]Slot, error) {
	where := "t.kind = 'book' AND t.state != 'removed'"
	var args []any
	if len(bookIDs) > 0 {
		where += " AND t.id IN (SELECT value FROM json_each(?))"
		args = append(args, idsJSON(bookIDs))
	} else if authorID > 0 {
		where += " AND EXISTS (SELECT 1 FROM book_author_titles bat WHERE bat.title_id = t.id AND bat.author_id = ?)"
		args = append(args, authorID)
	} else {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.item_id, s.version_id, s.state
		FROM slots s
		JOIN items i ON i.id = s.item_id
		JOIN titles t ON t.id = i.title_id
		WHERE `+where+`
		ORDER BY s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Slot
	for rows.Next() {
		var sl Slot
		if err := rows.Scan(&sl.ID, &sl.ItemID, &sl.VersionID, &sl.State); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

// ReadarrBookAuthorID returns the first author ID of a book title, or 0.
func ReadarrBookAuthorID(ctx context.Context, db database.Querier, titleID int64) int64 {
	var id int64
	_ = db.QueryRowContext(ctx, `SELECT author_id FROM book_author_titles WHERE title_id = ? ORDER BY position, author_id LIMIT 1`, titleID).Scan(&id)
	return id
}

// ReadarrPickRules lists Pick rules for ebook and audiobook forms.
func ReadarrPickRules(ctx context.Context, db database.Lister) ([]PickRules, error) {
	return database.Select[PickRules](ctx, db, "pick_rules", "kinds LIKE '%ebook%' OR kinds LIKE '%audiobook%' ORDER BY id")
}

// ReadarrSetBookMonitored updates keep_up_to_date on a book title.
func ReadarrSetBookMonitored(ctx context.Context, s *database.Store, id int64, monitored bool, by database.Actor) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE titles SET keep_up_to_date = ?, updated_at = ?, updated_by = ? WHERE id = ? AND kind = 'book' AND state != 'removed'",
			monitored, database.FormatTime(time.Now().UTC()), actorJSON(by), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return database.ErrNotFound
		}
		return nil
	})
}
