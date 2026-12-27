package library

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie kept as one .iso in its own folder of a look-only Library folder
// is that movie's copy, by a whole rescan and by the title's own (#2441).
func TestLookOnlyDiscImage(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string // in the movie folder, by name
		look  bool
		want  string // the linked file's name; "" for none
	}{
		{"one image", map[string]string{"Film.ISO": "disc"}, true, "Film.ISO"},
		{"with a trailer and junk", map[string]string{"Film.iso": "disc", "Film-trailer.mkv": "t", "._Film.iso": "x", "Film-sample.iso": "s", "Extras/Bonus.iso": "b", "poster.jpg": "p"}, true, "Film.iso"},
		{"a video wins", map[string]string{"Film.iso": "disc", "Film.mkv": "video"}, true, "Film.mkv"},
		{"two images", map[string]string{"Film cd1.iso": "a", "Film cd2.iso": "b"}, true, ""},
		{"empty image", map[string]string{"Film.iso": ""}, true, ""},
		{"image in a subfolder", map[string]string{"Disc1/Film.iso": "disc"}, true, ""},
		{"writable folder", map[string]string{"Film.iso": "disc"}, false, ""},
	} {
		for _, one := range []bool{false, true} {
			t.Run(c.name+map[bool]string{false: " whole", true: " title"}[one], func(t *testing.T) {
				svc, s, id, rel := movieWithFoundCopy(t, "")
				ctx := context.Background()
				_, lf := folderOfMovie(t, s, id)
				dir := path.Dir(rel)
				if err := os.Remove(filepath.Join(lf.Path, filepath.FromSlash(rel))); err != nil {
					t.Fatal(err)
				}
				for name, body := range c.files {
					writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(dir+"/"+name)), body)
				}
				if c.look {
					on := true
					if _, err := UpdateFolder(ctx, s, lf.ID, FolderChange{LookOnly: &on}, domain.System); err != nil {
						t.Fatal(err)
					}
				}
				for range 2 {
					var err error
					if one {
						_, err = svc.RescanTitle(ctx, id, domain.System)
					} else {
						_, err = svc.Rescan(ctx, domain.System)
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				sl := slotsOf(t, s, id)[0]
				if c.want == "" {
					if sl.FileID != nil {
						t.Fatalf("linked a file: %+v", sl)
					}
					return
				}
				if sl.FileID == nil {
					t.Fatalf("no file linked: %+v", sl)
				}
				var f mediafiles.File
				if err := database.Get(ctx, s.Read(), "files", *sl.FileID, &f); err != nil || f.RelativePath != dir+"/"+c.want || f.State != "present" || f.Size == 0 {
					t.Fatalf("linked file %+v %v", f, err)
				}
				if strings.EqualFold(path.Ext(c.want), ".iso") && f.Quality.Source != "disc_image" {
					t.Fatalf("source %q", f.Quality.Source)
				}
				var rows int
				if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM files WHERE relative_path = ?", f.RelativePath).Scan(&rows); err != nil || rows != 1 {
					t.Fatalf("rows for the file: %d %v", rows, err)
				}
				if _, err := os.Stat(filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath))); err != nil {
					t.Fatalf("the file on disk: %v", err)
				}
			})
		}
	}
}
