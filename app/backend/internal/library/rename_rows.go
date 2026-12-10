package library

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// planRows holds the Versions and Library folders a rename plan reads, so
// each is read once for the whole plan instead of once per file.
type planRows struct {
	versions map[int64]mediafiles.Version
	folders  map[int64]mediafiles.LibraryFolder
}

// mainFiles reads the main Files of the Titles in one go, by Title, in id
// order, with their Versions and every Library folder.
func mainFiles(ctx context.Context, db Reader, titles []mediafiles.Title) (map[int64][]mediafiles.File, planRows, error) {
	rows := planRows{versions: map[int64]mediafiles.Version{}, folders: map[int64]mediafiles.LibraryFolder{}}
	ids := make([]int64, len(titles))
	for i, t := range titles {
		ids[i] = t.ID
	}
	vs, lfs, files, err := mediafiles.MainFilesOf(ctx, db, ids)
	if err != nil {
		return nil, rows, err
	}
	for _, v := range vs {
		rows.versions[v.ID] = v
	}
	for _, lf := range lfs {
		rows.folders[lf.ID] = lf
	}
	out := map[int64][]mediafiles.File{}
	for _, f := range files {
		tid := rows.versions[f.VersionID].TitleID
		out[tid] = append(out[tid], f)
	}
	return out, rows, nil
}
