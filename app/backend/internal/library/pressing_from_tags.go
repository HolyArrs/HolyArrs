package library

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// taggedRelease is the MusicBrainz release id most of an album's files
// carry, or "" when no id is held by more than half of the files read.
func taggedRelease(abs []string) string {
	count := map[string]int{}
	for _, p := range abs {
		if tg, err := importer.ReadFileTags(p); err == nil && tg.ReleaseID != "" {
			count[strings.ToLower(tg.ReleaseID)]++
		}
	}
	for id, n := range count {
		if n*2 > len(abs) {
			return id
		}
	}
	return ""
}

// pressingByID is the index of the Pressing with that MusicBrainz release
// id, or -1.
func pressingByID(ps []domain.AlbumPressing, id string) int {
	if id == "" {
		return -1
	}
	for i, p := range ps {
		if strings.EqualFold(p.MBID, id) {
			return i
		}
	}
	return -1
}

// chosenByPerson says one of the Pressings was picked by hand.
func chosenByPerson(ps []domain.AlbumPressing) bool {
	for _, p := range ps {
		if p.Chosen && p.ChosenBy == "person" {
			return true
		}
	}
	return false
}

// followFilePressing switches an album to the Pressing its files' tags
// name, when most files agree on one. A Pressing picked by hand stays. The
// choice counts as automatic, so a later refresh may still change it.
func (s *Service) followFilePressing(ctx context.Context, partID int64, ps []domain.AlbumPressing, abs []string, by domain.Actor) error {
	i := pressingByID(ps, taggedRelease(abs))
	if i < 0 || ps[i].Chosen || chosenByPerson(ps) {
		return nil
	}
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		var p mediafiles.Part
		if err := database.Get(ctx, tx, "parts", partID, &p); err != nil {
			return err
		}
		return s.choosePressingTx(ctx, tx, p, ps[i], "auto", by)
	})
}

// albumFilePaths are the absolute paths of an album folder's files.
func albumFilePaths(lib string, files []AdoptVideo) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = filepath.Join(lib, filepath.FromSlash(f.Path))
	}
	return out
}

// followFoundPressings does followFilePressing for each album whose folder
// the found files sit in, before the files are matched to tracks.
func (s *Service) followFoundPressings(ctx context.Context, files []importer.FoundMusicFile, by domain.Actor) error {
	byPart := map[int64][]string{}
	for _, f := range files {
		if f.FolderPartID != 0 {
			byPart[f.FolderPartID] = append(byPart[f.FolderPartID], f.Path)
		}
	}
	for partID, abs := range byPart {
		ps, err := database.Select[domain.AlbumPressing](ctx, s.Store.Read(), "pressings", "part_id = ? AND dropped_at IS NULL ORDER BY id", partID)
		if err != nil {
			return err
		}
		if err := s.followFilePressing(ctx, partID, ps, abs, by); err != nil {
			return err
		}
	}
	return nil
}
