package library

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Saved files: artwork and full details files beside each movie, show and
// episode, so a media server finds everything in the folder. Two runs exist.
// Fill missing saves only files that are not there, so a second run with
// nothing missing touches nothing and asks nothing of the details source.
// Refresh writes again only files HolyArrs saved itself and nobody changed
// since, checked by fingerprint. A file someone else made or changed is
// never written over, whatever it says inside.

// KindWriteLocalFiles saves the artwork and details files of one title
// (subject), or of every movie and show when it has none.
const KindWriteLocalFiles = "write_local_files"

// The runs of KindWriteLocalFiles, its "mode" param.
const (
	LocalMissing = "missing"
	LocalRefresh = "refresh"
)

// ErrLocalFilesOff means saving files is off, so nothing is queued.
var ErrLocalFilesOff = errors.New("saving artwork and details files is off: turn it on in Settings > Naming first")

// Skip reasons, which the page shows in words.
const (
	skipNoTMDB      = "no_tmdb_id"
	skipNoDetails   = "details_unavailable"
	skipNoPicture   = "no_picture"
	skipPictureFail = "picture_failed"
	skipNoBanner    = "no_banner_source"
	skipWriteFailed = "write_failed"
	skipNoEpisode   = "episode_unknown"
)

// localFileEvents are the Event kinds after which a title may lack files:
// its folder got files or moved, or its details changed.
var localFileEvents = map[string]bool{
	"import_done": true, "import_partly_done": true, domain.EventTitleMoved: true, domain.EventRenamed: true,
	"adopted": true, "details_source_changed": true,
}

// WatchLocalFiles queues filling a title's missing files after an Event
// that can leave some missing, while saving is on. A burst of Events on one
// title is one Job. The import itself never waits for it or fails with it.
func (s *Service) WatchLocalFiles() {
	s.Store.OnEvent(func(e domain.Event) {
		// Asked before anything starts: while saving is off an Event
		// costs one settings read and starts nothing.
		if !localFileEvents[e.Kind] || e.TitleID == nil || !startup.FeatureOn(startup.LocalArtworkNFO) {
			return
		}
		if _, on := s.localFilesOn(context.Background()); !on {
			return
		}
		id := *e.TitleID
		go jobs.Guard("local_files", func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := s.QueueLocalFiles(ctx, id, LocalMissing, domain.System); err != nil && !errors.Is(err, ErrLocalFilesOff) {
				log.Printf("library: queue saved files: %v", err)
			}
		})
	})
}

// QueueLocalFiles queues a run over one title, or every title for titleID
// 0. While saving is off it queues nothing and answers ErrLocalFilesOff.
func (s *Service) QueueLocalFiles(ctx context.Context, titleID int64, mode string, by domain.Actor) (int64, error) {
	if mode != LocalMissing && mode != LocalRefresh {
		return 0, fmt.Errorf("mode must be %s or %s", LocalMissing, LocalRefresh)
	}
	if _, on := s.localFilesOn(ctx); !on {
		return 0, ErrLocalFilesOff
	}
	if s.Queue == nil {
		return 0, errors.New("no job queue")
	}
	var subject *domain.Subject
	key := KindWriteLocalFiles + ":" + mode
	if titleID > 0 {
		subject = &domain.Subject{Type: "title", ID: titleID}
		key += ":" + strconv.FormatInt(titleID, 10)
	}
	id, _, err := s.Queue.Enqueue(ctx, KindWriteLocalFiles, subject, map[string]any{"mode": mode}, key, by)
	return id, err
}

// localTally counts what a run did.
type localTally struct {
	Saved     int `json:"saved"`
	Refreshed int `json:"refreshed"`
	Kept      int `json:"kept"`
	Skipped   int `json:"skipped"`
}

func (a *localTally) add(b localTally) {
	a.Saved += b.Saved
	a.Refreshed += b.Refreshed
	a.Kept += b.Kept
	a.Skipped += b.Skipped
}

func (s *Service) handleWriteLocalFiles(ctx context.Context, r *jobs.Run) error {
	// A Job queued while saving was on finds it off now: it does nothing.
	if _, on := s.localFilesOn(ctx); !on {
		r.SetResult(map[string]any{"off": true})
		return nil
	}
	mode, _ := r.Job.Params["mode"].(string)
	if mode != LocalRefresh {
		mode = LocalMissing
	}
	var ids []int64
	if r.Job.Subject != nil && r.Job.Subject.Type == "title" {
		ids = []int64{r.Job.Subject.ID}
	} else {
		ts, err := mediafiles.LiveTitleIDs(ctx, s.Store.Read(), 0)
		if err != nil {
			return err
		}
		for _, t := range ts {
			ids = append(ids, t.ID)
		}
	}
	var total localTally
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := s.SaveLocalFiles(ctx, id, mode)
		if errors.Is(err, ErrLocalFilesOff) {
			break
		}
		if err != nil {
			log.Printf("library: saved files of title %d: %v", id, err)
		}
		total.add(n)
		if i%50 == 49 || i == len(ids)-1 {
			_ = r.Progress(ctx, float64(i+1)/float64(len(ids)), fmt.Sprintf("%d of %d titles", i+1, len(ids)))
		}
	}
	r.SetResult(map[string]any{"mode": mode, "saved": total.Saved, "refreshed": total.Refreshed, "kept": total.Kept, "skipped": total.Skipped})
	return nil
}

// localTarget is one file a title may get.
type localTarget struct {
	kind      string // the row kind: nfo, poster, ..., season_poster:<n>, thumb
	art       string // the artwork choice it needs; "" for a details file
	versionID int64
	fileID    int64 // the video it sits beside; 0 for the Version's folder
	dir       string
	// base is the name without extension; ext is fixed for details files
	// and taken from the picture for artwork.
	base string
	ext  string
	// others are names (lower case, without extension for artwork) whose
	// file counts as one already there, made by someone else.
	others []string
	// extraDir is a second folder whose extraOthers also count (a season
	// folder's own poster).
	extraDir    string
	extraOthers []string
	season      int
	items       []mediafiles.Item
	root        string // the Library folder
	folder      int64
}

func (t localTarget) isNFO() bool { return t.ext == ".nfo" }

// localWork is what one title's run decided for one target.
type localWork struct {
	t      localTarget
	rec    *localRecord
	action string // write, replace (a legacy ID file or a refresh)
}

// SaveLocalFiles runs over one title. It answers ErrLocalFilesOff when
// saving went off before it began.
func (s *Service) SaveLocalFiles(ctx context.Context, titleID int64, mode string) (localTally, error) {
	var tally localTally
	choice, on := s.localFilesOn(ctx)
	if !on {
		return tally, ErrLocalFilesOff
	}
	db := s.Store.Read()
	var t mediafiles.Title
	if err := database.Get(ctx, db, "titles", titleID, &t); err != nil {
		return tally, err
	}
	if t.Kind != "movie" && t.Kind != "show" || t.State == "removed" {
		return tally, nil
	}
	targets, err := s.localTargets(ctx, t, choice)
	if err != nil || len(targets) == 0 {
		return tally, err
	}
	recs, err := localRecordsOf(ctx, db, titleID)
	if err != nil {
		return tally, err
	}
	var work []localWork
	for _, tg := range targets {
		w, kept := s.decideLocal(ctx, t, tg, recs, mode)
		if kept {
			tally.Kept++
		}
		if w != nil {
			work = append(work, *w)
		}
	}
	if len(work) == 0 {
		return tally, nil
	}
	src := &localSource{s: s, title: t, langs: choice.Languages()}
	for _, w := range work {
		if err := ctx.Err(); err != nil {
			return tally, err
		}
		// Saving may have been turned off, or this folder's choice
		// changed, since the run began: nothing more is fetched.
		if _, on := s.localFilesOn(ctx); !on {
			return tally, nil
		}
		if !s.localStillWanted(ctx, w.t) {
			continue
		}
		done, err := s.saveLocal(ctx, t, src, w)
		switch {
		case err != nil:
			tally.Skipped++
		case done && w.action == "replace" && w.rec != nil && w.rec.State == "saved":
			tally.Refreshed++
		case done:
			tally.Saved++
		default:
			tally.Kept++
		}
	}
	return tally, nil
}

// localTargets lists the files a title may get under the choices of each
// of its Library folders.
func (s *Service) localTargets(ctx context.Context, t mediafiles.Title, choice LocalFiles) ([]localTarget, error) {
	db := s.Store.Read()
	vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ?", t.ID)
	if err != nil {
		return nil, err
	}
	var out []localTarget
	for _, v := range vs {
		var lf mediafiles.LibraryFolder
		if database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf) != nil || lf.LookOnly || lf.StandIn {
			continue
		}
		nfo, art := choice.For(lf.ID)
		if !nfo && len(art) == 0 {
			continue
		}
		fs, err := database.Select[mediafiles.File](ctx, db, "files", "version_id = ? AND role = 'main' AND state = 'present'", v.ID)
		if err != nil {
			return nil, err
		}
		sort.Slice(fs, func(i, j int) bool { return fs[i].RelativePath < fs[j].RelativePath })
		var videos []localVideo
		for _, f := range fs {
			p := filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath))
			if !importer.InsideReal(lf.Path, filepath.Dir(p)) {
				continue
			}
			items, err := mediafiles.SlotItemsOf(ctx, db, f.SlotIDs)
			if err != nil {
				return nil, err
			}
			lv := localVideo{file: f, path: p}
			for _, it := range items {
				lv.items = append(lv.items, it)
			}
			sort.Slice(lv.items, func(i, j int) bool { return episodeKey(lv.items[i]) < episodeKey(lv.items[j]) })
			videos = append(videos, lv)
		}
		if len(videos) == 0 {
			continue // nothing is in the folder yet for a server to find
		}
		base := localTarget{versionID: v.ID, root: lf.Path, folder: lf.ID}
		folder := ""
		if v.FolderName != "" {
			folder = filepath.Join(lf.Path, filepath.FromSlash(v.FolderName))
		}
		if folder != "" && !importer.InsideReal(lf.Path, folder) {
			continue
		}
		if t.Kind == "movie" {
			out = append(out, movieTargets(base, folder, v.SharedFolder || lf.Flat || folder == "", videos, nfo, art)...)
		} else if folder != "" {
			out = append(out, showTargets(base, folder, videos, nfo, art)...)
		}
	}
	return out, nil
}

// localVideo is one main video file with the episodes it holds.
type localVideo struct {
	file  mediafiles.File
	path  string
	items []mediafiles.Item
}

func (v localVideo) stem() string {
	b := filepath.Base(v.path)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

func episodeKey(it mediafiles.Item) int {
	k := 0
	if it.Numbers.Season != nil {
		k = *it.Numbers.Season * 100000
	}
	if it.Numbers.Episode != nil {
		k += *it.Numbers.Episode
	}
	return k
}

func lower(names ...string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.ToLower(n)
	}
	return out
}

// movieTargets are a movie's files: in its own folder movie.nfo, poster.jpg
// and the rest; in a folder it shares with other movies, names after each
// video, so two movies never claim one file.
func movieTargets(base localTarget, folder string, shared bool, videos []localVideo, nfo bool, art map[string]bool) []localTarget {
	var out []localTarget
	kinds := []struct{ art, name string }{{ArtPoster, "poster"}, {ArtFanart, "fanart"}, {ArtBanner, "banner"}, {ArtClearLogo, "clearlogo"}}
	if !shared {
		var stems []string
		for _, v := range videos {
			stems = append(stems, strings.ToLower(v.stem()))
		}
		t := base
		t.dir = folder
		if nfo {
			n := t
			n.kind, n.base, n.ext = "nfo", "movie", ".nfo"
			n.others = append(lower(movieNFOName), suffixed(stems, ".nfo")...)
			out = append(out, n)
		}
		alias := map[string][]string{ArtPoster: {"folder", "cover"}, ArtFanart: {"backdrop", "background"}, ArtClearLogo: {"logo"}}
		for _, k := range kinds {
			if !art[k.art] {
				continue
			}
			a := t
			a.kind, a.art, a.base = k.art, k.art, k.name
			a.others = append(append([]string{k.name}, alias[k.art]...), suffixed(stems, "-"+k.name)...)
			out = append(out, a)
		}
		return out
	}
	for _, v := range videos {
		t := base
		t.dir, t.fileID = filepath.Dir(v.path), v.file.ID
		stem := v.stem()
		if nfo {
			n := t
			n.kind, n.base, n.ext = "nfo", stem, ".nfo"
			n.others = lower(stem + ".nfo")
			out = append(out, n)
		}
		for _, k := range kinds {
			if !art[k.art] {
				continue
			}
			a := t
			a.kind, a.art, a.base = k.art, k.art, stem+"-"+k.name
			a.others = lower(stem + "-" + k.name)
			out = append(out, a)
		}
	}
	return out
}

func suffixed(stems []string, suffix string) []string {
	out := make([]string, len(stems))
	for i, s := range stems {
		out[i] = s + suffix
	}
	return out
}

// showTargets are a show's files: tvshow.nfo and the show's artwork in its
// folder, a poster for each season it has files in (specials included), and
// beside each episode's video its details file and thumbnail.
func showTargets(base localTarget, folder string, videos []localVideo, nfo bool, art map[string]bool) []localTarget {
	var out []localTarget
	t := base
	t.dir = folder
	if nfo {
		n := t
		n.kind, n.base, n.ext, n.others = "nfo", "tvshow", ".nfo", lower(showNFOName)
		out = append(out, n)
	}
	alias := map[string][]string{ArtPoster: {"folder"}, ArtFanart: {"backdrop", "background"}, ArtClearLogo: {"logo"}}
	for _, k := range []struct{ art, name string }{{ArtPoster, "poster"}, {ArtFanart, "fanart"}, {ArtBanner, "banner"}, {ArtClearLogo, "clearlogo"}} {
		if art[k.art] {
			a := t
			a.kind, a.art, a.base = k.art, k.art, k.name
			a.others = append([]string{k.name}, alias[k.art]...)
			out = append(out, a)
		}
	}
	seasons := map[int]string{} // season number -> its folder, when it has its own
	for _, v := range videos {
		for _, it := range v.items {
			if it.Numbers.Season == nil {
				continue
			}
			d := filepath.Dir(v.path)
			if d == folder {
				d = ""
			}
			if _, ok := seasons[*it.Numbers.Season]; !ok || d == "" {
				seasons[*it.Numbers.Season] = d
			}
		}
	}
	if art[ArtSeasonPoster] {
		var numbers []int
		for n := range seasons {
			numbers = append(numbers, n)
		}
		sort.Ints(numbers)
		for _, n := range numbers {
			a := t
			a.art, a.season = ArtSeasonPoster, n
			a.kind = ArtSeasonPoster + ":" + strconv.Itoa(n)
			a.base = fmt.Sprintf("season%02d-poster", n)
			if n == 0 {
				a.base = "season-specials-poster"
			}
			a.others = []string{a.base, strings.TrimSuffix(a.base, "-poster")}
			if d := seasons[n]; d != "" {
				// Jellyfin and Emby also read a season folder's own poster.
				a.extraDir, a.extraOthers = d, []string{"poster", "folder"}
			}
			out = append(out, a)
		}
	}
	for _, v := range videos {
		if len(v.items) == 0 {
			continue
		}
		e := base
		e.dir, e.fileID, e.items = filepath.Dir(v.path), v.file.ID, v.items
		stem := v.stem()
		if nfo {
			n := e
			n.kind, n.base, n.ext, n.others = "nfo", stem, ".nfo", lower(stem+".nfo")
			out = append(out, n)
		}
		if art[ArtEpisodeThumb] {
			a := e
			a.kind, a.art, a.base = "thumb", ArtEpisodeThumb, stem+"-thumb"
			a.others = lower(stem+"-thumb", stem)
			out = append(out, a)
		}
	}
	return out
}

// imageExts are the picture endings a file already there may have.
var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".tbn": true}

// presentLocal lists the files that answer one of the target's names, as
// paths.
func presentLocal(t localTarget) []string {
	out := presentIn(t.dir, t.others, t.isNFO())
	if t.extraDir != "" {
		out = append(out, presentIn(t.extraDir, t.extraOthers, t.isNFO())...)
	}
	return out
}

func presentIn(dir string, names []string, nfo bool) []string {
	want := map[string]bool{}
	for _, o := range names {
		want[o] = true
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		l := strings.ToLower(e.Name())
		key := l
		if !nfo {
			ext := filepath.Ext(l)
			if !imageExts[ext] {
				continue
			}
			key = strings.TrimSuffix(l, ext)
		}
		if want[key] {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}
