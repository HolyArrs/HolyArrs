package sources

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// doubt is why a Release may be another show's, and the rule that says so;
// empty when nothing does.
type doubt struct{ rule, why string }

// idsAre says the TVDB or IMDb id a Source gives for a Release is among ids.
func idsAre(ids map[string]string, it Item) bool {
	return it.TVDB > 0 && it.TVDB == tvdbOf(ids) || it.IMDb != "" && it.IMDb == imdbOf(ids)
}

// idIsOther says that id is the show other's while t has one of the same kind.
func idIsOther(t, other map[string]string, it Item) bool {
	return it.TVDB > 0 && it.TVDB == tvdbOf(other) && tvdbOf(t) > 0 || it.IMDb != "" && it.IMDb == imdbOf(other) && imdbOf(t) != ""
}

func tvdbOf(ids map[string]string) int {
	n, _ := strconv.Atoi(ids["tvdb"])
	return n
}

func imdbOf(ids map[string]string) string {
	return strings.TrimLeft(strings.TrimPrefix(ids["imdb"], "tt"), "0")
}

// namesakes finds out whether a Release matched to the show t could as well
// be another show of the Library that goes by the same name (#3078): a search
// and a held Release are set against one show only, so its name alone looks
// sure. What settles it, in this order: the year, the day it was posted, the
// name of the episode, the Source's id, and which show the name is the main
// one of. The other shows, and episode names, are read once, when the first
// Release needs them.
func (s *Searcher) namesakes(ctx context.Context, t mediafiles.TitleRef) func(f found, p releasename.Result, sameID bool) doubt {
	var shows []mediafiles.TitleRef
	read := false
	called := map[string][]mediafiles.TitleRef{} // by the name as read; a search returns few different ones
	// calledAs is the other shows ok takes, worked out once for each key.
	calledAs := func(key string, ok func(mediafiles.TitleRef) bool) []mediafiles.TitleRef {
		same, had := called[key]
		if !had {
			for _, o := range shows {
				if ok(o) {
					same = append(same, o)
				}
			}
			called[key] = same
		}
		return same
	}
	fits := func(p releasename.Result, o mediafiles.TitleRef) bool {
		return mediafiles.MatchTitle(p, []mediafiles.TitleRef{o}).Title != nil
	}
	key := func(p releasename.Result) string {
		return fmt.Sprint(p.Title.Value, "\n", p.KanaTitle, "\n", p.Year.Value, "\n")
	}
	names := map[int64][]mediafiles.EpisodeRef{}
	episodeNamed := func(p releasename.Result, id int64) (mediafiles.NamedEpisode, bool) {
		if _, ok := mediafiles.EpisodeNamed(p, nil); !ok {
			return mediafiles.NamedEpisode{}, false
		}
		eps, ok := names[id]
		if !ok {
			items, err := mediafiles.EpisodesOfTitle(ctx, s.Store.Read(), id)
			if err != nil {
				return mediafiles.NamedEpisode{}, false
			}
			for _, it := range items {
				eps = append(eps, mediafiles.RefOf(it))
			}
			names[id] = eps
		}
		return mediafiles.EpisodeNamed(p, eps)
	}
	return func(f found, p releasename.Result, sameID bool) doubt {
		if f.otherID != "" {
			return doubt{sourceIDRule, f.otherID}
		}
		name, posted := f.item.Title, f.item.Published
		mine := []mediafiles.TitleRef{t}
		byName := mediafiles.MatchRelease(p, mine).Title != nil
		if !byName && !sameID || byName && p.Year.Value > 0 && t.Year > 0 {
			return doubt{} // no match, or the year has been checked already
		}
		if !read {
			read = true
			for _, o := range s.otherTitleRefs(ctx, t.ID) {
				if o.Kind == "show" {
					shows = append(shows, o)
				}
			}
			if t.HasSeasonNames() {
				mediafiles.AddSeasonNames(ctx, s.Store.Read(), shows)
			}
		}
		if !byName {
			// Only the id says it is this show's, and ids are sometimes wrong:
			// not against a name that is another show's own.
			main := func(o mediafiles.TitleRef) mediafiles.TitleRef {
				return mediafiles.TitleRef{ID: o.ID, Name: o.Name, Year: o.Year, Kind: "show"}
			}
			for _, o := range calledAs(key(p)+"id", func(o mediafiles.TitleRef) bool { return fits(p, main(o)) }) {
				if mediafiles.MatchRelease(p, []mediafiles.TitleRef{main(o)}).Title != nil {
					return doubt{"namesake", fmt.Sprintf("the Source's id for it is this show's, but its name is that of %s", showLabel(o))}
				}
			}
			return doubt{}
		}
		plain := p
		if p.Show != nil && t.HasSeasonNames() {
			plain = releasename.Parse(name, releasename.Hints{Show: true})
			if plain.Show == nil { // "Show.Rising.01" and "Show.Rising" give no show by themselves
				title := strings.TrimRight(plain.Title.Value, " -0123456789")
				plain = p
				plain.Title.Value = cmp.Or(title, p.Title.Value)
			}
		}
		if mediafiles.MatchTitle(plain, mine).Title == nil {
			if sameID {
				return doubt{}
			}
			// "Show Rising 05" was read by this show's own season name: another
			// show of the name counts when it has such a season too, or when
			// the name as it stands is its own ("Show Rising S01E05").
			n := 1
			for _, o := range calledAs(key(p)+key(plain)+"season", func(o mediafiles.TitleRef) bool { return fits(p, o) || fits(plain, o) }) {
				lib := []mediafiles.TitleRef{o}
				if mediafiles.CouldBeShow(p, t, o, posted) && mediafiles.MatchTitle(mediafiles.ParseForLibrary(name, releasename.Hints{Show: true}, lib), lib).Title != nil ||
					mediafiles.CouldBeShow(plain, t, o, posted) {
					n++
				}
			}
			return manyShows(n, p.Title.Value)
		}
		p = plain
		n := 1
		for _, o := range calledAs(key(p), func(o mediafiles.TitleRef) bool { return fits(p, o) }) {
			if mediafiles.MatchRelease(p, []mediafiles.TitleRef{o}).Title == nil || postedBefore(posted, o) {
				continue
			}
			if theirs, ok := episodeNamed(p, o.ID); ok {
				ours, _ := episodeNamed(p, t.ID)
				if theirs.Fits && !ours.Maybe {
					return doubt{"namesake", fmt.Sprintf("its episode name is that of %s of %s, and no episode of this show has it", theirs.Episode.Label(), showLabel(o))}
				}
				// An episode moved to its name's number is this show's only when
				// the other show is known to have another one there.
				if ours.Fits && !theirs.Maybe && (!ours.Moved || theirs.Known && !idIsOther(t.SourceIDs, o.SourceIDs, f.item)) {
					continue
				}
			}
			switch {
			case sameID:
			case idIsOther(t.SourceIDs, o.SourceIDs, f.item):
				return doubt{sourceIDRule, "the Source's id for it is that of " + showLabel(o)}
			case mediafiles.CouldBeShow(p, t, o, posted):
				n++
			}
		}
		return manyShows(n, p.Title.Value)
	}
}

func postedBefore(posted time.Time, o mediafiles.TitleRef) bool {
	return o.Year > 0 && !posted.IsZero() && posted.Year() < o.Year
}

func showLabel(t mediafiles.TitleRef) string {
	if t.Year == 0 {
		return t.Name
	}
	return fmt.Sprintf("%s (%d)", t.Name, t.Year)
}

func manyShows(n int, name string) doubt {
	if n == 1 {
		return doubt{}
	}
	return doubt{"namesake", fmt.Sprintf("%d shows are called %q and the name gives no year that tells them apart", n, name)}
}
