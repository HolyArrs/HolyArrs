package backups

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Walk G6: backup and restore keep every books record intact (books, forms,
// 80-part child files, authors, series, editions with ISBN/ASIN, follows,
// requests, folders and naming).
func TestBooksBackupAndRestoreRoundTrip(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	m, s, _, dir := setup(t)
	ctx := context.Background()

	// Seed owner, books folder, naming, book with ebook + 80-part audiobook,
	// author, series, editions (ISBN/ASIN), author follow, and book ask.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		ts := "2026-10-13T03:00:00Z"
		if _, err := tx.Exec(`INSERT INTO users (id, created_at, created_by, updated_at, updated_by, name, role, state, password_hash)
			VALUES (1, ?, '{}', ?, '{}', 'owner', 'owner', 'active', '')`, ts, ts); err != nil {
			return err
		}
		lf := &mediafiles.LibraryFolder{Path: "/books", Kind: "book", Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		if _, err := database.Insert(tx, "library_folders", lf, domain.System); err != nil {
			return err
		}
		var eRule, aRule int64
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"ebook"%' LIMIT 1`).Scan(&eRule)
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"audiobook"%' LIMIT 1`).Scan(&aRule)

		// Custom book naming pattern.
		if _, err := tx.Exec(`INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by)
			VALUES ('where_files_go', 'book_folder_pattern', '{author}/{title} ({year})', ?, '{}', ?, '{}')
			ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value`, ts, ts); err != nil {
			return err
		}

		// Two books.
		for _, bk := range []struct {
			id, title, isbn, asin string
			parts                 int
		}{
			{"bk-salt", "The Salt Lantern", "9780000000001", "B00SALT001", 1},
			{"bk-obs", "The Drowned Observatory", "9780000000002", "B00OBS0002", 80},
		} {
			res, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, keep_up_to_date, new_parts_policy, release_gate, gate_driver, music_types, why_added, artwork, state, tags)
				VALUES (?, '{}', ?, '{}', 'book', ?, ?, ?, 'holyarrs', 1, 'all', 'released', 'none', '[]', 'by_hand', '[]', 'active', '[]')`,
				ts, ts, bk.title, bk.title, fmt.Sprintf(`{"holyarrs":%q,"openlibrary":"OL1W"}`, bk.id))
			if err != nil {
				return err
			}
			tid, _ := res.LastInsertId()
			res, err = tx.Exec(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind, keep_up_to_date) VALUES (?, '{}', ?, '{}', ?, 'book', 1)`, ts, ts, tid)
			if err != nil {
				return err
			}
			iid, _ := res.LastInsertId()

			// Ebook + audiobook editions with ISBN/ASIN.
			if _, err := tx.Exec(`INSERT INTO book_editions (created_at, created_by, updated_at, updated_by, title_id, source_id, format, name, isbns, asins, narrators)
				VALUES (?, '{}', ?, '{}', ?, ?, 'ebook', ?, ?, '[]', '[]')`,
				ts, ts, tid, "holyarrs:ed-e-"+bk.id, bk.title, fmt.Sprintf(`[%q]`, bk.isbn)); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO book_editions (created_at, created_by, updated_at, updated_by, title_id, source_id, format, name, isbns, asins, narrators)
				VALUES (?, '{}', ?, '{}', ?, ?, 'audiobook', ?, '[]', ?, '["Imogen Vale"]')`,
				ts, ts, tid, "holyarrs:ed-a-"+bk.id, bk.title, fmt.Sprintf(`[%q]`, bk.asin)); err != nil {
				return err
			}

			// Ebook Version + File + Slot.
			res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main, audio_languages, book_format)
				VALUES (?, '{}', ?, '{}', ?, 'Ebook', ?, ?, ?, 1, 1, '[]', 'ebook')`, ts, ts, tid, eRule, lf.ID, bk.title)
			if err != nil {
				return err
			}
			evid, _ := res.LastInsertId()
			res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, role, size, quality, state, added_at, origin, placed_by)
				VALUES (?, '{}', ?, '{}', ?, ?, 'main', 2048, '{"source":"epub"}', 'present', ?, 'imported', 'copy')`, ts, ts, evid, bk.title+"/"+bk.title+".epub", ts)
			if err != nil {
				return err
			}
			efid, _ := res.LastInsertId()
			if _, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id) VALUES (?, '{}', ?, '{}', ?, ?, 'in_library', ?)`, ts, ts, iid, evid, efid); err != nil {
				return err
			}

			// Audiobook Version + N child Files + Slot.
			res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main, audio_languages, book_format)
				VALUES (?, '{}', ?, '{}', ?, 'Audiobook', ?, ?, ?, 1, 0, '[]', 'audiobook')`, ts, ts, tid, aRule, lf.ID, bk.title)
			if err != nil {
				return err
			}
			avid, _ := res.LastInsertId()
			var parentID int64
			for i := 0; i < bk.parts; i++ {
				var pArg any
				if i > 0 {
					pArg = parentID
				}
				res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, parent_file_id, relative_path, role, size, quality, media_info, state, added_at, origin, placed_by)
					VALUES (?, '{}', ?, '{}', ?, ?, ?, 'main', 1024, '{"source":"mp3"}', ?, 'present', ?, 'imported', 'copy')`,
					ts, ts, avid, pArg, fmt.Sprintf("%s/Part %02d.mp3", bk.title, i+1), fmt.Sprintf(`{"part":%d}`, i+1), ts)
				if err != nil {
					return err
				}
				fid, _ := res.LastInsertId()
				if i == 0 {
					parentID = fid
				}
			}
			if _, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id) VALUES (?, '{}', ?, '{}', ?, ?, 'in_library', ?)`, ts, ts, iid, avid, parentID); err != nil {
				return err
			}
		}

		// Author & series linked to books.
		res, err := tx.Exec(`INSERT INTO book_authors (created_at, created_by, updated_at, updated_by, source_id, name, sort_name) VALUES (?, '{}', ?, '{}', 'holyarrs:au-mara', 'Mara Ellwood', 'Ellwood, Mara')`, ts, ts)
		if err != nil {
			return err
		}
		aid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO book_series (created_at, created_by, updated_at, updated_by, source_id, name) VALUES (?, '{}', ?, '{}', 'holyarrs:se-tide', 'The Tidewater Lamps')`, ts, ts)
		if err != nil {
			return err
		}
		sid, _ := res.LastInsertId()
		if _, err := tx.Exec(`INSERT INTO book_author_titles (author_id, title_id, position) SELECT ?, id, 0 FROM titles WHERE kind = 'book'`, aid); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO book_series_titles (series_id, title_id, position, sort_position, is_main) SELECT ?, id, '1', 1.0, 1 FROM titles WHERE kind = 'book'`, sid); err != nil {
			return err
		}

		// Author follow + book request.
		if _, err := tx.Exec(`INSERT INTO book_set_follows (user_id, kind, source_id, name, auto_add, formats, library_folder_id, ebook_rules_id, audiobook_rules_id, created_at)
			VALUES (1, 'author', 'au-mara', 'Mara Ellwood', 1, '["ebook","audiobook"]', 0, 0, 0, ?)`, ts); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO asks (created_at, created_by, updated_at, updated_by, kind, tmdb_id, ref, name, state, asked_by, asked_at, book_format)
			VALUES (?, '{}', ?, '{}', 'book', 0, 'holyarrs:bk-glass', 'The Glass Harbour', 'asked', 1, ?, 'audiobook')`, ts, ts, ts); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	type dump struct {
		books, versions, files, childFiles, authors, series, editions, follows, asks, folders int
		naming                                                                                string
	}
	readDump := func(st *database.Store) dump {
		var d dump
		r := st.Read()
		_ = r.QueryRow(`SELECT count(*) FROM titles WHERE kind = 'book'`).Scan(&d.books)
		_ = r.QueryRow(`SELECT count(*) FROM versions WHERE book_format IN ('ebook', 'audiobook')`).Scan(&d.versions)
		_ = r.QueryRow(`SELECT count(*) FROM files`).Scan(&d.files)
		_ = r.QueryRow(`SELECT count(*) FROM files WHERE parent_file_id IS NOT NULL`).Scan(&d.childFiles)
		_ = r.QueryRow(`SELECT count(*) FROM book_authors`).Scan(&d.authors)
		_ = r.QueryRow(`SELECT count(*) FROM book_series`).Scan(&d.series)
		_ = r.QueryRow(`SELECT count(*) FROM book_editions WHERE isbns != '[]' OR asins != '[]'`).Scan(&d.editions)
		_ = r.QueryRow(`SELECT count(*) FROM book_set_follows`).Scan(&d.follows)
		_ = r.QueryRow(`SELECT count(*) FROM asks WHERE kind = 'book'`).Scan(&d.asks)
		_ = r.QueryRow(`SELECT count(*) FROM library_folders WHERE kind = 'book'`).Scan(&d.folders)
		_ = r.QueryRow(`SELECT value FROM settings WHERE grp = 'where_files_go' AND key = 'book_folder_pattern'`).Scan(&d.naming)
		return d
	}

	before := readDump(s)
	if before.books != 2 || before.versions != 4 || before.files != 83 || before.childFiles != 79 ||
		before.authors != 1 || before.series != 1 || before.editions != 4 || before.follows != 1 ||
		before.asks != 1 || before.folders != 1 || before.naming != "{author}/{title} ({year})" {
		t.Fatalf("unexpected seed dump: %+v", before)
	}

	// Create backup, then delete books, follow, request and change naming.
	b, err := m.Create(ctx, KindManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM slots`,
			`DELETE FROM files WHERE parent_file_id IS NOT NULL`,
			`DELETE FROM files`,
			`DELETE FROM versions`,
			`DELETE FROM items`,
			`DELETE FROM titles WHERE kind = 'book'`,
			`DELETE FROM book_set_follows`,
			`DELETE FROM asks WHERE kind = 'book'`,
			`UPDATE settings SET value = '{title}' WHERE grp = 'where_files_go' AND key = 'book_folder_pattern'`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if mid := readDump(s); mid.books != 0 || mid.follows != 0 || mid.asks != 0 {
		t.Fatalf("expected deleted data before restore, got %+v", mid)
	}

	// Stage, close, apply restore, reopen, and verify exact match with before!
	f, err := os.Open(b.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Stage(ctx, f); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	done, err := ApplyStaged(dir)
	if err != nil || !done {
		t.Fatalf("ApplyStaged: done=%v err=%v", done, err)
	}
	s2, err := database.Open(dir, database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if after := readDump(s2); after != before {
		t.Fatalf("restored dump differs!\nbefore: %+v\nafter:  %+v", before, after)
	}
}
