package downloads

import (
	"os"
	"path/filepath"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// completeOnDisk reports whether a torrent its Downloader no longer lists was last
// seen complete and its files are still in its save folder at full size. A
// client set to remove a torrent at a seed ratio it already meets (Deluge
// labels with a very low ratio, for example) can drop it between two syncs,
// right as it finishes, while the files stay on disk for the import.
//
// Files the client listed but that are not on disk count as ones the person
// chose not to download. A file on disk with another size means the folder is
// not what the client finished, so nothing is imported from it.
func completeOnDisk(d domain.Download, dr domain.Downloader) bool {
	if dr.Protocol != "torrent" || d.Progress < 1 || d.SavePath == "" || len(d.FilesSeen) == 0 {
		return false
	}
	root, ok := domain.MapPath(d.SavePath, dr.PathMap)
	if !ok || !filepath.IsAbs(root) {
		return false
	}
	// found counts video, music and archive files: a leftover .nfo or .txt is not the download.
	found := 0
	for _, f := range d.FilesSeen {
		name := filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/"))
		p := filepath.Join(root, name)
		// The same check as the import: a name that leaves the save folder is never read.
		if name == "" || filepath.IsAbs(name) || !strings.HasPrefix(p, filepath.Clean(root)+string(filepath.Separator)) {
			return false
		}
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			continue
		case !fi.Mode().IsRegular() || fi.Size() != f.Size:
			return false
		}
		if isMediaExt(name) || archiveExt[strings.ToLower(filepath.Ext(name))] {
			found++
		}
	}
	return found > 0
}
