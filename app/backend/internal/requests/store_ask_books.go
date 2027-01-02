package requests

// Statements of ask_books.go. The text is the exact SQL the server runs.
const (
	askBookSQL         = "INSERT INTO ask_people (ask_id, user_id, asked_at, counted) VALUES (?, ?, ?, 1)"
	openBookAskByIDSQL = `SELECT id FROM asks
		WHERE kind = 'book' AND state IN ('asked', 'approved')
		AND (json_extract(source_ids, '$.holyarrs') = ?1 OR json_extract(source_ids, '$.openlibrary') = ?1)
		AND book_format = ?2
		ORDER BY id LIMIT 1`
	openBookAsksSQL = `SELECT a.book_format, a.id, a.state,
			EXISTS (SELECT 1 FROM ask_people p WHERE p.ask_id = a.id AND p.user_id = ?1),
			(SELECT count(*) FROM ask_people p WHERE p.ask_id = a.id)
		FROM asks a
		WHERE a.kind = 'book' AND a.state IN ('asked', 'approved')
		AND (json_extract(a.source_ids, '$.holyarrs') = ?2 OR json_extract(a.source_ids, '$.openlibrary') = ?2)
		ORDER BY a.id`
	approvedBookAsksSQL = "kind = 'book' AND state = 'approved' AND title_id IS NOT NULL ORDER BY id"
	personBookLimitSQL  = "SELECT per_week, books_per_week FROM user_ask_settings WHERE user_id = ?"
	decideBookSQL       = "SELECT count(*) FROM asks WHERE kind = 'book' AND ref = ? AND book_format = ? AND state IN ('asked', 'approved') AND id != ?"
)
