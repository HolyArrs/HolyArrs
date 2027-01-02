package requests

// Statements of follows_books.go. The text is the exact SQL the server runs.
const (
	upsertBookFollowSQL = `INSERT INTO book_follows (user_id, book_id, name, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET name = CASE WHEN excluded.name != '' THEN excluded.name ELSE book_follows.name END`
	deleteBookFollowSQL = `DELETE FROM book_follows WHERE user_id = ? AND book_id = ?`
	hasBookFollowSQL    = `SELECT count(*) FROM book_follows WHERE user_id = ? AND book_id = ?`
	myBookFollowsSQL    = `SELECT bf.book_id, bf.name, bf.created_at FROM book_follows bf WHERE bf.user_id = ? ORDER BY bf.name, bf.book_id`

	upsertBookSetFollowSQL = `INSERT INTO book_set_follows (user_id, kind, source_id, name, auto_add, formats, library_folder_id, ebook_rules_id, audiobook_rules_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, kind, source_id) DO UPDATE SET
			name = CASE WHEN excluded.name != '' THEN excluded.name ELSE book_set_follows.name END,
			auto_add = excluded.auto_add,
			formats = excluded.formats,
			library_folder_id = excluded.library_folder_id,
			ebook_rules_id = excluded.ebook_rules_id,
			audiobook_rules_id = excluded.audiobook_rules_id`
	deleteBookSetFollowSQL = `DELETE FROM book_set_follows WHERE user_id = ? AND kind = ? AND source_id = ?`
	getBookSetFollowSQL    = `SELECT kind, source_id, name, auto_add, formats, library_folder_id, ebook_rules_id, audiobook_rules_id, created_at
		FROM book_set_follows WHERE user_id = ? AND kind = ? AND source_id = ?`
	myBookSetFollowsSQL = `SELECT kind, source_id, name, auto_add, formats, library_folder_id, ebook_rules_id, audiobook_rules_id, created_at
		FROM book_set_follows WHERE user_id = ? ORDER BY kind, name, source_id`
	userBookSetFollowCountSQL = `SELECT count(*) FROM book_set_follows WHERE user_id = ?`
	userBookFollowCountSQL    = `SELECT count(*) FROM book_follows WHERE user_id = ?`

	insertBookGateNoticeSQL = `INSERT INTO book_gate_notices (title_id, book_format, user_id, sent_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`
	insertBookReadyMsgSQL   = `INSERT INTO messages (created_at, user_id, kind, text, title_id) VALUES (?, ?, 'ready', ?, ?)`
	promoteBookFollowSQL    = `INSERT OR IGNORE INTO follows (user_id, title_id, created_at) SELECT user_id, ?, created_at FROM book_follows WHERE book_id = ?`
	clearPromotedBookSQL    = `DELETE FROM book_follows WHERE book_id = ?`

	findBookAuthorFollowBySrcSQL  = `SELECT id, formats FROM book_set_follows WHERE user_id = ? AND kind = 'author' AND source_id = ? LIMIT 1`
	findBookAuthorFollowByNameSQL = `SELECT id, formats FROM book_set_follows WHERE user_id = ? AND kind = 'author' AND lower(trim(name)) = lower(?) LIMIT 1`
	insertBookAuthorFollowMoveSQL = `INSERT INTO book_set_follows (user_id, kind, source_id, name, auto_add, formats, library_folder_id, ebook_rules_id, audiobook_rules_id, created_at)
		VALUES (?, 'author', ?, ?, ?, ?, 0, 0, 0, ?)`
	bookAuthorFollowMarkSQL   = `SELECT created_at || char(31) || source_id FROM book_set_follows WHERE id = ?`
	deleteBookAuthorFollowSQL = `DELETE FROM book_set_follows WHERE id = ? AND created_at || char(31) || source_id = ?`
)
