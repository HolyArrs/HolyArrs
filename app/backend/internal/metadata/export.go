package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// The Library can save a title's details and artwork beside its files, so a
// media server reads them from the folder. These reads gather what such a
// file holds in the languages the owner picked for it. They are separate from
// Details, which is shaped for the title page and its reader's language.

// TextLanguages lists the app languages titles have texts in.
func TextLanguages() []string { return append([]string(nil), textLanguages...) }

// ExportPerson is one cast member as a details file lists them.
type ExportPerson struct {
	Name  string
	Role  string
	Thumb string
	Order int
}

// ExportTitle is what a movie's or show's details file holds. Texts and
// Genres are keyed by the asked app language; English is always there.
type ExportTitle struct {
	Kind             string
	TMDBID           string
	IDs              map[string]string
	OriginalTitle    string
	OriginalLanguage string
	Texts            map[string]TitleText
	Genres           map[string][]string
	Premiered        string
	Runtime          int
	Certification    string
	Score            float64
	Votes            int
	Studios          []string
	Countries        []string
	Status           string
	Collection       string
	Cast             []ExportPerson
	Directors        []string
	Writers          []string
	Creators         []string
	// Images lists the posters, backdrops and logos at full size, in the
	// asked languages, English and without text.
	Images CardImages
}

// ExportEpisode is what an episode's details file holds.
type ExportEpisode struct {
	Number    int
	TMDBID    string
	Texts     map[string]TitleText
	Aired     string
	Runtime   int
	Still     string
	Score     float64
	Votes     int
	Directors []string
	Writers   []string
	Guests    []ExportPerson
}

// ExportSeason is one season's episodes and posters.
type ExportSeason struct {
	Number   int
	Names    map[string]string
	Episodes []ExportEpisode
	Posters  []CardImage
}

// Exporter reads what the Library's details files hold.
type Exporter interface {
	ExportTitle(ctx context.Context, kind, tmdbID string, asked []string) (ExportTitle, error)
	ExportSeason(ctx context.Context, tmdbID string, season int, asked []string) (ExportSeason, error)
}

// ExporterFor returns the export surface selected for ctx, when the chosen
// provider has one.
func ExporterFor(ctx context.Context, provider Provider) (Exporter, bool) {
	if sw, ok := provider.(*Switch); ok {
		provider = sw.pick(ctx)
	}
	x, ok := provider.(Exporter)
	return x, ok
}

// exportLanguages are the asked app languages TMDB knows, without English
// (the plain answer is English already) and without repeats.
func exportLanguages(asked []string) []string {
	var out []string
	for _, l := range asked {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" || l == "en" || !IsTextLanguage(l) {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || o == l
		}
		if !dup {
			out = append(out, l)
		}
	}
	return out
}

// imageLanguages is TMDB's include_image_language for the asked languages.
func imageLanguages(asked []string) string {
	codes := []string{}
	for _, l := range exportLanguages(asked) {
		codes = append(codes, TMDBCode(l))
	}
	return strings.Join(append(codes, "en", "null"), ",")
}

type exportCredits struct {
	Cast []struct {
		Name      string `json:"name"`
		Character string `json:"character"`
		Order     int    `json:"order"`
		Profile   string `json:"profile_path"`
	} `json:"cast"`
	GuestStars []struct {
		Name      string `json:"name"`
		Character string `json:"character"`
		Order     int    `json:"order"`
		Profile   string `json:"profile_path"`
	} `json:"guest_stars"`
	Crew []struct {
		Name       string `json:"name"`
		Job        string `json:"job"`
		Department string `json:"department"`
	} `json:"crew"`
}

// crewNames are the crew in a department, or with a job, each once.
func (c exportCredits) crewNames(job, department string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range c.Crew {
		if (job != "" && p.Job == job || department != "" && p.Department == department) && p.Name != "" && !seen[p.Name] {
			seen[p.Name] = true
			out = append(out, p.Name)
		}
	}
	return out
}

// ExportTitle reads a movie or show with its credits, ids, ratings,
// translations and images in one call.
func (t *TMDB) ExportTitle(ctx context.Context, kind, tmdbID string, asked []string) (ExportTitle, error) {
	n, err := strconv.ParseInt(tmdbID, 10, 64)
	if err != nil || n <= 0 || (kind != "movie" && kind != "show") {
		return ExportTitle{}, ErrNotFound
	}
	appendTo := "credits,external_ids,release_dates,translations,images"
	if kind == "show" {
		appendTo = "credits,external_ids,content_ratings,translations,images"
	}
	b, err := t.get(ctx, "/"+tvPath(kind)+"/"+strconv.FormatInt(n, 10), url.Values{"append_to_response": {appendTo}, "include_image_language": {imageLanguages(asked)}})
	if err != nil {
		return ExportTitle{}, err
	}
	var raw struct {
		Title         string  `json:"title"`
		Name          string  `json:"name"`
		OriginalTitle string  `json:"original_title"`
		OriginalName  string  `json:"original_name"`
		Language      string  `json:"original_language"`
		Overview      string  `json:"overview"`
		Tagline       string  `json:"tagline"`
		ReleaseDate   string  `json:"release_date"`
		FirstAirDate  string  `json:"first_air_date"`
		Runtime       int     `json:"runtime"`
		EpisodeTimes  []int   `json:"episode_run_time"`
		VoteAverage   float64 `json:"vote_average"`
		VoteCount     int     `json:"vote_count"`
		Status        string  `json:"status"`
		IMDbID        string  `json:"imdb_id"`
		Genres        []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
		Companies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		Countries []struct {
			Name string `json:"name"`
		} `json:"production_countries"`
		Collection *struct {
			Name string `json:"name"`
		} `json:"belongs_to_collection"`
		CreatedBy []struct {
			Name string `json:"name"`
		} `json:"created_by"`
		Credits     exportCredits `json:"credits"`
		ExternalIDs struct {
			IMDbID string `json:"imdb_id"`
			TVDBID int64  `json:"tvdb_id"`
		} `json:"external_ids"`
		ReleaseDates struct {
			Results []tmdbReleaseCountry `json:"results"`
		} `json:"release_dates"`
		ContentRatings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
		Translations struct {
			Translations []struct {
				Lang    string `json:"iso_639_1"`
				Country string `json:"iso_3166_1"`
				Data    struct {
					Title    string `json:"title"`
					Name     string `json:"name"`
					Overview string `json:"overview"`
					Tagline  string `json:"tagline"`
				} `json:"data"`
			} `json:"translations"`
		} `json:"translations"`
		Images CardImages `json:"images"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return ExportTitle{}, fmt.Errorf("TMDB: odd answer: %w", err)
	}
	out := ExportTitle{Kind: kind, TMDBID: strconv.FormatInt(n, 10), IDs: map[string]string{"tmdb": strconv.FormatInt(n, 10)},
		OriginalLanguage: raw.Language, Texts: map[string]TitleText{}, Genres: map[string][]string{},
		Score: raw.VoteAverage, Votes: raw.VoteCount, Status: raw.Status, Runtime: raw.Runtime, Premiered: raw.ReleaseDate,
		Directors: raw.Credits.crewNames("Director", ""), Writers: raw.Credits.crewNames("", "Writing")}
	name := raw.Title
	out.OriginalTitle = raw.OriginalTitle
	if kind == "show" {
		name, out.OriginalTitle, out.Premiered = raw.Name, raw.OriginalName, raw.FirstAirDate
		if len(raw.EpisodeTimes) > 0 {
			out.Runtime = raw.EpisodeTimes[0]
		}
		for _, c := range raw.ContentRatings.Results {
			if c.Country == "US" {
				out.Certification = strings.TrimSpace(c.Rating)
			}
		}
		for _, c := range raw.CreatedBy {
			out.Creators = append(out.Creators, c.Name)
		}
		for _, nw := range raw.Networks {
			out.Studios = append(out.Studios, nw.Name)
		}
	} else {
		out.Certification = usCertification(raw.ReleaseDates.Results)
		for _, c := range raw.Companies {
			out.Studios = append(out.Studios, c.Name)
		}
		if raw.Collection != nil {
			out.Collection = raw.Collection.Name
		}
	}
	for _, c := range raw.Countries {
		out.Countries = append(out.Countries, c.Name)
	}
	if v := firstNonEmpty(raw.IMDbID, raw.ExternalIDs.IMDbID); v != "" {
		out.IDs["imdb"] = v
	}
	if raw.ExternalIDs.TVDBID > 0 {
		out.IDs["tvdb"] = strconv.FormatInt(raw.ExternalIDs.TVDBID, 10)
	}
	for _, c := range raw.Credits.Cast {
		p := ExportPerson{Name: c.Name, Role: c.Character, Order: c.Order}
		if c.Profile != "" {
			p.Thumb = t.images() + "/original" + c.Profile
		}
		out.Cast = append(out.Cast, p)
	}
	out.Texts["en"] = TitleText{Name: strings.TrimSpace(name), Overview: strings.TrimSpace(raw.Overview), Tagline: strings.TrimSpace(raw.Tagline)}
	var ids []int64
	for _, g := range raw.Genres {
		ids = append(ids, g.ID)
		out.Genres["en"] = append(out.Genres["en"], g.Name)
	}
	for _, l := range exportLanguages(asked) {
		pick, score := TitleText{}, 0
		for _, tr := range raw.Translations.Translations {
			lang, country := tr.Lang, tr.Country
			if s := LangScore(l, &lang, &country); s > score {
				pick = TitleText{Name: strings.TrimSpace(tr.Data.Title + tr.Data.Name), Overview: strings.TrimSpace(tr.Data.Overview), Tagline: strings.TrimSpace(tr.Data.Tagline)}
				score = s
			}
		}
		out.Texts[l] = pick
		if names, err := t.genreNamesIn(ctx, kind, l); err == nil {
			for _, id := range ids {
				if g := names[id]; g != "" {
					out.Genres[l] = append(out.Genres[l], g)
				}
			}
		}
	}
	out.Images = t.fullSize(raw.Images)
	return out, nil
}

// usCertification is the US theatrical rating, else any US rating.
func usCertification(results []tmdbReleaseCountry) string {
	for _, c := range results {
		if c.Country != "US" {
			continue
		}
		pick := ""
		for _, d := range c.Dates {
			if v := strings.TrimSpace(d.Certification); v != "" && (pick == "" || d.Type == 3) {
				pick = v
			}
		}
		return pick
	}
	return ""
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// genreNamesIn maps TMDB genre ids to their names in an app language.
func (t *TMDB) genreNamesIn(ctx context.Context, kind, lang string) (map[int64]string, error) {
	b, err := t.get(ctx, "/genre/"+tvPath(kind)+"/list", url.Values{"language": {TMDBLanguage(lang)}})
	if err != nil {
		return nil, err
	}
	var res struct {
		Genres []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"genres"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, fmt.Errorf("TMDB: odd answer: %w", err)
	}
	out := map[int64]string{}
	for _, g := range res.Genres {
		out[g.ID] = strings.TrimSpace(g.Name)
	}
	return out, nil
}

// fullSize gives the image paths their full-size address.
func (t *TMDB) fullSize(im CardImages) CardImages {
	for _, list := range [][]CardImage{im.Posters, im.Backdrops, im.Logos} {
		for i := range list {
			list[i].Path = t.images() + "/original" + list[i].Path
		}
	}
	return im
}

type exportSeasonAnswer struct {
	Name     string `json:"name"`
	Episodes []struct {
		ID       int64   `json:"id"`
		Number   int     `json:"episode_number"`
		Name     string  `json:"name"`
		Overview string  `json:"overview"`
		AirDate  string  `json:"air_date"`
		Runtime  int     `json:"runtime"`
		Still    string  `json:"still_path"`
		Vote     float64 `json:"vote_average"`
		Votes    int     `json:"vote_count"`
		exportCredits
	} `json:"episodes"`
	Images struct {
		Posters []CardImage `json:"posters"`
	} `json:"images"`
}

// ExportSeason reads one season's episodes, their texts in each asked
// language (one call each) and the season's posters.
func (t *TMDB) ExportSeason(ctx context.Context, tmdbID string, season int, asked []string) (ExportSeason, error) {
	n, err := strconv.ParseInt(tmdbID, 10, 64)
	if err != nil || n <= 0 || season < 0 || season > 999 {
		return ExportSeason{}, ErrNotFound
	}
	path := "/tv/" + strconv.FormatInt(n, 10) + "/season/" + strconv.Itoa(season)
	b, err := t.get(ctx, path, url.Values{"append_to_response": {"images"}, "include_image_language": {imageLanguages(asked)}})
	if err != nil {
		return ExportSeason{}, err
	}
	var base exportSeasonAnswer
	if err := json.Unmarshal(b, &base); err != nil {
		return ExportSeason{}, fmt.Errorf("TMDB: odd answer: %w", err)
	}
	out := ExportSeason{Number: season, Names: map[string]string{"en": strings.TrimSpace(base.Name)}, Posters: base.Images.Posters}
	for i := range out.Posters {
		out.Posters[i].Path = t.images() + "/original" + out.Posters[i].Path
	}
	byNumber := map[int]int{}
	for _, e := range base.Episodes {
		ep := ExportEpisode{Number: e.Number, Aired: e.AirDate, Runtime: e.Runtime, Score: e.Vote, Votes: e.Votes,
			Texts:     map[string]TitleText{"en": {Name: strings.TrimSpace(e.Name), Overview: strings.TrimSpace(e.Overview)}},
			Directors: e.crewNames("Director", ""), Writers: e.crewNames("", "Writing")}
		if e.ID > 0 {
			ep.TMDBID = strconv.FormatInt(e.ID, 10)
		}
		if e.Still != "" {
			ep.Still = t.images() + "/original" + e.Still
		}
		for _, g := range e.GuestStars {
			p := ExportPerson{Name: g.Name, Role: g.Character, Order: g.Order}
			if g.Profile != "" {
				p.Thumb = t.images() + "/original" + g.Profile
			}
			ep.Guests = append(ep.Guests, p)
		}
		byNumber[e.Number] = len(out.Episodes)
		out.Episodes = append(out.Episodes, ep)
	}
	for _, l := range exportLanguages(asked) {
		b, err := t.get(ctx, path, url.Values{"language": {TMDBLanguage(l)}})
		if err != nil {
			return ExportSeason{}, err
		}
		var tr exportSeasonAnswer
		if err := json.Unmarshal(b, &tr); err != nil {
			return ExportSeason{}, fmt.Errorf("TMDB: odd answer: %w", err)
		}
		out.Names[l] = strings.TrimSpace(tr.Name)
		for _, e := range tr.Episodes {
			if i, ok := byNumber[e.Number]; ok {
				out.Episodes[i].Texts[l] = TitleText{Name: strings.TrimSpace(e.Name), Overview: strings.TrimSpace(e.Overview)}
			}
		}
	}
	return out, nil
}
