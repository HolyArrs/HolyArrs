package mediaservers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// itemRefresh is the query of a Jellyfin item refresh: look through its
// folders again and fill only missing details, so titles and episode numbers
// already there stay (a replace-all refresh can wipe them).
const itemRefresh = "/Refresh?Recursive=true&MetadataRefreshMode=Default&ImageRefreshMode=Default&ReplaceAllMetadata=false&ReplaceAllImages=false"

// jellyfinRefresh refreshes, for each folder of the batch, the nearest thing
// Jellyfin knows: the movie, show or artist at that folder, else the library
// that holds the folder (a new title, or a delete). A folder in two libraries
// is refreshed in both. A folder in no movie, TV
// or music library, or a server that does not list its libraries or their
// titles, gets one full library refresh, as before. Jellyfin accepts the
// path report without reliably indexing a newly created file, and a full
// refresh scans every library and can sit idle; a title's own refresh finds
// its new files at once.
func (l *Linker) jellyfinRefresh(ctx context.Context, m domain.MediaServer, us []Update) error {
	libs, err := l.Libraries(ctx, m)
	if err != nil {
		return l.jellyfinRefreshAll(ctx, m)
	}
	listed := map[string][]jellyfinItem{}
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, u := range us {
		holding := holdingLibraries(libs, u.Path)
		if len(holding) == 0 {
			return l.jellyfinRefreshAll(ctx, m)
		}
		for _, lib := range holding {
			if u.Change == Deleted {
				add(lib.Key)
				continue
			}
			items, ok := listed[lib.Key]
			if !ok {
				items, err = l.jellyfinItems(ctx, m, lib.Key)
				if err != nil {
					return l.jellyfinRefreshAll(ctx, m)
				}
				listed[lib.Key] = items
			}
			found := false
			for _, it := range items {
				// The title's folder itself (a show, an artist), a folder inside
				// it (an album), or a file in the folder (a movie).
				if it.ID != "" && it.Path != "" && (it.Path == u.Path || under(u.Path, it.Path) || under(it.Path, u.Path)) {
					add(it.ID)
					found = true
				}
			}
			if !found {
				add(lib.Key)
			}
		}
	}
	for _, id := range ids {
		if _, err := l.do(ctx, m, http.MethodPost, "/Items/"+url.PathEscape(id)+itemRefresh, nil); err != nil {
			return err
		}
	}
	return nil
}

func (l *Linker) jellyfinRefreshAll(ctx context.Context, m domain.MediaServer) error {
	_, err := l.do(ctx, m, http.MethodPost, "/Library/Refresh", nil)
	return err
}

// jellyfinItem is one title right under a library.
type jellyfinItem struct {
	ID   string `json:"Id"`
	Path string `json:"Path"`
}

// jellyfinItems lists the titles right under a library with their paths.
func (l *Linker) jellyfinItems(ctx context.Context, m domain.MediaServer, lib string) ([]jellyfinItem, error) {
	b, err := l.do(ctx, m, http.MethodGet, "/Items?ParentId="+url.QueryEscape(lib)+"&Fields=Path&EnableImages=false&EnableUserData=false&EnableTotalRecordCount=false", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Items []jellyfinItem `json:"Items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// holdingLibraries finds every library with a folder that holds p, as two
// libraries may share a folder. A library's own folder is not held: that is
// the whole library anyway.
func holdingLibraries(libs []Library, p string) []Library {
	var out []Library
	for _, lib := range libs {
		for _, root := range lib.Paths {
			if under(p, root) {
				out = append(out, lib)
				break
			}
		}
	}
	return out
}

// under says whether p is inside the folder dir, with either separator.
func under(p, dir string) bool {
	dir = strings.TrimRight(dir, `/\`)
	return dir != "" && (strings.HasPrefix(p, dir+"/") || strings.HasPrefix(p, dir+`\`))
}
