package downloads

import (
	"context"
	"log"
	"path"
	"path/filepath"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// markOutsideByHand gives finished outside rows matched to a title the folder
// Import files by hand opens on. The person picks what to import there, so a
// title that already has files gets it too. Only names are compared: a list
// of thousands of torrents must not wait on the disk, and the import page
// checks the folder when it opens.
func (a *Web) markOutsideByHand(ctx context.Context, rows []DownloadRow, names map[int64]domain.Downloader) {
	ask := func(r DownloadRow) bool {
		return r.Outside && r.Linked && r.Phase == "done" && !filesNotReady(r.ClientHint)
	}
	if a.DLSync == nil || !slices.ContainsFunc(rows, ask) {
		return // no read when no row needs it
	}
	im := a.importer()
	im.SavePath = a.Manager().SavePath
	roots, err := im.ByHandRoots(ctx)
	if err != nil {
		log.Printf("downloads: reading the import folders: %v", err)
		return
	}
	taken := map[int64]takenFolders{}
	for i := range rows {
		r := &rows[i]
		if !ask(*r) {
			continue
		}
		j, ok := a.DLSync.Store.Item(r.DownloaderID, strings.ToLower(r.Hash))
		if !ok {
			continue
		}
		if _, read := taken[r.DownloaderID]; !read {
			taken[r.DownloaderID] = takenBy(a.DLSync.Store.Current(r.DownloaderID).Items)
		}
		if !taken[r.DownloaderID].shared(j) {
			r.ImportFolder = ownFolder(j, names[r.DownloaderID].PathMap, roots)
		}
	}
}

// takenFolders are the folders of one Downloader that hold more than one
// download, by its own paths. A Downloader can report such a folder as a
// torrent's own (rTorrent does, for files saved loose in it).
type takenFolders struct {
	around map[string]bool   // a save folder, or one with a download further in
	name   map[string]string // the download that is the folder; "" for several
}

func takenBy(jobs map[string]Job) takenFolders {
	f := takenFolders{around: map[string]bool{}, name: map[string]string{}}
	for _, j := range jobs {
		p := slashed(contentOf(j))
		if p == "" {
			continue
		}
		if was, ok := f.name[p]; ok && was != j.Name {
			f.name[p] = ""
		} else {
			f.name[p] = j.Name
		}
		for dir := path.Dir(p); !f.around[dir]; dir = path.Dir(dir) {
			f.around[dir] = true
		}
		if j.SavePath != "" && slashed(j.SavePath) != p {
			f.around[slashed(j.SavePath)] = true
		}
	}
	return f
}

// shared says j's folder holds other downloads too. The same download added
// twice, for two trackers, is still one.
func (f takenFolders) shared(j Job) bool {
	p := slashed(contentOf(j))
	return f.around[p] || f.name[p] == ""
}

func slashed(p string) string {
	if p == "" {
		return ""
	}
	return path.Clean(strings.ReplaceAll(p, `\`, "/"))
}

// filesNotReady says a finished torrent's files are on the move, being
// checked, or not there.
func filesNotReady(hint string) bool {
	return hint == "checking" || hint == "moving" || hint == "errored" || hint == "missing"
}

// ownFolder is a job's own folder (or one loose file) as HolyArrs sees it, or
// "" when it has none: files loose in the save folder sit among other
// downloads, and a path outside roots is one the import refuses.
func ownFolder(j Job, maps []domain.PathMap, roots []string) string {
	local := func(p string) string {
		out, ok := domain.MapPath(p, maps)
		if p == "" || !ok || !filepath.IsAbs(out) {
			return ""
		}
		return filepath.Clean(out)
	}
	p := local(contentOf(j))
	if p == "" || p == local(j.SavePath) || slices.Contains(roots, p) || !underAny(p, roots) {
		return ""
	}
	return p
}
