package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// DeleteHeld removes the chosen deleted Files from their holding folders
// for good, before their days are up (Recently deleted, "Delete now").
// A File that is not held any more, or a protected copy, is left alone and
// says why; the rest go, with the subtitles held beside them.
func (s *Service) DeleteHeld(ctx context.Context, ids []int64, by domain.Actor) ([]RestoreResult, error) {
	unlock := s.Store.LockFiles()
	defer unlock()
	var out []RestoreResult
	for _, id := range ids {
		rows, err := s.heldFiles(ctx, id, 0)
		if err != nil {
			return out, err
		}
		if len(rows) == 0 {
			out = append(out, RestoreResult{ID: id, Result: "not in a holding folder"})
			continue
		}
		h := rows[0]
		why, err := s.deleteHeldOne(ctx, by, &h)
		if err != nil {
			return out, err
		}
		if why == "" {
			why = "deleted"
		}
		out = append(out, RestoreResult{ID: id, Path: h.Path, Result: why})
	}
	return out, nil
}

// deleteHeldOne removes one held File from the disk; a non-empty answer
// says why it stayed.
func (s *Service) deleteHeldOne(ctx context.Context, by domain.Actor, h *heldRow) (string, error) {
	var protected int
	if err := s.Store.Read().QueryRowContext(ctx, "SELECT protected FROM files WHERE id = ?", h.ID).Scan(&protected); err != nil {
		return "", err
	}
	if protected == 1 {
		return "a protected copy is kept", nil
	}
	day, _, ok := strings.Cut(strings.TrimPrefix(h.HeldPath, importer.HoldingDir+"/"), "/")
	if !ok {
		return "not in a holding folder", nil
	}
	prefix := importer.HoldingDir + "/" + day + "/"
	stop := filepath.Join(h.root, importer.HoldingDir, day)
	full := filepath.Join(h.root, filepath.FromSlash(h.HeldPath))
	dir := filepath.Dir(full)
	if !importer.InsideReal(stop, dir) {
		return "not in a holding folder", nil // a path or link leading out of the day folder
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	// The subtitles held with it (its file_held event names them) go too.
	var raw sql.NullString
	_ = s.Store.ReadEvents().QueryRowContext(ctx, `SELECT json_extract(data, '$.subtitles') FROM events
		WHERE kind = ? AND json_extract(data, '$.file_id') = ? AND json_extract(data, '$.to') = ? ORDER BY id DESC LIMIT 1`,
		domain.EventFileHeld, h.ID, h.HeldPath).Scan(&raw)
	var subs []string
	if raw.Valid {
		_ = json.Unmarshal([]byte(raw.String), &subs)
	}
	for _, sub := range subs {
		sp := filepath.Join(h.root, filepath.FromSlash(sub))
		if !strings.HasPrefix(sub, prefix) || !filepath.IsLocal(filepath.FromSlash(sub)) || !importer.InsideReal(stop, filepath.Dir(sp)) {
			continue
		}
		if fi, err := os.Lstat(sp); err == nil && fi.Mode().IsRegular() {
			_ = os.Remove(sp)
		}
	}
	if err := s.markHeldGone(ctx, by, h.lfID, h.HeldPath, h.HeldPath); err != nil {
		return "", err
	}
	// Remove the folders this left empty, up to the day folder.
	for d := dir; ; d = filepath.Dir(d) {
		if os.Remove(d) != nil || d == stop || len(d) <= len(stop) {
			break
		}
	}
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventHoldingCleaned, TitleID: &h.TitleID,
		Summary: fmt.Sprintf("Emptied %d from %s in the holding folder of %s", 1, day, h.Folder),
		Data:    map[string]any{"library_folder_id": h.lfID, "day": day, "files": 1, "file_id": h.ID, "by_hand": true}})
	return "", nil
}
