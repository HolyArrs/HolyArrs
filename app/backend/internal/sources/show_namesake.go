package sources

import (
	"context"
	"fmt"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// namesakes finds out whether a Release matched to the show t could as well
// be another show of the Library that goes by the same name (#3078): a search
// and a held Release are set against one show only, so its name alone looks
// sure. The answer is why it is not, "" when no other show has the name. The
// other shows are read once, when the first Release asks.
func (s *Searcher) namesakes(ctx context.Context, t mediafiles.TitleRef) func(name string, p releasename.Result, posted time.Time) string {
	var shows []mediafiles.TitleRef
	read := false
	called := map[string][]mediafiles.TitleRef{} // by the name as read; a search returns few different ones
	return func(name string, p releasename.Result, posted time.Time) string {
		if p.Year.Value > 0 && t.Year > 0 {
			return "" // the year has been checked already
		}
		plain := p
		if p.Show != nil && p.Show.SeasonByName {
			plain = releasename.Parse(name, releasename.Hints{Show: true})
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
		if mediafiles.MatchTitle(plain, []mediafiles.TitleRef{t}).Title == nil {
			// "Show Rising 05" was read by this show's own season name: another
			// show of the name counts when it has such a season too, or when
			// the name as it stands is its own ("Show Rising S01E05").
			n := 1
			for _, o := range shows {
				lib := []mediafiles.TitleRef{o}
				if mediafiles.CouldBeShow(p, t, o, posted) && mediafiles.MatchTitle(mediafiles.ParseForLibrary(name, releasename.Hints{Show: true}, lib), lib).Title != nil ||
					mediafiles.CouldBeShow(plain, t, o, posted) {
					n++
				}
			}
			return manyShows(n, p.Title.Value)
		}
		p = plain
		key := p.Title.Value + "\n" + p.KanaTitle
		same, ok := called[key]
		if !ok {
			for _, o := range shows {
				if mediafiles.CouldBeShow(p, t, o, time.Time{}) {
					same = append(same, o)
				}
			}
			called[key] = same
		}
		n := 1
		for _, o := range same {
			if mediafiles.CouldBeShow(p, t, o, posted) {
				n++
			}
		}
		return manyShows(n, p.Title.Value)
	}
}

func manyShows(n int, name string) string {
	if n == 1 {
		return ""
	}
	return fmt.Sprintf("%d shows are called %q and the name gives no year that tells them apart", n, name)
}
