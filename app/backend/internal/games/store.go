package games

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// ErrNotFound is a game, Release or download that is not there.
var ErrNotFound = errors.New("not found")

// ErrKept is a game already kept for that platform.
var ErrKept = errors.New("that game is already in Games for that platform")

const gameCols = `id, source, source_id, name, year, released, summary, cover_url, genres, platforms, platform, state,
	auto_search, folder, note, last_search_at, created_at, updated_at`

func timeText(t time.Time) string { return database.FormatTime(t) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(database.TimeLayout, s)
	return t
}

func parseTimePtr(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t := parseTime(s.String)
	return &t
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type rowScanner interface{ Scan(dest ...any) error }

func scanGame(r rowScanner) (Game, error) {
	var g Game
	var year sql.NullInt64
	var genres, plats, created, updated string
	var last sql.NullString
	if err := r.Scan(&g.ID, &g.Source, &g.SourceID, &g.Name, &year, &g.Released, &g.Summary, &g.CoverURL, &genres, &plats, &g.Platform, &g.State,
		&g.AutoSearch, &g.Folder, &g.Note, &last, &created, &updated); err != nil {
		return g, err
	}
	g.Year = int(year.Int64)
	_ = json.Unmarshal([]byte(genres), &g.Genres)
	_ = json.Unmarshal([]byte(plats), &g.Platforms)
	if g.Genres == nil {
		g.Genres = []string{}
	}
	if g.Platforms == nil {
		g.Platforms = []string{}
	}
	g.LastSearchAt = parseTimePtr(last)
	g.CreatedAt, g.UpdatedAt = parseTime(created), parseTime(updated)
	return g, nil
}

func listGames(ctx context.Context, db *sql.DB) ([]Game, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+gameCols+" FROM games ORDER BY name COLLATE NOCASE, platform")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Game{}
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func getGame(ctx context.Context, q database.Querier, id int64) (Game, error) {
	g, err := scanGame(q.QueryRowContext(ctx, "SELECT "+gameCols+" FROM games WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return g, ErrNotFound
	}
	return g, err
}

// keptFor maps the platforms each looked-up game is kept for to their game
// ids, by "source:source_id".
func keptFor(ctx context.Context, db *sql.DB, source string, ids []string) (map[string]map[string]int64, error) {
	out := map[string]map[string]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT id, source_id, platform FROM games WHERE source = ? AND source_id IN (SELECT value FROM json_each(?))", source, jsonText(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var sid, plat string
		if err := rows.Scan(&id, &sid, &plat); err != nil {
			return nil, err
		}
		if out[sid] == nil {
			out[sid] = map[string]int64{}
		}
		out[sid][plat] = id
	}
	return out, rows.Err()
}

func insertGame(tx *sql.Tx, g *Game, now time.Time) error {
	res, err := tx.Exec(`INSERT INTO games (source, source_id, name, year, released, summary, cover_url, genres, platforms, platform, state, auto_search, folder, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, ?)`,
		g.Source, g.SourceID, g.Name, nullInt(g.Year), g.Released, g.Summary, g.CoverURL, jsonText(g.Genres), jsonText(g.Platforms), g.Platform, g.State, g.AutoSearch,
		timeText(now), timeText(now))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrKept
		}
		return err
	}
	g.ID, err = res.LastInsertId()
	g.CreatedAt, g.UpdatedAt = now, now
	return err
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// updateDetails writes what a refresh from IGDB or RAWG read.
func updateDetails(tx *sql.Tx, g Game, now time.Time) error {
	_, err := tx.Exec(`UPDATE games SET name = ?, year = ?, released = ?, summary = ?, cover_url = ?, genres = ?, platforms = ?, updated_at = ? WHERE id = ?`,
		g.Name, nullInt(g.Year), g.Released, g.Summary, g.CoverURL, jsonText(g.Genres), jsonText(g.Platforms), timeText(now), g.ID)
	return err
}

func setAutoSearch(tx *sql.Tx, id int64, on bool, now time.Time) error {
	res, err := tx.Exec("UPDATE games SET auto_search = ?, updated_at = ? WHERE id = ?", on, timeText(now), id)
	return oneRow(res, err)
}

func setGameState(tx *sql.Tx, id int64, state, note string, now time.Time) error {
	_, err := tx.Exec("UPDATE games SET state = ?, note = ?, updated_at = ? WHERE id = ?", state, note, timeText(now), id)
	return err
}

func setGamePlaced(tx *sql.Tx, id int64, folder, note string, now time.Time) error {
	_, err := tx.Exec("UPDATE games SET state = 'have', folder = ?, note = ?, updated_at = ? WHERE id = ?", folder, note, timeText(now), id)
	return err
}

func setGameNote(tx *sql.Tx, id int64, note string, now time.Time) error {
	_, err := tx.Exec("UPDATE games SET note = ?, updated_at = ? WHERE id = ?", note, timeText(now), id)
	return err
}

func markSearched(tx *sql.Tx, id int64, now time.Time) error {
	_, err := tx.Exec("UPDATE games SET last_search_at = ? WHERE id = ?", timeText(now), id)
	return err
}

func deleteGame(tx *sql.Tx, id int64) error {
	res, err := tx.Exec("DELETE FROM games WHERE id = ?", id)
	return oneRow(res, err)
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return err
		}
		return ErrNotFound
	}
	return nil
}

// dueGames are the games an automatic search may look for now: wanted,
// searched automatically, and not searched since before.
func dueGames(ctx context.Context, db *sql.DB, before time.Time, limit int) ([]Game, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+gameCols+` FROM games WHERE state = 'wanted' AND auto_search = 1
		AND (last_search_at IS NULL OR last_search_at < ?) ORDER BY last_search_at IS NOT NULL, last_search_at, id LIMIT ?`, timeText(before), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Game
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const releaseCols = `id, game_id, source_id, source_name, name, link_ref, info_url, protocol, size, seeders, peers, info_hash, published,
	score, reasons, refused, turned_down, found_at`

func scanRelease(r rowScanner) (Release, error) {
	var x Release
	var seeders, peers sql.NullInt64
	var published sql.NullString
	var reasons, found string
	if err := r.Scan(&x.ID, &x.GameID, &x.SourceID, &x.SourceName, &x.Name, &x.LinkRef, &x.InfoURL, &x.Protocol, &x.Size, &seeders, &peers, &x.InfoHash, &published,
		&x.Score, &reasons, &x.Refused, &x.TurnedDown, &found); err != nil {
		return x, err
	}
	if seeders.Valid {
		n := int(seeders.Int64)
		x.Seeders = &n
	}
	if peers.Valid {
		n := int(peers.Int64)
		x.Peers = &n
	}
	x.Published = parseTimePtr(published)
	_ = json.Unmarshal([]byte(reasons), &x.Reasons)
	if x.Reasons == nil {
		x.Reasons = []string{}
	}
	x.FoundAt = parseTime(found)
	return x, nil
}

// gameReleases lists a game's Releases, best first, refused ones last.
func gameReleases(ctx context.Context, db *sql.DB, gameID int64) ([]Release, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+releaseCols+" FROM game_releases WHERE game_id = ? ORDER BY turned_down, refused <> '', score DESC, size DESC", gameID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Release{}
	for rows.Next() {
		x, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func getRelease(ctx context.Context, q database.Querier, id int64) (Release, error) {
	x, err := scanRelease(q.QueryRowContext(ctx, "SELECT "+releaseCols+" FROM game_releases WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// saveReleases keeps what one search found. A Release found again gets its
// new numbers and score but stays turned down when a person turned it down.
// Releases of the game this search did not find again are dropped, unless
// turned down.
func saveReleases(tx *sql.Tx, gameID int64, found []Release, now time.Time) error {
	if _, err := tx.Exec("DELETE FROM game_releases WHERE game_id = ? AND turned_down = 0", gameID); err != nil {
		return err
	}
	for _, x := range found {
		var published any
		if x.Published != nil {
			published = timeText(*x.Published)
		}
		if _, err := tx.Exec(`INSERT INTO game_releases (game_id, source_id, source_name, name, link_ref, info_url, protocol, size, seeders, peers, info_hash, published, score, reasons, refused, turned_down, found_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
			ON CONFLICT (game_id, source_id, name) DO UPDATE SET source_name = excluded.source_name, link_ref = excluded.link_ref, info_url = excluded.info_url,
				size = excluded.size, seeders = excluded.seeders, peers = excluded.peers, info_hash = excluded.info_hash, published = excluded.published,
				score = excluded.score, reasons = excluded.reasons, refused = excluded.refused, found_at = excluded.found_at`,
			gameID, x.SourceID, x.SourceName, x.Name, x.LinkRef, x.InfoURL, x.Protocol, x.Size, ptrInt(x.Seeders), ptrInt(x.Peers), x.InfoHash, published,
			x.Score, jsonText(x.Reasons), x.Refused, timeText(now)); err != nil {
			return err
		}
	}
	return nil
}

func ptrInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// turnDownByName turns down a game's Release by its name, after its download failed.
func turnDownByName(tx *sql.Tx, gameID int64, name string) error {
	_, err := tx.Exec("UPDATE game_releases SET turned_down = 1 WHERE game_id = ? AND name = ?", gameID, name)
	return err
}

func turnDownRelease(tx *sql.Tx, id int64) error {
	res, err := tx.Exec("UPDATE game_releases SET turned_down = 1 WHERE id = ?", id)
	return oneRow(res, err)
}

const downloadCols = `d.id, d.game_id, d.downloader_id, d.external_id, d.release_name, d.protocol, d.size, d.state, d.progress, d.detail,
	d.sent_at, d.updated_at, d.finished_at`

func scanDownload(r rowScanner) (Download, error) {
	var d Download
	var sent, updated string
	var finished sql.NullString
	if err := r.Scan(&d.ID, &d.GameID, &d.DownloaderID, &d.ExternalID, &d.ReleaseName, &d.Protocol, &d.Size, &d.State, &d.Progress, &d.Detail,
		&sent, &updated, &finished); err != nil {
		return d, err
	}
	d.SentAt, d.UpdatedAt, d.FinishedAt = parseTime(sent), parseTime(updated), parseTimePtr(finished)
	return d, nil
}

func listDownloads(ctx context.Context, db *sql.DB, where string, args ...any) ([]Download, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+downloadCols+" FROM game_downloads d WHERE "+where+" ORDER BY d.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		d, err := scanDownload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func gameDownloads(ctx context.Context, db *sql.DB, gameID int64) ([]Download, error) {
	return listDownloads(ctx, db, "d.game_id = ?", gameID)
}

func activeDownloads(ctx context.Context, db *sql.DB) ([]Download, error) {
	return listDownloads(ctx, db, "d.state IN ('sent', 'downloading', 'placing')")
}

// latestDownloads is each game's newest download, by game id.
func latestDownloads(ctx context.Context, db *sql.DB) (map[int64]Download, error) {
	all, err := listDownloads(ctx, db, "d.id IN (SELECT MAX(id) FROM game_downloads GROUP BY game_id)")
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Download, len(all))
	for _, d := range all {
		out[d.GameID] = d
	}
	return out, nil
}

func insertDownload(tx *sql.Tx, d *Download, now time.Time) error {
	res, err := tx.Exec(`INSERT INTO game_downloads (game_id, downloader_id, external_id, release_name, protocol, size, state, progress, detail, sent_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'sent', 0, '', ?, ?)`, d.GameID, d.DownloaderID, d.ExternalID, d.ReleaseName, d.Protocol, d.Size, timeText(now), timeText(now))
	if err != nil {
		return err
	}
	d.ID, err = res.LastInsertId()
	d.State, d.SentAt, d.UpdatedAt = DLSent, now, now
	return err
}

// moveDownload changes a download's state only when it is still in from, so
// two passes never place the same files twice.
func moveDownload(tx *sql.Tx, id int64, from []string, to string, progress float64, detail string, now time.Time) (bool, error) {
	q := "UPDATE game_downloads SET state = ?, progress = ?, detail = ?, updated_at = ?"
	args := []any{to, progress, detail, timeText(now)}
	if to == DLPlaced || to == DLFailed {
		q += ", finished_at = COALESCE(finished_at, ?)"
		args = append(args, timeText(now))
	}
	q += " WHERE id = ? AND state IN (SELECT value FROM json_each(?))"
	args = append(args, id, jsonText(from))
	res, err := tx.Exec(q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func getDownload(ctx context.Context, q database.Querier, id int64) (Download, error) {
	d, err := scanDownload(q.QueryRowContext(ctx, "SELECT "+downloadCols+" FROM game_downloads d WHERE d.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}
