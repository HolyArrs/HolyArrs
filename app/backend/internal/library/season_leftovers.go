package library

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A media server writes artwork and metadata beside a show's videos. Left
// behind by a delete they keep the emptied season folder, and the server
// keeps showing the season (#2063). They leave with the videos, through the
// same list as the subtitles, so they are restored and emptied with them.
// Only the names media servers write are taken: anything else is a person's.

var (
	// episodeExtra follows an episode video's name: its .nfo, thumbnail,
	// preview index or trickplay folder.
	episodeExtra = regexp.MustCompile(`(?i)^(\.nfo|(-thumb)?\.(jpe?g|png|tbn|webp)|(-\d+-\d+)?\.bif|\.trickplay)$`)
	// seasonArt is a season folder's own artwork and metadata.
	seasonArt = regexp.MustCompile(`(?i)^(season\.nfo|(folder|poster|banner|fanart|backdrop\d*|landscape|thumb|logo|clearlogo|clearart|season(\d+|-specials)-(poster|banner|fanart|landscape))\.(jpe?g|png|tbn|webp))$`)
)

// addSeasonLeftovers puts the artwork and metadata of the deleted episodes
// in the plan, and for a season the season's own once no video of it stays.
func addSeasonLeftovers(ctx context.Context, db Reader, p *RemovePlan, t mediafiles.Title, season *int, now time.Time) error {
	if len(p.Held) == 0 {
		return nil
	}
	going := map[string]bool{}
	for _, h := range p.Held {
		going[filepath.Join(h.root, filepath.FromSlash(h.Path))] = true
	}
	add := func(i int, full string) {
		h := &p.Held[i]
		// A trickplay folder goes file by file.
		_ = filepath.WalkDir(full, func(f string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || going[f] || !importer.InsideReal(h.root, filepath.Dir(f)) {
				return nil
			}
			rel, err := filepath.Rel(h.root, f)
			if err != nil {
				return nil
			}
			m := SubtitleMove{From: filepath.ToSlash(rel)}
			to, err := importer.HoldPath(h.root, m.From, now)
			if err == nil {
				to, err = filepath.Rel(h.root, to)
			}
			if err != nil {
				m.Skip = err.Error()
			} else {
				m.To = filepath.ToSlash(to)
			}
			going[f] = true
			h.Subtitles = append(h.Subtitles, m)
			return nil
		})
	}

	for i, h := range p.Held {
		dir := filepath.Join(h.root, filepath.FromSlash(path.Dir(h.Path)))
		base := strings.TrimSuffix(path.Base(h.Path), path.Ext(h.Path))
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		// Another video of the same name that stays still uses them.
		if videoStays(dir, going, func(name string) bool {
			return strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), base)
		}) {
			continue
		}
		for _, e := range ents {
			n := e.Name()
			if len(n) > len(base) && strings.EqualFold(n[:len(base)], base) && episodeExtra.MatchString(n[len(base):]) {
				add(i, filepath.Join(dir, n))
			}
		}
	}
	if season == nil {
		return nil
	}

	// A kept file of the season still on disk keeps the season's artwork.
	for _, k := range p.Kept {
		if _, err := os.Lstat(filepath.Join(k.root, filepath.FromSlash(k.Path))); !errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	naming, err := mediafiles.ReadNaming(ctx, db)
	if err != nil {
		return err
	}
	naming = naming.ForShow(t)
	facts := mediafiles.NameFacts{Title: t.Name, TMDB: t.SourceIDs["tmdb"], TVDB: t.SourceIDs["tvdb"], IMDB: t.SourceIDs["imdb"]}
	if t.Year != nil {
		facts.Year = *t.Year
	}
	folders := map[string]bool{}
	for _, n := range []string{mediafiles.SeasonFolder(naming, facts, *season), "Season " + strconv.Itoa(*season), "Season 0" + strconv.Itoa(*season)} {
		if n != "" {
			folders[strings.ToLower(n)] = true
		}
	}
	nn := strconv.Itoa(*season)
	if *season < 10 {
		nn = "0" + nn
	}
	rootArt := "season" + nn + "-"
	if *season == 0 {
		rootArt = "season-specials-"
	}
	ofSeason := regexp.MustCompile(`(?i)s0*` + strconv.Itoa(*season) + `e\d+`)
	// An episode's thumbnail or .nfo under a name its video no longer has.
	orphan := regexp.MustCompile(`(?i)(-thumb\.(jpe?g|png|tbn|webp)|\.nfo|\.trickplay)$`)

	vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ?", t.ID)
	if err != nil {
		return err
	}
	for _, v := range vs {
		if v.FolderName == "" || v.SharedFolder {
			continue
		}
		dir, _, err := versionFolder(ctx, db, v)
		if err != nil {
			continue
		}
		dir = filepath.Clean(dir)
		// They travel with a video deleted from this show folder.
		at := -1
		for i, h := range p.Held {
			if h.LibraryFolderID == v.LibraryFolderID && strings.HasPrefix(filepath.Join(h.root, filepath.FromSlash(h.Path)), dir+string(filepath.Separator)) {
				at = i
			}
		}
		if at < 0 {
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		stays := videoStays(dir, going, ofSeason.MatchString)
		var art []string
		for _, e := range ents {
			n := e.Name()
			full := filepath.Join(dir, n)
			if e.IsDir() && folders[strings.ToLower(n)] {
				if videoStays(full, going, nil) {
					stays = true
					continue
				}
				inside, err := os.ReadDir(full)
				if err != nil {
					continue
				}
				for _, f := range inside {
					if seasonArt.MatchString(f.Name()) || ofSeason.MatchString(f.Name()) && orphan.MatchString(f.Name()) {
						add(at, filepath.Join(full, f.Name()))
					}
				}
			} else if strings.HasPrefix(strings.ToLower(n), rootArt) && seasonArt.MatchString(n) {
				art = append(art, full)
			}
		}
		if !stays {
			for _, full := range art {
				add(at, full)
			}
		}
	}
	return nil
}

// videoStays says a video in dir, or below it, is not among the files going.
// With name set only dir itself is read, and only the names it accepts count.
// A folder that cannot be read counts as holding one.
func videoStays(dir string, going map[string]bool, name func(string) bool) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			found = true
		case d.IsDir():
			if name != nil && p != dir {
				return filepath.SkipDir
			}
			return nil
		case !importer.IsVideo(filepath.Ext(p)) && !strings.EqualFold(filepath.Ext(p), ".strm"):
			return nil
		case !going[p] && (name == nil || name(d.Name())):
			found = true
		default:
			return nil
		}
		return filepath.SkipAll
	})
	return found
}

// removeTrickplayDirs removes the trickplay folders the moved files emptied.
func removeTrickplayDirs(held []RemoveFile) {
	for _, h := range held {
		for _, m := range h.Subtitles {
			for d := path.Dir(m.From); strings.Contains(strings.ToLower(d), ".trickplay"); d = path.Dir(d) {
				_ = os.Remove(filepath.Join(h.root, filepath.FromSlash(d))) // only an empty one goes
			}
		}
	}
}
