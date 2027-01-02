package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// CleanupCandidate is a movie or show with present files, as clean-up rules
// judge it.
type CleanupCandidate struct {
	ID        int64
	Kind      string
	Name      string
	Year      int
	Rating    string
	Bytes     int64
	Keep      bool
	Protected bool
	// AddedAt is when there was something to watch, never before the title was
	// added: a movie's newest file (a better copy starts it again), or the
	// oldest file a show's numbered episodes still have, so a show that keeps
	// getting episodes does not look new for ever. A trailer or another extra
	// does not count.
	AddedAt time.Time
	// Folders are the Library folders its present files live in.
	Folders []int64
	// Episodes are a show's season and episode numbers that have a file.
	Episodes [][2]int
}

// ErrNoTitle says the title does not exist or was deleted.
var ErrNoTitle = errors.New("no such title in the Library")

// CleanupCandidates lists every movie, show (and book when enabled) in the
// Library with present files, biggest first, with what clean-up rules need.
func CleanupCandidates(ctx context.Context, db database.Lister) ([]CleanupCandidate, error) {
	kinds := "'movie', 'show'"
	if startup.FeatureOn(startup.Books) {
		kinds = "'movie', 'show', 'book'"
	}
	rows, err := db.QueryContext(ctx, `SELECT t.id, t.kind, t.name, COALESCE(t.year, 0), t.rating, t.created_at,
		COALESCE(MAX(CASE WHEN f.role = 'main' AND f.leftover_reason IS NOT 'extra' THEN f.added_at END), MAX(f.added_at)), t.keep,
		SUM(f.size), MAX(f.protected), group_concat(DISTINCT v.library_folder_id)
		FROM titles t JOIN versions v ON v.title_id = t.id JOIN files f ON f.version_id = v.id AND f.state = 'present'
		WHERE t.kind IN (`+kinds+`) AND t.state != 'removed'
		GROUP BY t.id ORDER BY SUM(f.size) DESC, t.id`)
	if err != nil {
		return nil, err
	}
	out := []CleanupCandidate{}
	at := map[int64]int{}
	created := map[int64]time.Time{}
	for rows.Next() {
		var c CleanupCandidate
		var added, filed string
		var folders sql.NullString
		if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Year, &c.Rating, &added, &filed, &c.Keep, &c.Bytes, &c.Protected, &folders); err != nil {
			rows.Close()
			return nil, err
		}
		c.AddedAt, _ = time.Parse(time.RFC3339Nano, added)
		created[c.ID] = c.AddedAt
		c.AddedAt = laterOf(c.AddedAt, filed)
		c.Folders = splitIDs(folders.String)
		at[c.ID] = len(out)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	eps, err := db.QueryContext(ctx, `SELECT i.title_id, COALESCE(json_extract(i.numbers, '$.season'), 0), COALESCE(json_extract(i.numbers, '$.episode'), 0), MIN(f.added_at)
		FROM slots s JOIN items i ON i.id = s.item_id JOIN files f ON f.id = s.file_id AND f.state = 'present'
		WHERE i.kind = 'episode' AND COALESCE(json_extract(i.numbers, '$.season'), 0) > 0
		GROUP BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	defer eps.Close()
	first := map[int64]string{} // stored times sort as text
	for eps.Next() {
		var title int64
		var se [2]int
		var filed string
		if err := eps.Scan(&title, &se[0], &se[1], &filed); err != nil {
			return nil, err
		}
		if i, ok := at[title]; ok {
			out[i].Episodes = append(out[i].Episodes, se)
			if was, ok := first[title]; !ok || filed < was {
				first[title] = filed
			}
		}
	}
	for id, filed := range first {
		out[at[id]].AddedAt = laterOf(created[id], filed)
	}
	return out, eps.Err()
}

// laterOf is t, or the stored time filed when that is later.
func laterOf(t time.Time, filed string) time.Time {
	if f, err := time.Parse(time.RFC3339Nano, filed); err == nil && f.After(t) {
		return f
	}
	return t
}

// CleanupEpisode is one episode of a show with a present file, as an
// episode clean-up rule judges it.
type CleanupEpisode struct {
	ItemID          int64
	Season, Episode int
	// Bytes is the size of its files; a file that holds several episodes
	// counts for each of them.
	Bytes     int64
	Protected bool
	// FileIDs are its present files; Kept says one of them is a file
	// HolyArrs never deletes (found on disk, or in a look-only folder).
	FileIDs []int64
	Kept    bool
	// Folders are the Library folders its files are in; Shared says one of
	// its files also holds something other than a numbered episode of this
	// show (a special, or another show's episode), which a rule never picks.
	Folders []int64
	Shared  bool
	// TakenBack: a rule deleted it before and somebody restored it.
	TakenBack bool
}

// CleanupEpisodes lists, per show, the episodes with a present file, specials
// left out as CleanupCandidates leaves them out.
func CleanupEpisodes(ctx context.Context, db database.Lister) (map[int64][]CleanupEpisode, error) {
	rows, err := db.QueryContext(ctx, `SELECT i.title_id, i.id, json_extract(i.numbers, '$.season'), COALESCE(json_extract(i.numbers, '$.episode'), 0),
		SUM(f.size), MAX(f.protected), group_concat(f.id), MAX(f.origin NOT IN ('imported', 'adopted') OR lf.look_only),
		group_concat(DISTINCT lf.id), MAX(EXISTS (SELECT 1 FROM slots o JOIN items oi ON oi.id = o.item_id WHERE o.file_id = f.id
			AND (oi.title_id != i.title_id OR NOT (oi.kind = 'episode' AND COALESCE(json_extract(oi.numbers, '$.season'), 0) > 0)))),
		MAX(s.taken_back)
		FROM items i JOIN titles t ON t.id = i.title_id AND t.kind = 'show' AND t.state != 'removed'
		JOIN (SELECT item_id, file_id, MAX(COALESCE(last_reason, '') = ?) AS taken_back FROM slots WHERE file_id IS NOT NULL GROUP BY item_id, file_id) s ON s.item_id = i.id
		JOIN files f ON f.id = s.file_id AND f.state = 'present'
		JOIN versions v ON v.id = f.version_id JOIN library_folders lf ON lf.id = v.library_folder_id
		WHERE i.kind = 'episode' AND COALESCE(json_extract(i.numbers, '$.season'), 0) > 0
		GROUP BY i.id ORDER BY i.title_id, i.id`, TakenBackWhy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]CleanupEpisode{}
	for rows.Next() {
		var title int64
		var e CleanupEpisode
		var files, folders string
		if err := rows.Scan(&title, &e.ItemID, &e.Season, &e.Episode, &e.Bytes, &e.Protected, &files, &e.Kept, &folders, &e.Shared, &e.TakenBack); err != nil {
			return nil, err
		}
		e.FileIDs, e.Folders = splitIDs(files), splitIDs(folders)
		out[title] = append(out[title], e)
	}
	return out, rows.Err()
}

// FolderTitleCounts is how many movies, shows (and books when enabled) have
// present files in each Library folder.
func FolderTitleCounts(ctx context.Context, db database.Lister) (map[int64]int, error) {
	kinds := "'movie', 'show'"
	if startup.FeatureOn(startup.Books) {
		kinds = "'movie', 'show', 'book'"
	}
	rows, err := db.QueryContext(ctx, `SELECT v.library_folder_id, count(DISTINCT t.id)
		FROM titles t JOIN versions v ON v.title_id = t.id JOIN files f ON f.version_id = v.id AND f.state = 'present'
		WHERE t.kind IN (`+kinds+`) AND t.state != 'removed' GROUP BY v.library_folder_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// TitleKeep says whether a title carries the Keep mark.
func TitleKeep(ctx context.Context, db database.Querier, id int64) (bool, error) {
	var keep bool
	err := db.QueryRowContext(ctx, "SELECT keep FROM titles WHERE id = ? AND state != 'removed'", id).Scan(&keep)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNoTitle
	}
	return keep, err
}

// SetTitleKeep sets or clears the Keep mark of a movie, show or book.
func SetTitleKeep(ctx context.Context, tx *sql.Tx, id int64, keep bool, by database.Actor) error {
	kinds := "'movie', 'show'"
	if startup.FeatureOn(startup.Books) {
		kinds = "'movie', 'show', 'book'"
	}
	res, err := tx.ExecContext(ctx, "UPDATE titles SET keep = ?, updated_at = ?, updated_by = ? WHERE id = ? AND kind IN ("+kinds+") AND state != 'removed'",
		keep, database.FormatTime(time.Now().UTC()), actorJSON(by), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoTitle
	}
	return nil
}

// TakenBackWhy is the last_reason of a restored episode a clean-up rule had
// deleted: episode rules leave it alone while its Slot says so.
const TakenBackWhy = "its file was restored after a clean-up rule deleted it"

// KeepRestoredTx says whether HolyArrs had deleted a file being restored on its
// own, so clean-up leaves it alone from now on (#3010). A movie or show it
// deleted gets Keep, and kept is true. episode says a rule deleted only this
// episode's file: the caller marks its Slots TakenBackWhy, which episode rules
// read; a rule for whole shows may still pick the show. What a person deleted is
// left as it was. Call it before the rows say who restored them.
func KeepRestoredTx(ctx context.Context, tx *sql.Tx, titleID, fileID int64) (kept, episode bool, err error) {
	var whole, keep, partScoped bool
	kinds := "'movie', 'show'"
	if startup.FeatureOn(startup.Books) {
		kinds = "'movie', 'show', 'book'"
	}
	err = tx.QueryRowContext(ctx, `SELECT title_job, keep, kind IN ('show', 'book') FROM (SELECT t.keep, t.kind,
			t.state = 'removed' AND json_extract(t.updated_by, '$.kind') = 'job' AS title_job,
			f.state = 'gone' AND json_extract(f.updated_by, '$.kind') = 'job' AS file_job
			FROM titles t JOIN files f ON f.id = ? WHERE t.id = ? AND t.kind IN (`+kinds+`))
		WHERE title_job OR file_job`, fileID, titleID).Scan(&whole, &keep, &partScoped)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if whole {
		_, err = tx.ExecContext(ctx, "UPDATE titles SET keep = 1 WHERE id = ?", titleID)
		return err == nil, false, err
	}
	return keep, partScoped && !keep, nil
}

// TitleBriefs is the kind, name, year and rating of each title asked for
// that is still in the Library.
func TitleBriefs(ctx context.Context, db database.Lister, ids []int64) (map[int64]CleanupCandidate, error) {
	out := map[int64]CleanupCandidate{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT t.id, t.kind, t.name, COALESCE(t.year, 0), t.rating FROM titles t
		WHERE t.state != 'removed' AND t.id IN (SELECT value FROM json_each(?))`, idsJSON(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CleanupCandidate
		if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Year, &c.Rating); err != nil {
			return nil, err
		}
		out[c.ID] = c
	}
	return out, rows.Err()
}

// EpisodeNumbers is the season and episode number of each episode asked for.
func EpisodeNumbers(ctx context.Context, db database.Lister, ids []int64) (map[int64][2]int, error) {
	out := map[int64][2]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(json_extract(numbers, '$.season'), 0), COALESCE(json_extract(numbers, '$.episode'), 0)
		FROM items WHERE kind = 'episode' AND id IN (SELECT value FROM json_each(?))`, idsJSON(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n [2]int
		if err := rows.Scan(&id, &n[0], &n[1]); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// CleanupBookCopy is one ebook or audiobook Version of a book with present
// files, as book clean-up rules judge it. Bytes and Parts include the parent
// file and all child part files of an audiobook.
type CleanupBookCopy struct {
	TitleID    int64
	VersionID  int64
	Name       string
	Year       int
	Rating     string
	BookFormat string // ebook or audiobook
	Label      string
	FolderID   int64
	LookOnly   bool
	Kept       bool
	Keep       bool
	TakenBack  bool
	Protected  bool
	Bytes      int64
	Parts      int
	AddedAt    time.Time
}

// CleanupBookCopies lists every present book copy (Version), biggest first,
// counting all present files of each copy (including audiobook child parts).
func CleanupBookCopies(ctx context.Context, db database.Lister) ([]CleanupBookCopy, error) {
	if !startup.FeatureOn(startup.Books) {
		return []CleanupBookCopy{}, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT t.id, v.id, t.name, COALESCE(t.year, 0), t.rating,
		COALESCE(v.book_format, ''), v.label, v.library_folder_id, lf.look_only,
		MAX(f.origin NOT IN ('imported', 'adopted') OR lf.look_only), t.keep,
		EXISTS (SELECT 1 FROM slots s WHERE s.version_id = v.id AND COALESCE(s.last_reason, '') = ?),
		MAX(f.protected), SUM(f.size), SUM(CASE WHEN f.role = 'main' THEN 1 ELSE 0 END),
		t.created_at, COALESCE(MAX(CASE WHEN f.role = 'main' THEN f.added_at END), MAX(f.added_at))
		FROM titles t
		JOIN versions v ON v.title_id = t.id
		JOIN library_folders lf ON lf.id = v.library_folder_id
		JOIN files f ON f.version_id = v.id AND f.state = 'present'
		WHERE t.kind = 'book' AND t.state != 'removed' AND v.book_format IN ('ebook', 'audiobook')
		GROUP BY v.id ORDER BY SUM(f.size) DESC, v.id`, TakenBackWhy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CleanupBookCopy{}
	for rows.Next() {
		var c CleanupBookCopy
		var created, filed string
		if err := rows.Scan(&c.TitleID, &c.VersionID, &c.Name, &c.Year, &c.Rating,
			&c.BookFormat, &c.Label, &c.FolderID, &c.LookOnly, &c.Kept, &c.Keep, &c.TakenBack,
			&c.Protected, &c.Bytes, &c.Parts, &created, &filed); err != nil {
			return nil, err
		}
		tCreated, _ := time.Parse(time.RFC3339Nano, created)
		c.AddedAt = laterOf(tCreated, filed)
		out = append(out, c)
	}
	return out, rows.Err()
}

// BookVersionFormats returns the book_format and main part count of each
// version id asked for that still has present files.
func BookVersionFormats(ctx context.Context, db database.Lister, ids []int64) (map[int64]CleanupBookCopy, error) {
	out := map[int64]CleanupBookCopy{}
	if len(ids) == 0 || !startup.FeatureOn(startup.Books) {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT v.id, v.title_id, COALESCE(v.book_format, ''), v.label,
		COALESCE(SUM(CASE WHEN f.state = 'present' AND f.role = 'main' THEN 1 ELSE 0 END), 0)
		FROM versions v LEFT JOIN files f ON f.version_id = v.id
		WHERE v.id IN (SELECT value FROM json_each(?)) AND v.book_format IN ('ebook', 'audiobook')
		GROUP BY v.id`, idsJSON(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CleanupBookCopy
		if err := rows.Scan(&c.VersionID, &c.TitleID, &c.BookFormat, &c.Label, &c.Parts); err != nil {
			return nil, err
		}
		out[c.VersionID] = c
	}
	return out, rows.Err()
}

func idsJSON(ids []int64) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

// splitIDs reads a comma list of ids, skipping anything else.
func splitIDs(s string) []int64 {
	var out []int64
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}
