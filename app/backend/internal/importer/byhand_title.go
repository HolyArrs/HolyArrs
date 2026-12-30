package importer

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ErrByHandTitle is returned when a scan is asked for a title, season or
// episode the Library does not have.
var ErrByHandTitle = errors.New("give a movie or show in the Library, and for a show a season it has, or a season and an episode it has")

const noteExtra = "an extra, not the full video"

// extraFolders are folder names that hold a title's bonus videos.
var extraFolders = map[string]bool{"extra": true, "extras": true, "bonus": true, "special features": true, "featurette": true, "featurettes": true,
	"behind the scenes": true, "deleted scenes": true, "interviews": true, "shorts": true, "trailers": true}

// ByHandTitle is the title a scan was started from: a movie, a show, or one
// season or episode of it.
type ByHandTitle struct {
	TitleID int64
	Season  *int
	Episode *int
}

// ScanByHand lists the importable files under root.
func (im *Importer) ScanByHand(ctx context.Context, root string) (ByHandScan, error) {
	return im.scanByHand(ctx, root, nil, nil)
}

// ScanForTitle lists the videos under root, each matched to that one title and
// never to another. A movie takes them whatever their names say. For a show
// only the season and episode are read from the name, and one outside the
// asked season or episode is listed with no episode.
func (im *Importer) ScanForTitle(ctx context.Context, root string, of ByHandTitle) (ByHandScan, error) {
	g, err := im.titleGuesser(ctx, of)
	if err != nil {
		return ByHandScan{Path: root, Files: []ByHandFile{}}, err
	}
	out, err := im.scanByHand(ctx, root, nil, g)
	if err != nil {
		return out, err
	}
	g.takeLone(out.Files)
	return out, nil
}

// titleGuesser matches files to one title.
type titleGuesser struct {
	of     ByHandTitle
	bt     *byHandTitle
	ref    mediafiles.TitleRef
	order  string
	differ bool
	// unread are the files whose names gave no episode at all.
	unread map[string]bool
}

func (im *Importer) titleGuesser(ctx context.Context, of ByHandTitle) (*titleGuesser, error) {
	db := im.Store.Read()
	bt, err := im.byHandTitle(ctx, db, map[int64]*byHandTitle{}, of.TitleID)
	if errors.Is(err, database.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return nil, ErrByHandTitle
	}
	if err != nil {
		return nil, err
	}
	g := &titleGuesser{of: of, bt: bt, order: mediafiles.OrderAired, unread: map[string]bool{}}
	show := bt.t.Kind == "show"
	if bt.t.State == "removed" || !show && bt.t.Kind != "movie" || of.Season == nil && of.Episode != nil || !show && of.Season != nil {
		return nil, ErrByHandTitle
	}
	if of.Season != nil && !slices.ContainsFunc(bt.refs, g.holds) {
		return nil, ErrByHandTitle
	}
	refs := []mediafiles.TitleRef{{ID: bt.t.ID, Name: bt.t.Name, Aliases: OtherNames(bt.t), Kind: bt.t.Kind}}
	if bt.t.Year != nil {
		refs[0].Year = *bt.t.Year
	}
	mediafiles.AddSeasonNames(ctx, db, refs)
	g.ref = refs[0]
	if bt.t.EpisodeOrder != nil && *bt.t.EpisodeOrder != "" {
		g.order = *bt.t.EpisodeOrder
	}
	g.differ = show && mediafiles.SeasonsDiffer(ctx, db, bt.t.ID) != 0
	return g, nil
}

// holds reports whether an episode is in the season or episode asked for.
func (g *titleGuesser) holds(e mediafiles.EpisodeRef) bool {
	return (g.of.Season == nil || e.Season == *g.of.Season) && (g.of.Episode == nil || e.Episode == *g.of.Episode)
}

func (g *titleGuesser) guess(f *ByHandFile) {
	noteByHand(f, readByHand(f), g.bt.names)
	f.Guess.TitleID, f.Guess.TitleName, f.Guess.TitleKind, f.Guess.Year = g.bt.t.ID, g.bt.t.Name, g.bt.t.Kind, g.ref.Year
	f.Guess.VersionID = g.bt.main
	if g.bt.t.Kind == "movie" {
		g.noteExtra(f, true)
		noteSplit(f, g.bt)
		f.Guess.Confidence = 1
		g.fill(f, g.bt.movie.ID)
		return
	}
	if g.differ {
		// The numbers in a name may mean another episode here, as in guessByHand.
		g.noteExtra(f, true)
		return
	}
	p := mediafiles.ParseForShow(filepath.Base(f.Path), releasename.Hints{Size: f.Size, Show: true}, g.ref, nil, g.order, g.bt.refs, mediafiles.NumberingUnsure)
	found, _, why := mediafiles.MatchRun(p, g.order, g.bt.refs)
	g.noteExtra(f, len(found) == 0)
	if len(found) == 0 {
		f.Guess.Detail = why
		g.unread[f.Path] = p.Show == nil || len(p.Show.Episodes)+len(p.Show.Absolute)+len(p.Show.Seasons) == 0 && p.Show.AirDate == ""
		return
	}
	if i := slices.IndexFunc(found, g.holds); i >= 0 {
		f.Guess.Confidence = confidence(p.Show.Conf)
		g.episode(f, found[i])
	}
}

// takeLone gives the asked episode the one video found, when its name holds no
// episode number: whoever picked it for that episode knows what it is.
func (g *titleGuesser) takeLone(files []ByHandFile) {
	if g.of.Episode == nil {
		return
	}
	lone := -1
	for i, f := range files {
		if f.Note != "" {
			continue
		}
		if lone >= 0 {
			return
		}
		lone = i
	}
	if lone < 0 || !g.unread[files[lone].Path] {
		return
	}
	files[lone].Guess.Confidence, files[lone].Guess.Detail = MinConfidence, ""
	g.episode(&files[lone], g.bt.refs[slices.IndexFunc(g.bt.refs, g.holds)])
}

func (g *titleGuesser) episode(f *ByHandFile, e mediafiles.EpisodeRef) {
	f.Guess.Season, f.Guess.Episode = &e.Season, &e.Episode
	g.fill(f, e.ItemID)
}

func (g *titleGuesser) fill(f *ByHandFile, item int64) {
	if s, ok := g.bt.slots[item]; ok && item != 0 {
		f.Guess.SlotID, f.Guess.HasFile = s.ID, s.FileID != nil
	}
}

// noteExtra marks a bonus video, by the folders under the scanned one and,
// with byName, by the file's own name. A word of the title's name ("The
// Interview") marks nothing.
func (g *titleGuesser) noteExtra(f *ByHandFile, byName bool) {
	if f.Note != "" {
		return
	}
	parts := strings.Split(f.Name, "/")
	extra := byName && extraName(f.Path) && !extraName(g.bt.t.Name)
	for _, dir := range parts[:len(parts)-1] {
		extra = extra || extraFolders[strings.ToLower(strings.NewReplacer(".", " ", "_", " ").Replace(dir))]
	}
	if extra {
		f.Note = noteExtra
	}
}

// readByHand reads a file's name, or its folder's, and the quality in it.
func readByHand(f *ByHandFile) releasename.Result {
	p := releasename.Parse(filepath.Base(f.Path), releasename.Hints{Size: f.Size})
	if p.Title.Value == "" {
		p = releasename.Parse(filepath.Base(filepath.Dir(f.Path)), releasename.Hints{Size: f.Size})
	}
	f.Quality = mediafiles.StepFor(p)
	return p
}

// noteByHand notes a sample or a file the Library has. names are those of the
// title the file is matched to.
func noteByHand(f *ByHandFile, p releasename.Result, names []string) {
	if isSample(f.Path, p, names...) {
		f.Note = "a sample, not the full video"
	}
	if f.InLibrary {
		f.Note = "already a file in the Library"
	}
}
