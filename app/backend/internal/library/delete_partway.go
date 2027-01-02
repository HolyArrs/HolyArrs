package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// endHeldFiles records a delete that stopped part way. What the files in
// p.Held filled is out of the Library and stops being kept up to date, so what
// was just deleted is not fetched again. Everything else keeps its file and
// its choices: the delete is not done, and trying it again plans what is left
// and ends the whole.
func (s *Service) endHeldFiles(ctx context.Context, t mediafiles.Title, p RemovePlan, by domain.Actor) error {
	if len(p.Held) == 0 {
		return nil
	}
	e := s.partWayEvent(ctx, t, p, by)
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, h := range p.Held {
			if t.Kind != "movie" {
				if err := mediafiles.EndFileTx(ctx, tx, h.FileID, s.now(), by); err != nil {
					return err
				}
				continue
			}
			// A movie's copies share one switch: only the copy that went is ended.
			if _, _, err := mediafiles.UnkeepDeletedTx(ctx, tx, h.FileID, s.now(), by); err != nil {
				return err
			}
			if err := mediafiles.EmptySlotsOfFileTx(ctx, tx, h.FileID, "its file was deleted", s.now(), by); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.Emit(ctx, e)
	s.Publish("title", map[string]any{"id": t.ID})
	return nil
}

// partWayEvent tells media servers and alerts which files went in a delete
// that stopped part way. It is made before their Slots are emptied.
func (s *Service) partWayEvent(ctx context.Context, t mediafiles.Title, p RemovePlan, by domain.Actor) *domain.Event {
	items, labels := []int64{}, []string{}
	for _, h := range p.Held {
		_, ids, _ := mediafiles.SlotsOfFile(ctx, s.Store.Read(), h.FileID)
		items = append(items, ids...)
		for _, l := range h.Episodes {
			if !slices.Contains(labels, l) { // two Versions may hold the same episode
				labels = append(labels, l)
			}
		}
	}
	e := &domain.Event{Actor: by, Kind: domain.EventEpisodesRemoved, TitleID: &t.ID, GroupKey: GroupKey(t.ID),
		Summary: fmt.Sprintf("Deleted %d files of %s", len(p.Held), t.Name),
		Data:    map[string]any{"episodes": labels, "item_ids": items, "delete_files": true, "held": len(p.Held), "kept": len(p.Kept)}}
	if t.Kind == "movie" || t.Kind == "book" {
		e.Kind = domain.EventMovieFileRemoved
	}
	if len(p.Held) == 1 {
		h := p.Held[0]
		e.Summary = "Deleted " + path.Base(h.Path) + " of " + t.Name
		e.Data["file_id"], e.Data["path"], e.Data["held_path"] = h.FileID, h.Path, h.To
	}
	return e
}

func (s *Service) emitOneHeldEvent(ctx context.Context, titleID int64, h *RemoveFile, subs []string, atOnce bool, by domain.Actor) {
	data := map[string]any{"file_id": h.FileID, "from": h.Path, "to": h.To, "episodes": h.Episodes, "subtitles": subs}
	s.addBookHeldMeta(ctx, h.FileID, data)
	e := &domain.Event{Actor: by, Kind: domain.EventFileHeld, TitleID: &titleID, Summary: "Moved " + filepath.Base(h.Path) + " to the holding folder",
		Data: data, GroupKey: GroupKey(titleID)}
	if atOnce {
		e.Summary, e.Data["deleted"] = "Deleted "+filepath.Base(h.Path)+" for good", true
		h.Deleted = true
	}
	s.Emit(ctx, e)
}

// emitBookHeldEvent emits one grouped file_held event for a multi-file book
// delete (such as an 80-part audiobook), keeping every part's file_id, from
// and to path so Recently deleted can still restore each part cleanly without
// flooding History with dozens of Deleted rows.
func (s *Service) emitBookHeldEvent(ctx context.Context, titleID int64, batch []map[string]any, atOnce bool, by domain.Actor) {
	if len(batch) == 0 {
		return
	}
	data := map[string]any{"count": len(batch), "files": batch, "from": batch[0]["from"], "to": batch[0]["to"]}
	if len(batch) == 1 {
		data["file_id"] = batch[0]["file_id"]
	}
	if fid, ok := batch[0]["file_id"].(int64); ok {
		s.addBookHeldMeta(ctx, fid, data)
	}
	e := &domain.Event{Actor: by, Kind: domain.EventFileHeld, TitleID: &titleID,
		Summary:  fmt.Sprintf("Moved %d files to the holding folder", len(batch)),
		Data:     data,
		GroupKey: GroupKey(titleID)}
	if atOnce {
		e.Summary, e.Data["deleted"] = fmt.Sprintf("Deleted %d files for good", len(batch)), true
	}
	s.Emit(ctx, e)
}

func (s *Service) addBookHeldMeta(ctx context.Context, fileID int64, data map[string]any) {
	if verID, form := mediafiles.BookFileVersionFormat(ctx, s.Store.Read(), fileID); form != "" {
		data["version_id"], data["book_format"] = verID, form
	}
}

// missingForRemoval distinguishes an absent file from an unreadable Library
// folder. A delete can skip the former without inventing a restorable copy.
func missingForRemoval(root, rel string) bool {
	if !filepath.IsLocal(filepath.FromSlash(rel)) || !importer.InsideReal(root, filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))) {
		return false
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) || underDeadLink(root, rel) {
		return false
	}
	dir, err := os.Open(root)
	if err != nil {
		return false
	}
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	return err == nil || errors.Is(err, io.EOF)
}

// titleFolderOf is the title's own folder that f lies in: its Version's, or
// the first folder of its path. It is empty for a file loose in the Library
// folder.
func titleFolderOf(v mediafiles.Version, f mediafiles.File) string {
	if v.FolderName != "" && strings.HasPrefix(f.RelativePath, v.FolderName+"/") {
		return v.FolderName
	}
	top, _, ok := strings.Cut(f.RelativePath, "/")
	if !ok {
		return ""
	}
	return top
}

// underDeadLink says a folder on the way to rel is a link that leads nowhere
// now: its share may only be away, which says nothing about the files on it.
func underDeadLink(root, rel string) bool {
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		full := filepath.Join(root, filepath.FromSlash(d))
		if _, err := os.Stat(full); err == nil {
			return false
		}
		if _, err := os.Lstat(full); err == nil {
			return true
		}
	}
	return false
}
