package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ErrNotACut says a leftover cannot become its own Version: it is not a
// found movie video in the folder of one of the title's Versions.
var ErrNotACut = errors.New("only a leftover movie video in this movie's folder can become its own Version")

// LeftoverVersion makes a leftover video of a movie its own Version (#1790):
// two cuts kept in one folder, as Jellyfin reads them. The new Version
// shares the folder; both then own only their own file. Nothing on disk
// moves. When the Version the file was left on has no copy and exactly one
// other cut is left, that cut is linked to it, so one click settles both.
func (s *Service) LeftoverVersion(ctx context.Context, titleID, fileID int64, label string, by domain.Actor) (mediafiles.Version, error) {
	var v mediafiles.Version
	var t mediafiles.Title
	if err := database.Get(ctx, s.Store.Read(), "titles", titleID, &t); err != nil {
		return v, err
	}
	var f mediafiles.File
	if err := database.Get(ctx, s.Store.Read(), "files", fileID, &f); err != nil {
		return v, ErrNoSuchFile
	}
	from, err := versionOf(ctx, s.Store.Read(), titleID, f.VersionID)
	if err != nil {
		return v, ErrNoSuchFile
	}
	if t.Kind != "movie" || f.Origin != "found" || f.State != "present" || len(f.SlotIDs) > 0 || f.Protected ||
		from.FolderName == "" || !strings.HasPrefix(f.RelativePath, from.FolderName+"/") || movieExtraIn(from.FolderName, strings.TrimPrefix(f.RelativePath, from.FolderName+"/")) {
		return v, ErrNotACut
	}
	name := strings.TrimSuffix(path.Base(f.RelativePath), path.Ext(f.RelativePath))
	if strings.TrimSpace(label) == "" {
		label = CutName(name)
	}
	edition := importer.ParsedEdition(name)
	if edition == "" {
		edition = strings.TrimSpace(label)
	}
	v, err = AddVersion(ctx, s.Store, titleID, VersionInput{Label: label, LibraryFolderID: from.LibraryFolderID, PickRulesID: from.PickRulesID,
		Edition: edition, AudioLanguages: []string{}, SharedWith: from.ID}, s.DownloadFolders(ctx), s.now(), by)
	if err != nil {
		return v, err
	}
	unlock := s.Store.LockFiles()
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE files SET version_id = ?, leftover_reason = NULL, leftover_dismissed = 0 WHERE id = ? AND version_id = ?", v.ID, f.ID, from.ID)
		return err
	})
	if err == nil {
		_, err = s.adoptMovieCopy(ctx, titleID, v.ID, CopyAdoption{RelativePath: f.RelativePath, ConfirmedEdition: edition}, true, by)
	}
	if err != nil {
		// Put the note back and drop the empty Version: nothing half done.
		_ = s.Store.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE files SET version_id = ?, leftover_reason = ?, leftover_dismissed = ? WHERE id = ? AND version_id = ? AND origin = 'found'",
				from.ID, f.LeftoverReason, f.LeftoverDismissed, f.ID, v.ID)
			return err
		})
		unlock()
		_ = RemoveVersion(ctx, s.Store, titleID, v.ID, by)
		return mediafiles.Version{}, fmt.Errorf("%w: %v", ErrNotACut, err)
	}
	s.linkLastCut(ctx, titleID, from, by)
	unlock()
	s.VersionEvent(ctx, t, "Added the "+v.Label+" Version from "+path.Base(f.RelativePath), v, by)
	return v, nil
}

// linkLastCut links the one cut left on Version from when it has no copy.
func (s *Service) linkLastCut(ctx context.Context, titleID int64, from mediafiles.Version, by domain.Actor) {
	var filled int
	_ = s.Store.Read().QueryRowContext(ctx, "SELECT count(*) FROM files WHERE version_id = ? AND origin != 'found' AND state = 'present'", from.ID).Scan(&filled)
	if filled > 0 {
		return
	}
	notes, err := database.Select[mediafiles.File](ctx, s.Store.Read(), "files",
		"version_id = ? AND origin = 'found' AND state = 'present' AND leftover_reason = 'movie_more_than_one'", from.ID)
	if err != nil || len(notes) != 1 {
		return
	}
	_, _ = s.adoptMovieCopy(ctx, titleID, from.ID, CopyAdoption{RelativePath: notes[0].RelativePath}, true, by)
}

// CutName is the Version name a cut's file name gives: the part after the
// last " - ", as Jellyfin names versions ("Movie (1994) - Extended Cut"),
// else the edition the name gives, else "Other cut".
func CutName(name string) string {
	if i := strings.LastIndex(name, " - "); i > 0 {
		if s := strings.TrimSpace(name[i+3:]); s != "" {
			if l, err := CleanLabel(s); err == nil {
				return l
			}
		}
	}
	if e := importer.ParsedEdition(name); e != "" {
		return e
	}
	return "Other cut"
}

// cutsFolderScanner says the shared Version v still looks for new videos
// in its folder: the folder holds cuts of one movie only (#1790), at least
// two Versions of it, and v is the first of them, so one Version records a
// new cut. A folder shared with other movies (a collection) is left alone,
// as before.
func (s *Service) cutsFolderScanner(ctx context.Context, v mediafiles.Version) bool {
	var first int64
	var mine, others int
	err := s.Store.Read().QueryRowContext(ctx, `SELECT coalesce(min(CASE WHEN title_id = ? THEN id END), 0), count(CASE WHEN title_id = ? THEN 1 END), count(CASE WHEN title_id != ? THEN 1 END)
		FROM versions WHERE library_folder_id = ? AND lower(folder_name) = lower(?) AND title_id IN (SELECT id FROM titles WHERE state != 'removed')`,
		v.TitleID, v.TitleID, v.TitleID, v.LibraryFolderID, v.FolderName).Scan(&first, &mine, &others)
	if err != nil || first != v.ID || mine < 2 || others > 0 {
		return false
	}
	var foreign int
	err = s.Store.Read().QueryRowContext(ctx, `SELECT count(*) FROM files f JOIN versions o ON o.id = f.version_id JOIN titles t ON t.id = o.title_id
		WHERE o.library_folder_id = ? AND o.title_id != ? AND t.state != 'removed' AND f.state IN ('present','missing') AND lower(f.relative_path) LIKE lower(?) ESCAPE '\'`,
		v.LibraryFolderID, v.TitleID, likePrefix(v.FolderName)+"/%").Scan(&foreign)
	return err == nil && foreign == 0
}

// likePrefix escapes a folder name for a LIKE pattern.
func likePrefix(s string) string {
	return strings.NewReplacer(`\`, `\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
