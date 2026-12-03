package shows

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// germanText is a provider with German texts for one show.
type germanText struct {
	metadata.Static
	failSeason int
}

func (g germanText) SeasonText(_ context.Context, id string, season int, lang string) (map[int]metadata.TitleText, error) {
	if id != "100" || lang != "de" {
		return nil, nil
	}
	if season == g.failSeason {
		return nil, errors.New("TMDB down")
	}
	return map[int]metadata.TitleText{1: {Name: "Folge eins"}, 2: {Name: "Folge zwei"}}, nil
}

func (germanText) KeptText(_ context.Context, kind, id, lang string) (metadata.TitleText, bool) {
	if id == "100" && lang == "de" {
		return metadata.TitleText{Name: "Die Serie"}, true
	}
	return metadata.TitleText{}, id == "100"
}

func TestLocalizeEpisodes(t *testing.T) {
	s1, e2 := 1, 2
	view := func() []EpisodeView {
		return []EpisodeView{{Season: 1, Episode: 1, Name: "One"}, {Season: 1, Episode: 2, Name: "Two"}, {Season: 3, Episode: 9, Name: "Nine"}}
	}
	for _, c := range []struct {
		name, lang, tmdb string
		fail             int
		mod              func([]EpisodeView)
		want             []string
	}{
		{"english keeps", "en", "100", -1, nil, []string{"One", "Two", "Nine"}},
		{"german overlays what TMDB has", "de", "100", -1, nil, []string{"Folge eins", "Folge zwei", "Nine"}},
		{"failed season keeps English", "de", "100", 1, nil, []string{"One", "Two", "Nine"}},
		{"other show keeps", "de", "5", -1, nil, []string{"One", "Two", "Nine"}},
		{"chosen order maps by TMDB numbers", "de", "100", -1, func(v []EpisodeView) {
			v[2].Season, v[2].Episode, v[2].TMDBSeason, v[2].TMDBEpisode = 1, 1, &s1, &e2
		}, []string{"Folge eins", "Folge zwei", "Folge zwei"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("X-HolyArrs-Language", c.lang)
			v := view()
			if c.mod != nil {
				c.mod(v)
			}
			localizeEpisodes(context.Background(), &germanText{failSeason: c.fail}, r, c.tmdb, v)
			for i, w := range c.want {
				if v[i].Name != w {
					t.Fatalf("%d: %q want %q", i, v[i].Name, w)
				}
			}
		})
	}
}

func TestLocalizeTitles(t *testing.T) {
	p := &EventPage{titles: map[int64]pageTitle{
		1: {name: "The Series", kind: "show", tmdb: "100", source: "tmdb"},
		2: {name: "Other", kind: "show", tmdb: "5", source: "tmdb"},
		3: {name: "Untrusted", kind: "show", tmdb: "100", source: "tvdb"},
	}}
	p.localizeTitles(context.Background(), &germanText{}, "en")
	if p.titles[1].name != "The Series" {
		t.Fatal("english changed")
	}
	p.localizeTitles(context.Background(), &germanText{}, "de")
	if p.titles[1].name != "Die Serie" || p.titles[2].name != "Other" || p.titles[3].name != "Untrusted" {
		t.Fatalf("%+v", p.titles)
	}
	p.localizeTitles(context.Background(), nil, "de")
}
