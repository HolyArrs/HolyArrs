package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediaservers"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// titleBatch holds the movie Slots (with their Downloads and Files) and the
// asks of every Title, read in a few queries, so listing all Titles does
// not query them once per Title.
type titleBatch struct {
	slots     map[int64][]mediafiles.Slot // by title id (movies only)
	downloads map[int64]domain.Download
	files     map[int64]mediafiles.File
	labels    map[int64]mediafiles.Version
	asks      map[int64][]requests.View
}

type titleBatchKey struct{}

func batchOf(ctx context.Context) *titleBatch {
	b, _ := ctx.Value(titleBatchKey{}).(*titleBatch)
	return b
}

// WithTitleBatch reads the batch for the selected Titles and keeps it on ctx for View.
func (h *ViewHandlers) WithTitleBatch(ctx context.Context, selection mediafiles.TitleSelection) (context.Context, error) {
	return h.withTitleBatch(ctx, selection, false)
}

// WithTitleBatchGrid reads the same batch as WithTitleBatch, but projects only
// the File columns the Library grid keeps (id, state, quality) so large
// media_info JSON blobs are not read or decoded for every movie.
func (h *ViewHandlers) WithTitleBatchGrid(ctx context.Context, selection mediafiles.TitleSelection) (context.Context, error) {
	return h.withTitleBatch(ctx, selection, true)
}

func (h *ViewHandlers) withTitleBatch(ctx context.Context, selection mediafiles.TitleSelection, grid bool) (context.Context, error) {
	db := h.Store.Reader(ctx)
	b := &titleBatch{slots: map[int64][]mediafiles.Slot{}, downloads: map[int64]domain.Download{}, files: map[int64]mediafiles.File{},
		labels: map[int64]mediafiles.Version{}, asks: map[int64][]requests.View{}}
	movieItems := " FROM items i JOIN titles t ON t.id = i.title_id WHERE t.kind = 'movie'" + selection.And("t.id")
	args := selection.Args()
	var err error
	if selection.Holds("movie") {
		// Scan only the Slot columns View uses instead of decoding every column
		// and JSON actor field via reflection for tens of thousands of slots.
		slotRows, err := db.QueryContext(ctx, `SELECT i.title_id, s.id, s.item_id, s.version_id, s.state, s.active_download_id, s.file_id, s.last_reason, s.chosen_release_id, s.updated_at
			FROM slots s JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
			WHERE t.kind = 'movie'`+selection.And("t.id")+` ORDER BY s.id`, args...)
		if err != nil {
			return ctx, err
		}
		hasActiveDL := false
		hasFiles := false
		for slotRows.Next() {
			var titleID int64
			var s mediafiles.Slot
			var activeDL, fileID, chosenRel sql.NullInt64
			var lastReason sql.NullString
			var updatedAt string
			if err := slotRows.Scan(&titleID, &s.ID, &s.ItemID, &s.VersionID, &s.State, &activeDL, &fileID, &lastReason, &chosenRel, &updatedAt); err != nil {
				slotRows.Close()
				return ctx, err
			}
			if activeDL.Valid {
				v := activeDL.Int64
				s.ActiveDownloadID = &v
				hasActiveDL = true
			}
			if fileID.Valid {
				v := fileID.Int64
				s.FileID = &v
				hasFiles = true
			}
			if lastReason.Valid {
				v := lastReason.String
				s.LastReason = &v
			}
			if chosenRel.Valid {
				v := chosenRel.Int64
				s.ChosenReleaseID = &v
			}
			// RFC3339Nano, like the shared row reader: it also takes times written
			// with fewer fraction digits (SQL strftime), so a stuck pick still shows.
			if t, err := time.Parse(time.RFC3339Nano, updatedAt); err == nil {
				s.UpdatedAt = t
			}
			b.slots[titleID] = append(b.slots[titleID], s)
		}
		if err := slotRows.Err(); err != nil {
			slotRows.Close()
			return ctx, err
		}
		slotRows.Close()

		movieSlots := "item_id IN (SELECT i.id" + movieItems + ")"
		if hasActiveDL {
			ds, err := database.Select[domain.Download](ctx, db, "downloads", "id IN (SELECT active_download_id FROM slots WHERE "+movieSlots+")", args...)
			if err != nil {
				return ctx, err
			}
			for _, d := range ds {
				b.downloads[d.ID] = d
			}
		}
		if hasFiles {
			if grid {
				fileRows, err := db.QueryContext(ctx, `SELECT f.id, f.state, f.quality,
					CASE WHEN json_valid(f.media_info) THEN json_extract(f.media_info, '$.runtime_seconds') END
					FROM files f WHERE f.id IN (SELECT s.file_id FROM slots s JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
						WHERE t.kind = 'movie'`+selection.And("t.id")+` AND s.file_id IS NOT NULL)`, args...)
				if err != nil {
					return ctx, err
				}
				for fileRows.Next() {
					var f mediafiles.File
					var qRaw string
					var runtime any // for the play-length mark (#1968)
					if err := fileRows.Scan(&f.ID, &f.State, &qRaw, &runtime); err != nil {
						fileRows.Close()
						return ctx, err
					}
					if qRaw != "" {
						_ = json.Unmarshal([]byte(qRaw), &f.Quality)
					}
					f.MediaInfo = map[string]any{"runtime_seconds": runtime}
					b.files[f.ID] = f
				}
				if err := fileRows.Err(); err != nil {
					fileRows.Close()
					return ctx, err
				}
				fileRows.Close()
			} else {
				fs, err := database.Select[mediafiles.File](ctx, db, "files", "id IN (SELECT file_id FROM slots WHERE "+movieSlots+")", args...)
				if err != nil {
					return ctx, err
				}
				for _, f := range fs {
					b.files[f.ID] = f
				}
			}
		}
		// Reuse versions already loaded by WithTitleFacts when present so we do
		// not query and decode every movie Version a second time.
		if f := factsOf(ctx); f != nil {
			for _, vs := range f.versions {
				for _, v := range vs {
					b.labels[v.ID] = v
				}
			}
		} else {
			vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id IN (SELECT id FROM titles WHERE kind = 'movie')"+selection.And("title_id"), args...)
			if err != nil {
				return ctx, err
			}
			for _, v := range vs {
				b.labels[v.ID] = v
			}
		}
	}
	// Asks: the same rules as titleAsks, in one read.
	who, ok := webserver.From(ctx)
	where := "a.title_id IS NOT NULL" + selection.And("a.title_id")
	var views []requests.View
	if !ok || who.Has(webserver.PermApprove) {
		views, err = h.Asks.Views(ctx, where, args...)
	} else {
		views, err = h.Asks.Views(ctx, where+" AND EXISTS (SELECT 1 FROM ask_people p WHERE p.ask_id = a.id AND p.user_id = ?)", append(args, who.UserID)...)
		for i := range views {
			views[i].Mine = true
		}
		requests.HideDeciderNames(views)
	}
	if err != nil {
		return ctx, err
	}
	for _, v := range views {
		if v.TitleID != nil {
			b.asks[*v.TitleID] = append(b.asks[*v.TitleID], v)
		}
	}
	return context.WithValue(ctx, titleBatchKey{}, b), nil
}

type showBatchKey struct{}

func showBatchOf(ctx context.Context) map[int64]*shows.Info {
	m, _ := ctx.Value(showBatchKey{}).(map[int64]*shows.Info)
	return m
}

// WithShowBatch reads show summaries for every show in ts in a fixed number of
// queries and keeps them on ctx so View avoids per-show queries.
func WithShowBatch(ctx context.Context, db database.Lister, ts []mediafiles.Title) (context.Context, error) {
	var showTitles []mediafiles.Title
	for _, t := range ts {
		if t.Kind == "show" {
			showTitles = append(showTitles, t)
		}
	}
	if len(showTitles) == 0 {
		return ctx, nil
	}
	infos, err := shows.InfosOf(ctx, db, showTitles)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, showBatchKey{}, infos), nil
}

// asksFor answers a Title's asks from the batch (never nil, as Views).
func (b *titleBatch) asksFor(id int64) []requests.View {
	if v := b.asks[id]; v != nil {
		return v
	}
	return []requests.View{}
}

var (
	joinTitlesByTMDBSQL = `SELECT id, kind, json_extract(source_ids, '$.tmdb') FROM titles
		WHERE json_extract(source_ids, '$.tmdb') IN (SELECT value FROM json_each(?))
		AND +kind IN ('movie', 'show') AND state != 'removed' AND ` + mediafiles.TrustedTMDBSQL
	joinLibraryCardsSQL = `SELECT id, kind FROM titles WHERE id IN (SELECT value FROM json_each(?)) AND state != 'removed'`
	joinNeverAddSQL     = `SELECT kind, json_extract(source_ids, '$.tmdb') FROM never_add WHERE kind IN ('movie', 'show') AND json_extract(source_ids, '$.tmdb') IS NOT NULL AND NOT ` + mediafiles.CopiedTMDB("")
)

type joinBatchKey struct{}

type joinBatch struct {
	me           int64
	titles       map[[2]string]int64
	libraryCards map[[2]string]bool // kind + id string
	owned        map[[2]string][]string
	neverAdd     map[[2]string]bool
	hiddenDone   bool
}

func joinBatchOf(ctx context.Context, me int64) *joinBatch {
	b, _ := ctx.Value(joinBatchKey{}).(*joinBatch)
	if b == nil || b.me != me {
		return nil
	}
	return b
}

// WithJoinBatch loads Library matches, media-server ownership, Never-add
// entries, freshness dates, and open asks for items in a small fixed number
// of queries so ExploreViews/JoinItems do not query once per card.
func WithJoinBatch(ctx context.Context, db database.Lister, items []metadata.DiscoverItem, me int64, now time.Time) (context.Context, error) {
	jb := &joinBatch{
		me: me, titles: map[[2]string]int64{}, libraryCards: map[[2]string]bool{},
		owned: map[[2]string][]string{}, neverAdd: map[[2]string]bool{},
	}
	if len(items) == 0 {
		return context.WithValue(ctx, joinBatchKey{}, jb), nil
	}
	var cardIDs []int64
	cardSeen := map[int64]bool{}
	var tmdbIDs []string
	tmdbSeen := map[string]bool{}
	var movieTMDB, showTMDB []string
	var ownedItems []mediaservers.OwnedTitle
	ownedKeys := make([][2]string, 0, len(items))
	ownedSeen := map[[2]string]bool{}
	for _, it := range items {
		if id, ok := metadata.LibraryCard(it.TMDBID); ok {
			if !cardSeen[id] {
				cardSeen[id] = true
				cardIDs = append(cardIDs, id)
			}
			continue
		}
		if it.TMDBID == "" {
			continue
		}
		if !tmdbSeen[it.TMDBID] {
			tmdbSeen[it.TMDBID] = true
			tmdbIDs = append(tmdbIDs, it.TMDBID)
		}
		k := [2]string{it.Kind, it.TMDBID}
		if !ownedSeen[k] {
			ownedSeen[k] = true
			if it.Kind == "show" {
				showTMDB = append(showTMDB, it.TMDBID)
			} else {
				movieTMDB = append(movieTMDB, it.TMDBID)
			}
			ownedKeys = append(ownedKeys, k)
			ownedItems = append(ownedItems, mediaservers.OwnedTitle{Kind: it.Kind, IDs: map[string]string{"tmdb": it.TMDBID}})
		}
	}

	var freshTargets []freshTarget
	if len(cardIDs) > 0 {
		raw, err := json.Marshal(cardIDs)
		if err != nil {
			return ctx, err
		}
		rows, err := db.QueryContext(ctx, joinLibraryCardsSQL, string(raw))
		if err != nil {
			return ctx, err
		}
		for rows.Next() {
			var id int64
			var kind string
			if err := rows.Scan(&id, &kind); err != nil {
				_ = rows.Close()
				return ctx, err
			}
			jb.libraryCards[[2]string{kind, jsonInt(id)}] = true
			freshTargets = append(freshTargets, freshTarget{TitleID: id, Kind: kind})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ctx, err
		}
		_ = rows.Close()
	}

	if len(tmdbIDs) > 0 {
		raw, err := json.Marshal(tmdbIDs)
		if err != nil {
			return ctx, err
		}
		rows, err := db.QueryContext(ctx, joinTitlesByTMDBSQL, string(raw))
		if err != nil {
			return ctx, err
		}
		for rows.Next() {
			var id int64
			var kind, tmdb string
			if err := rows.Scan(&id, &kind, &tmdb); err != nil {
				_ = rows.Close()
				return ctx, err
			}
			k := [2]string{kind, tmdb}
			if _, exists := jb.titles[k]; !exists {
				jb.titles[k] = id
				freshTargets = append(freshTargets, freshTarget{TitleID: id, Kind: kind})
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ctx, err
		}
		_ = rows.Close()
	}

	if len(ownedItems) > 0 {
		owned, err := mediaservers.OwnedOnEach(ctx, db, ownedItems)
		if err != nil {
			return ctx, err
		}
		for i, k := range ownedKeys {
			jb.owned[k] = owned[i]
		}
	}

	nRows, err := db.QueryContext(ctx, joinNeverAddSQL)
	if err != nil {
		return ctx, err
	}
	for nRows.Next() {
		var kind, tmdb string
		if err := nRows.Scan(&kind, &tmdb); err != nil {
			_ = nRows.Close()
			return ctx, err
		}
		jb.neverAdd[[2]string{kind, tmdb}] = true
	}
	if err := nRows.Err(); err != nil {
		_ = nRows.Close()
		return ctx, err
	}
	_ = nRows.Close()

	if len(freshTargets) > 0 {
		ctx, err = WithFreshBatch(ctx, db, now, freshTargets)
		if err != nil {
			return ctx, err
		}
	}
	if len(movieTMDB) > 0 || len(showTMDB) > 0 {
		ctx, err = requests.WithOpenAsks(ctx, db, movieTMDB, showTMDB, me)
		if err != nil {
			return ctx, err
		}
	}
	return context.WithValue(ctx, joinBatchKey{}, jb), nil
}

func jsonInt(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}

func (h *Handlers) libraryJoinFromBatch(ctx context.Context, jb *joinBatch, it metadata.DiscoverItem, me int64) (ItemView, bool, error) {
	v := ItemView{DiscoverItem: it}
	if v.Genres == nil {
		v.Genres = []string{}
	}
	var err error
	if id, ok := metadata.LibraryCard(it.TMDBID); ok {
		if !jb.libraryCards[[2]string{it.Kind, jsonInt(id)}] {
			return v, true, nil
		}
		v.TitleID, v.InLibrary = id, true
		v.Fresh, err = h.CardFresh(ctx, it, id)
		return v, false, err
	}
	k := [2]string{it.Kind, it.TMDBID}
	v.TitleID = jb.titles[k]
	v.InLibrary = v.TitleID != 0
	v.OwnedOn = jb.owned[k]
	if v.Fresh, err = h.CardFresh(ctx, it, v.TitleID); err != nil {
		return v, false, err
	}
	if it.Kind == "show" {
		v.Ask, err = h.OpenShowAsk(ctx, map[string]string{"tmdb": it.TMDBID}, me)
	} else {
		v.Ask, err = h.OpenAsk(ctx, it.TMDBID, me)
	}
	return v, jb.neverAdd[k], err
}

func (h *Handlers) joinItems(ctx context.Context, items []metadata.DiscoverItem, me int64, n int) ([]ItemView, error) {
	out := []ItemView{}
	jb := joinBatchOf(ctx, me)
	if jb == nil || !jb.hiddenDone {
		var err error
		if items, err = h.dropHidden(ctx, items); err != nil {
			return nil, err
		}
	}
	if jb == nil && len(items) > 1 {
		var err error
		if ctx, err = WithJoinBatch(ctx, h.Store.Read(), items, me, time.Now()); err != nil {
			return nil, err
		}
	}
	for _, it := range items {
		if len(out) == n {
			break
		}
		v, never, err := h.LibraryJoin(ctx, it, me)
		if err != nil {
			return nil, err
		}
		if !never {
			out = append(out, v)
		}
	}
	return out, nil
}
