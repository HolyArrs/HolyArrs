package library

import (
	"context"
	"log"
	"path"
	"strconv"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// FollowFolderAfterImport runs after a download was imported. When its
// title is a movie whose folder pattern holds words from the file (such as
// {quality}) and the folder would now get another name, it queues a rename
// of only that move, so the folder follows an upgrade straight away. It is
// the same rename as Rename files (journal, checks, recovery); with Rename
// on import off, nothing moves.
func (s *Service) FollowFolderAfterImport(ctx context.Context, downloadID int64) {
	if s.Queue == nil {
		return
	}
	var titleID int64
	var kind string
	if s.Store.Read().QueryRowContext(ctx, `SELECT t.id, t.kind FROM downloads d, json_each(d.slot_ids) j
		JOIN slots sl ON sl.id = j.value JOIN items i ON i.id = sl.item_id JOIN titles t ON t.id = i.title_id
		WHERE d.id = ? LIMIT 1`, downloadID).Scan(&titleID, &kind) != nil || kind != "movie" {
		return
	}
	ns, err := mediafiles.ReadNaming(ctx, s.Store.Read())
	if err != nil || !ns.RenameOnImport {
		return
	}
	plan, hash, err := PlanRenameHashed(ctx, s.Store.Read(), []int64{titleID})
	if err != nil {
		return
	}
	var files []int64
	for _, st := range plan {
		if st.Skip == "" && st.To != "" && path.Dir(st.To) != path.Dir(st.From) {
			files = append(files, st.FileID)
		}
	}
	if len(files) == 0 {
		return
	}
	ts, fs := []any{titleID}, []any{}
	for _, id := range files {
		fs = append(fs, id)
	}
	// Its own key: never merged with a Rename files the owner asked for.
	key := "rename_files:folder:" + strconv.FormatInt(titleID, 10)
	if _, _, err := s.Queue.Enqueue(ctx, KindRename, nil, map[string]any{"title_ids": ts, "file_ids": fs, "plan_hash": hash}, key, domain.System); err != nil {
		log.Printf("queue the folder rename after import: %v", err)
	}
}
