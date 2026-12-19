package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Theme songs: with Download theme songs on for movies or shows, a title's
// first import looks for its theme and saves it as theme.mp3 in the title's
// own folder, where Plex, Jellyfin, Emby and Kodi play it. A title page can
// look again, choose among candidates or take a file by hand, and Fill
// missing themes looks for every title without one. An existing theme.mp3
// is never replaced, and turning the setting off deletes nothing.

// The theme song Job kinds.
const (
	KindFindThemeSong  = "find_theme_song"  // look for one title's theme (subject)
	KindSaveThemeSong  = "save_theme_song"  // save the candidate a person chose
	KindFillThemeSongs = "fill_theme_songs" // look for every title without a theme
)

// The settings keys, beside the other rules for files in the Library
// folders. Each media type has its own key, written only when a person
// changes it; a missing key is off, so new and upgraded installs start with
// both off.
const (
	themeGroup     = "where_files_go"
	themeMoviesKey = "theme_songs_movies"
	themeShowsKey  = "theme_songs_shows"
)

// ThemeSongSettings says which media types get theme songs.
type ThemeSongSettings struct {
	Movies bool `json:"movies"`
	Shows  bool `json:"shows"`
}

// ThemeSongChange is a change to the settings: only the values sent change.
type ThemeSongChange struct {
	Movies *bool `json:"movies"`
	Shows  *bool `json:"shows"`
}

// ReadThemeSongSettings reads the settings; each is off until turned on.
func ReadThemeSongSettings(ctx context.Context, db database.Querier) (ThemeSongSettings, error) {
	m, err := database.Setting(ctx, db, themeGroup, themeMoviesKey)
	if err != nil {
		return ThemeSongSettings{}, err
	}
	s, err := database.Setting(ctx, db, themeGroup, themeShowsKey)
	return ThemeSongSettings{Movies: m == "true", Shows: s == "true"}, err
}

// SaveThemeSongSettings writes the values c holds in one transaction and
// answers the settings as they then are. A value c leaves out keeps its row.
func SaveThemeSongSettings(ctx context.Context, st *database.Store, c ThemeSongChange, by database.Actor) (ThemeSongSettings, error) {
	var out ThemeSongSettings
	err := st.Write(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC()
		for key, v := range map[string]*bool{themeMoviesKey: c.Movies, themeShowsKey: c.Shows} {
			if v == nil {
				continue
			}
			if err := database.PutSetting(tx, themeGroup, key, strconv.FormatBool(*v), by, now); err != nil {
				return err
			}
		}
		var err error
		out, err = ReadThemeSongSettings(ctx, tx)
		return err
	})
	return out, err
}

// On says whether the setting is on for kind (movie or show).
func (s ThemeSongSettings) On(kind string) bool {
	return kind == "movie" && s.Movies || kind == "show" && s.Shows
}

// ThemeSongs finds and saves theme songs.
type ThemeSongs struct {
	Store  *database.Store
	Queue  *jobs.Queue
	Finder *ThemeFinder
	// KindOn says whether the movies or shows part is on; nil: both are.
	KindOn func(kind string) bool

	mu    sync.Mutex
	locks map[int64]*sync.Mutex
	// beforeQueue runs just before a look is queued; tests use it to end
	// the request at that moment.
	beforeQueue func(context.Context)
}

// Held says the switch for theme songs is off: no route, no work.
func ThemeSongsHeld() bool { return !startup.FeatureOn(startup.ThemeSongs) }

// Errors a title's theme work answers.
var (
	ErrThemeSongsOff = errors.New("Download theme songs is off for this kind of title")
	ErrNoThemeFolder = errors.New("this title has no folder of its own HolyArrs may put a theme song in")
	ErrNoCandidate   = errors.New("no such theme candidate; look for the theme song again")
)

// allowed says theme work for kind may run now: the switch, the setting,
// the part and hands-off mode all agree.
func (s *ThemeSongs) allowed(ctx context.Context, kind string) bool {
	if ThemeSongsHeld() || (kind != "movie" && kind != "show") {
		return false
	}
	db := s.Store.Read()
	set, err := ReadThemeSongSettings(ctx, db)
	if err != nil || !set.On(kind) || parts.HandsOff(ctx, db) {
		return false
	}
	return s.KindOn == nil || s.KindOn(kind)
}

// still carries the check every provider request makes before it goes.
func (s *ThemeSongs) still(ctx context.Context, kind string) context.Context {
	return withStill(ctx, func() bool { return s.allowed(context.WithoutCancel(ctx), kind) })
}

func (s *ThemeSongs) lock(titleID int64) func() {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = map[int64]*sync.Mutex{}
	}
	l := s.locks[titleID]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[titleID] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Register adds the theme song Jobs.
func (s *ThemeSongs) Register(q *jobs.Queue) {
	q.Handle(KindFindThemeSong, s.handleFind)
	q.Handle(KindSaveThemeSong, s.handleSave)
	q.Handle(KindFillThemeSongs, s.handleFill)
}

// themeTitle is what finding and saving a title's theme needs.
type themeTitle struct {
	ID             int64
	Kind           string
	Name, Original string
	Year           int
	TMDB, IMDB     string
	// Root is the Library folder, Dir the title's own folder in it.
	Root, Dir string
}

// Why a title has no folder for a theme, as the title page says it.
const (
	themeNoFolder = "no_folder"
	themeLookOnly = "look_only"
	themeShared   = "shared"
)

// readThemeTitle answers a movie or show with a folder of its own HolyArrs
// may write in, or why it has none. A look-only, stand-in or flat Library
// folder, a folder shared with other titles, a link and a folder outside
// its Library folder are all refused.
func readThemeTitle(ctx context.Context, db *sql.DB, titleID int64) (themeTitle, string, error) {
	var t mediafiles.Title
	if err := database.Get(ctx, db, "titles", titleID, &t); err != nil {
		return themeTitle{}, "", err
	}
	out := themeTitle{ID: t.ID, Kind: t.Kind, Name: t.Name, TMDB: strings.TrimSpace(t.SourceIDs["tmdb"]), IMDB: strings.TrimSpace(t.SourceIDs["imdb"])}
	if t.ProviderName != "" {
		out.Name = t.ProviderName // a person's own name for it is not what the providers know
	}
	if t.OriginalName != nil {
		out.Original = *t.OriginalName
	}
	if t.Year != nil {
		out.Year = *t.Year
	}
	if t.Kind != "movie" && t.Kind != "show" || t.State == "removed" {
		return out, themeNoFolder, nil
	}
	vs, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ? ORDER BY is_main DESC, id", titleID)
	if err != nil {
		return out, "", err
	}
	why := themeNoFolder
	for _, v := range vs {
		var lf mediafiles.LibraryFolder
		if v.FolderName == "" || database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf) != nil || lf.StandIn || lf.Flat {
			continue
		}
		if lf.LookOnly {
			why = themeLookOnly
			continue
		}
		others, err := database.Select[mediafiles.Version](ctx, db, "versions", "library_folder_id = ? AND folder_name = ? AND title_id <> ?", v.LibraryFolderID, v.FolderName, titleID)
		if err != nil {
			return out, "", err
		}
		if v.SharedFolder || len(others) > 0 {
			why = themeShared
			continue
		}
		// A folder name that only cleaning would turn into a real folder
		// (dots, doubled or outer slashes) may name another title's folder.
		name := filepath.FromSlash(v.FolderName)
		if filepath.IsAbs(name) || filepath.Clean(name) != name || name == "." {
			continue
		}
		root := filepath.Clean(lf.Path)
		dir := filepath.Join(root, name)
		if !safeThemeDir(root, dir) {
			continue
		}
		out.Root, out.Dir = root, dir
		return out, "", nil
	}
	return out, why, nil
}

// AfterImport runs after a download was imported. It queues a look for the
// theme of the title the download was for, once per title: only the
// title's first import does. It never blocks or fails the import.
func (s *ThemeSongs) AfterImport(ctx context.Context, downloadID int64) {
	if s == nil || s.Queue == nil || ThemeSongsHeld() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("theme songs after import: %v", r)
		}
	}()
	db := s.Store.Read()
	// Both kinds off (the usual case): not even the download is read.
	if set, err := ReadThemeSongSettings(ctx, db); err != nil || !set.Movies && !set.Shows {
		return
	}
	var d domain.Download
	if database.Get(ctx, db, "downloads", downloadID, &d) != nil {
		return
	}
	done := map[int64]bool{}
	for _, sid := range d.SlotIDs {
		kind, err := mediafiles.SlotKind(ctx, db, sid)
		if err != nil {
			continue
		}
		titleID, err := mediafiles.SlotTitleID(ctx, db, sid)
		if err != nil || done[titleID] {
			continue
		}
		done[titleID] = true
		if !s.allowed(ctx, kind) {
			continue
		}
		claimed, err := claimThemeRow(ctx, s.Store, titleID)
		if err != nil || !claimed {
			continue
		}
		if err := s.queueFind(ctx, titleID, domain.System); err != nil {
			log.Printf("theme songs: queue title %d: %v", titleID, err)
			s.undoQueued(ctx, titleID, themeRow{}, false)
		}
	}
}

func (s *ThemeSongs) queueFind(ctx context.Context, titleID int64, by domain.Actor) error {
	if s.Queue == nil {
		return errors.New("no job queue")
	}
	if s.beforeQueue != nil {
		s.beforeQueue(ctx)
	}
	_, _, err := s.Queue.Enqueue(ctx, KindFindThemeSong, &domain.Subject{Type: "title", ID: titleID}, nil,
		KindFindThemeSong+":"+strconv.FormatInt(titleID, 10), by)
	return err
}

// Find queues a look for one title's theme, for a person's button.
func (s *ThemeSongs) Find(ctx context.Context, titleID int64, by domain.Actor) error {
	t, why, err := readThemeTitle(ctx, s.Store.Read(), titleID)
	if err != nil {
		return err
	}
	if !s.allowed(ctx, t.Kind) {
		return ErrThemeSongsOff
	}
	if why != "" {
		return ErrNoThemeFolder
	}
	before, had, err := s.markQueued(ctx, titleID)
	if err != nil {
		return err
	}
	if err := s.queueFind(ctx, titleID, by); err != nil {
		s.undoQueued(ctx, titleID, before, had)
		return err
	}
	return nil
}

// themeUndoWait bounds putting a row back after a look could not be queued.
const themeUndoWait = 5 * time.Second

// undoQueued puts a row marked queued back as it was (or drops it when
// there was none), for a look that was not queued after all; otherwise the
// title would show a look on its way that never comes and could not be
// asked again. The queue often failed because the request was cancelled,
// so this runs on its own short deadline instead of the request's.
func (s *ThemeSongs) undoQueued(ctx context.Context, titleID int64, before themeRow, had bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), themeUndoWait)
	defer cancel()
	var err error
	if had {
		err = writeThemeRow(ctx, s.Store, titleID, before)
	} else {
		err = dropQueuedTheme(ctx, s.Store, titleID)
	}
	if err != nil {
		log.Printf("theme songs: put back title %d: %v", titleID, err)
	}
}

// markQueued shows a look as on its way, keeping what the row knew. It
// answers the row as it was and whether there was one.
func (s *ThemeSongs) markQueued(ctx context.Context, titleID int64) (themeRow, bool, error) {
	row, had, err := readThemeRow(ctx, s.Store.Read(), titleID)
	if err != nil {
		return row, had, err
	}
	before := row
	row.State = "queued"
	return before, had, writeThemeRow(ctx, s.Store, titleID, row)
}

// Choose queues saving the candidate id a person picked from the title's
// own list; no address comes from the person.
func (s *ThemeSongs) Choose(ctx context.Context, titleID int64, id string, by domain.Actor) error {
	t, why, err := readThemeTitle(ctx, s.Store.Read(), titleID)
	if err != nil {
		return err
	}
	if !s.allowed(ctx, t.Kind) {
		return ErrThemeSongsOff
	}
	if why != "" {
		return ErrNoThemeFolder
	}
	row, _, err := readThemeRow(ctx, s.Store.Read(), titleID)
	if err != nil {
		return err
	}
	if _, ok := findCandidate(row.Candidates, id); !ok {
		return ErrNoCandidate
	}
	if s.Queue == nil {
		return errors.New("no job queue")
	}
	_, _, err = s.Queue.Enqueue(ctx, KindSaveThemeSong, &domain.Subject{Type: "title", ID: titleID}, map[string]any{"candidate": id},
		KindSaveThemeSong+":"+strconv.FormatInt(titleID, 10), by)
	return err
}

func findCandidate(cs []ThemeCandidate, id string) (ThemeCandidate, bool) {
	for _, c := range cs {
		if c.ID == id {
			return c, true
		}
	}
	return ThemeCandidate{}, false
}

// FillMissing queues a look for every title of the turned-on kinds that has
// no theme yet.
func (s *ThemeSongs) FillMissing(ctx context.Context, by domain.Actor) (int64, error) {
	if !s.allowed(ctx, "movie") && !s.allowed(ctx, "show") {
		return 0, ErrThemeSongsOff
	}
	id, _, err := s.Queue.Enqueue(ctx, KindFillThemeSongs, nil, nil, KindFillThemeSongs, by)
	return id, err
}

func (s *ThemeSongs) handleFind(ctx context.Context, r *jobs.Run) error {
	if r.Job.Subject == nil || r.Job.Subject.Type != "title" {
		return errors.New("find_theme_song needs a title")
	}
	state, err := s.find(ctx, r.Job.Subject.ID)
	r.SetResult(map[string]any{"state": state})
	if err != nil {
		// Kept on the title's row; the title page's button is the retry.
		log.Printf("theme songs: title %d: %v", r.Job.Subject.ID, err)
	}
	return nil
}

// find looks for one title's theme and saves it when one is clear. It
// answers the title's state after the look.
func (s *ThemeSongs) find(ctx context.Context, titleID int64) (string, error) {
	unlock := s.lock(titleID)
	defer unlock()
	t, why, err := readThemeTitle(ctx, s.Store.Read(), titleID)
	if errors.Is(err, database.ErrNotFound) {
		return "", nil // removed meanwhile; its row went with it
	}
	if err != nil {
		return "", err
	}
	// Turned off or refused since it was queued: no request, no file.
	if !s.allowed(ctx, t.Kind) || why != "" {
		_ = dropQueuedTheme(ctx, s.Store, titleID)
		return "skipped", nil
	}
	if p := themeIn(t.Dir); p != "" {
		return "present", writeThemeRow(ctx, s.Store, titleID, themeRow{State: "present", Path: p})
	}
	if s.Finder == nil {
		return "failed", writeThemeRow(ctx, s.Store, titleID, themeRow{State: "failed", Note: "no provider"})
	}
	look, lerr := s.Finder.lookup(s.still(ctx, t.Kind), t)
	// Turned off while the providers were asked: nothing more is asked or written.
	if !s.allowed(ctx, t.Kind) {
		_ = dropQueuedTheme(ctx, s.Store, titleID)
		return "skipped", nil
	}
	row := themeRow{Provider: look.Provider, Source: look.Source, Candidates: look.Candidates, Links: look.Links}
	switch {
	case look.Auto != nil:
		return s.saveFound(ctx, t, *look.Auto, look.Audio, row)
	case len(look.Candidates) > 0:
		row.State = "choose"
	case lerr != nil:
		row.State, row.Note = "failed", "The theme song providers did not answer."
	default:
		row.State = "none"
	}
	return row.State, errors.Join(lerr, writeThemeRow(ctx, s.Store, titleID, row))
}

func (s *ThemeSongs) handleSave(ctx context.Context, r *jobs.Run) error {
	if r.Job.Subject == nil || r.Job.Subject.Type != "title" {
		return errors.New("save_theme_song needs a title")
	}
	id, _ := r.Job.Params["candidate"].(string)
	state, err := s.saveChosen(ctx, r.Job.Subject.ID, id)
	r.SetResult(map[string]any{"state": state})
	if err != nil {
		log.Printf("theme songs: title %d: %v", r.Job.Subject.ID, err)
	}
	return nil
}

// saveChosen saves the candidate a person chose.
func (s *ThemeSongs) saveChosen(ctx context.Context, titleID int64, id string) (string, error) {
	unlock := s.lock(titleID)
	defer unlock()
	t, why, err := readThemeTitle(ctx, s.Store.Read(), titleID)
	if err != nil {
		return "", err
	}
	if !s.allowed(ctx, t.Kind) || why != "" {
		return "skipped", nil
	}
	row, _, err := readThemeRow(ctx, s.Store.Read(), titleID)
	if err != nil {
		return "", err
	}
	c, ok := findCandidate(row.Candidates, id)
	if !ok {
		return row.State, ErrNoCandidate
	}
	return s.saveFound(ctx, t, c, nil, row)
}

// saveFound fetches the candidate's audio (unless audio is given), checks
// it and writes it beside the title, keeping the candidates and links on
// the row whatever happens, for a person to review.
func (s *ThemeSongs) saveFound(ctx context.Context, t themeTitle, c ThemeCandidate, audio []byte, row themeRow) (string, error) {
	row.Provider, row.Source = c.Provider, c.Page
	if !s.allowed(ctx, t.Kind) {
		_ = dropQueuedTheme(ctx, s.Store, t.ID)
		return "skipped", nil
	}
	if p := themeIn(t.Dir); p != "" {
		row.State, row.Path, row.Size = "present", p, 0
		return row.State, writeThemeRow(ctx, s.Store, t.ID, row)
	}
	if audio == nil && s.Finder == nil {
		// No provider was wired (a server built without one): nothing to fetch.
		_ = dropQueuedTheme(ctx, s.Store, t.ID)
		return "skipped", nil
	}
	if audio == nil {
		var err error
		if audio, err = s.Finder.audio(s.still(ctx, t.Kind), c); err != nil {
			if !s.allowed(ctx, t.Kind) {
				_ = dropQueuedTheme(ctx, s.Store, t.ID)
				return "skipped", nil
			}
			row.State, row.Note = "failed", "The theme song could not be downloaded."
			if len(row.Candidates) > 0 {
				row.State = "choose"
			}
			return row.State, errors.Join(err, writeThemeRow(ctx, s.Store, t.ID, row))
		}
	}
	return s.write(ctx, t, audio, row)
}

// write publishes checked audio as the title's theme.mp3 and records it.
func (s *ThemeSongs) write(ctx context.Context, t themeTitle, audio []byte, row themeRow) (string, error) {
	unlockFiles := s.Store.LockFiles()
	// Under the files lock a move, rename or delete cannot run: the switch,
	// the setting and the title's folder are read again, since any of them
	// may have changed while the audio came.
	now, why, err := readThemeTitle(ctx, s.Store.Read(), t.ID)
	if err != nil || why != "" || now.Dir != t.Dir || !s.allowed(ctx, t.Kind) {
		unlockFiles()
		_ = dropQueuedTheme(ctx, s.Store, t.ID)
		return "skipped", err
	}
	p, err := publishTheme(t.Root, t.Dir, audio)
	unlockFiles()
	switch {
	case errors.Is(err, errThemePresent):
		row.State, row.Path, row.Size, row.Note = "present", p, 0, ""
		return row.State, writeThemeRow(ctx, s.Store, t.ID, row)
	case err != nil:
		row.State, row.Note = "failed", "The theme song could not be written to the title's folder."
		return row.State, errors.Join(err, writeThemeRow(ctx, s.Store, t.ID, row))
	}
	row.State, row.Path, row.Size, row.Note = "saved", p, int64(len(audio)), ""
	if err := writeThemeRow(ctx, s.Store, t.ID, row); err != nil {
		return row.State, err
	}
	log.Printf("theme songs: saved %s", p)
	return row.State, nil
}

// SaveFile saves a theme song a person gave by hand. It is checked like a
// downloaded one and never replaces a theme.mp3 already there.
func (s *ThemeSongs) SaveFile(ctx context.Context, titleID int64, audio []byte) (string, error) {
	t, why, err := readThemeTitle(ctx, s.Store.Read(), titleID)
	if err != nil {
		return "", err
	}
	if !s.allowed(ctx, t.Kind) {
		return "", ErrThemeSongsOff
	}
	if why != "" {
		return "", ErrNoThemeFolder
	}
	if err := checkMP3(audio); err != nil {
		return "", err
	}
	unlock := s.lock(titleID)
	defer unlock()
	row, _, err := readThemeRow(ctx, s.Store.Read(), titleID)
	if err != nil {
		return "", err
	}
	row.Provider, row.Source = "manual", ""
	if p := themeIn(t.Dir); p != "" {
		row.State, row.Path, row.Size = "present", p, 0
		if err := writeThemeRow(ctx, s.Store, titleID, row); err != nil {
			return "", err
		}
		return row.State, errThemePresent
	}
	state, err := s.write(ctx, t, audio, row)
	switch {
	case err == nil && state == "present":
		err = errThemePresent
	case err == nil && state == "skipped":
		err = ErrThemeSongsOff
	}
	return state, err
}

func (s *ThemeSongs) handleFill(ctx context.Context, r *jobs.Run) error {
	anyOn := func() bool { return s.allowed(ctx, "movie") || s.allowed(ctx, "show") }
	if !anyOn() {
		r.SetResult(map[string]any{"looked": 0})
		return nil
	}
	db := s.Store.Read()
	ts, err := mediafiles.LiveTitleIDs(ctx, db, 0)
	if err != nil {
		return err
	}
	states, err := themeStates(ctx, db)
	if err != nil {
		return err
	}
	var ids []int64
	for _, t := range ts {
		if t.Kind != "movie" && t.Kind != "show" || !s.allowed(ctx, t.Kind) {
			continue
		}
		switch states[t.ID] {
		case "choose":
			continue // waits for a person
		case "saved", "present":
			// Kept only while the file is still there: one deleted since is filled again.
			if tt, why, err := readThemeTitle(ctx, db, t.ID); err != nil || why != "" || themeOnDisk(tt) != "" {
				continue
			}
		}
		ids = append(ids, t.ID)
	}
	counts := map[string]int{}
	looked := 0
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Both kinds turned off meanwhile: the rest is not looked at.
		if !anyOn() {
			break
		}
		looked++
		state, err := s.find(ctx, id)
		if err != nil {
			log.Printf("theme songs: title %d: %v", id, err)
		}
		counts[state]++
		if i%10 == 9 || i == len(ids)-1 {
			_ = r.Progress(ctx, float64(i+1)/float64(len(ids)), fmt.Sprintf("%d of %d titles", i+1, len(ids)))
		}
	}
	r.SetResult(map[string]any{"looked": looked, "saved": counts["saved"], "choose": counts["choose"], "none": counts["none"], "failed": counts["failed"]})
	return nil
}

// themeOnDisk answers the theme file in the title's folder now, "" for
// none; a renamed folder carries its theme along, so the row's path may be old.
func themeOnDisk(t themeTitle) string {
	if t.Dir == "" {
		return ""
	}
	if p := themeIn(t.Dir); p != "" {
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}
