package library

import (
	"bytes"
	"encoding/xml"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Full details files follow the Kodi layout, which Jellyfin, Emby and
// Kodi read: movie.nfo, tvshow.nfo, and one file per episode named after
// its video. The text fields come in the chosen language, each one on its
// own falling back to the fallback language; ids, dates, numbers, ratings
// and credits are the same in every language. Details the Library already
// holds are used first, and the details source fills in the rest.

// localNFOMark starts every full details file HolyArrs saves. It differs
// from the ID files' mark, so the ID files never take one for their own.
// Whether HolyArrs may write over a file is decided by its fingerprint,
// never by this line.
const localNFOMark = "Saved by HolyArrs with the title's details. HolyArrs refreshes it only while it is unchanged."

// nfoMaxCast caps the cast a details file lists.
const nfoMaxCast = 30

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoRating struct {
	Name    string `xml:"name,attr"`
	Max     int    `xml:"max,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:"value"`
	Votes   int    `xml:"votes,omitempty"`
}

type nfoRatings struct {
	Rating []nfoRating `xml:"rating"`
}

type nfoActor struct {
	Name  string `xml:"name"`
	Role  string `xml:"role,omitempty"`
	Order int    `xml:"order"`
	Thumb string `xml:"thumb,omitempty"`
}

type nfoSet struct {
	Name string `xml:"name"`
}

type nfoNamedSeason struct {
	Number int    `xml:"number,attr"`
	Name   string `xml:",chardata"`
}

type nfoMovie struct {
	XMLName       xml.Name      `xml:"movie"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	Ratings       *nfoRatings   `xml:"ratings,omitempty"`
	Plot          string        `xml:"plot"`
	Tagline       string        `xml:"tagline,omitempty"`
	Runtime       int           `xml:"runtime,omitempty"`
	MPAA          string        `xml:"mpaa,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid"`
	Genres        []string      `xml:"genre"`
	Countries     []string      `xml:"country"`
	Set           *nfoSet       `xml:"set,omitempty"`
	Credits       []string      `xml:"credits"`
	Directors     []string      `xml:"director"`
	Premiered     string        `xml:"premiered,omitempty"`
	Year          int           `xml:"year,omitempty"`
	Studios       []string      `xml:"studio"`
	Actors        []nfoActor    `xml:"actor"`
}

type nfoShow struct {
	XMLName       xml.Name         `xml:"tvshow"`
	Title         string           `xml:"title"`
	OriginalTitle string           `xml:"originaltitle,omitempty"`
	ShowTitle     string           `xml:"showtitle"`
	Ratings       *nfoRatings      `xml:"ratings,omitempty"`
	Plot          string           `xml:"plot"`
	Tagline       string           `xml:"tagline,omitempty"`
	Runtime       int              `xml:"runtime,omitempty"`
	MPAA          string           `xml:"mpaa,omitempty"`
	UniqueIDs     []nfoUniqueID    `xml:"uniqueid"`
	Genres        []string         `xml:"genre"`
	Premiered     string           `xml:"premiered,omitempty"`
	Year          int              `xml:"year,omitempty"`
	Status        string           `xml:"status,omitempty"`
	Studios       []string         `xml:"studio"`
	Credits       []string         `xml:"credits"`
	Actors        []nfoActor       `xml:"actor"`
	NamedSeasons  []nfoNamedSeason `xml:"namedseason"`
}

type nfoEpisode struct {
	XMLName       xml.Name      `xml:"episodedetails"`
	Title         string        `xml:"title"`
	OriginalTitle string        `xml:"originaltitle,omitempty"`
	ShowTitle     string        `xml:"showtitle"`
	Season        int           `xml:"season"`
	Episode       int           `xml:"episode"`
	Ratings       *nfoRatings   `xml:"ratings,omitempty"`
	Plot          string        `xml:"plot"`
	Runtime       int           `xml:"runtime,omitempty"`
	UniqueIDs     []nfoUniqueID `xml:"uniqueid"`
	Credits       []string      `xml:"credits"`
	Directors     []string      `xml:"director"`
	Aired         string        `xml:"aired,omitempty"`
	Actors        []nfoActor    `xml:"actor"`
}

// nfoLanguages reads text in the chosen languages: a field takes the first
// language that has it. English is read from the Library's own record
// first, then from the details source.
type nfoLanguages []string

func (ls nfoLanguages) pick(local string, texts map[string]metadata.TitleText, field func(metadata.TitleText) string) string {
	for _, l := range ls {
		if l == "en" && strings.TrimSpace(local) != "" {
			return strings.TrimSpace(local)
		}
		if v := strings.TrimSpace(field(texts[l])); v != "" {
			return v
		}
	}
	return ""
}

func (ls nfoLanguages) genres(local []string, genres map[string][]string) []string {
	for _, l := range ls {
		if l == "en" && len(local) > 0 {
			return local
		}
		if len(genres[l]) > 0 {
			return genres[l]
		}
	}
	return nil
}

func textName(x metadata.TitleText) string     { return x.Name }
func textOverview(x metadata.TitleText) string { return x.Overview }
func textTagline(x metadata.TitleText) string  { return x.Tagline }

// nfoIDs are the title's ids, the first of order present marked default.
func nfoIDs(local, source map[string]string, order []string) []nfoUniqueID {
	var out []nfoUniqueID
	for _, k := range order {
		v := strings.TrimSpace(local[k])
		if v == "" {
			v = strings.TrimSpace(source[k])
		}
		if v != "" {
			out = append(out, nfoUniqueID{Type: k, Default: len(out) == 0, Value: v})
		}
	}
	return out
}

func nfoScore(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// nfoTitleRatings are the title's ratings: TMDB's first, then IMDb's and
// Trakt's when the Library read them.
func nfoTitleRatings(t mediafiles.Title, x *metadata.ExportTitle) *nfoRatings {
	var rs []nfoRating
	tmdb, votes := 0.0, t.Votes
	if t.Score != nil && *t.Score > 0 {
		tmdb = *t.Score
	} else if x != nil && x.Score > 0 {
		tmdb, votes = x.Score, x.Votes
	}
	if tmdb > 0 {
		rs = append(rs, nfoRating{Name: "themoviedb", Max: 10, Value: nfoScore(tmdb), Votes: votes})
	}
	if t.IMDbRating != nil && *t.IMDbRating > 0 {
		rs = append(rs, nfoRating{Name: "imdb", Max: 10, Value: nfoScore(*t.IMDbRating), Votes: t.IMDbVotes})
	}
	if t.TraktRating != nil && *t.TraktRating > 0 {
		rs = append(rs, nfoRating{Name: "trakt", Max: 10, Value: nfoScore(*t.TraktRating), Votes: t.TraktVotes})
	}
	if len(rs) == 0 {
		return nil
	}
	rs[0].Default = true
	return &nfoRatings{Rating: rs}
}

func nfoCast(people []metadata.ExportPerson) []nfoActor {
	sorted := append([]metadata.ExportPerson(nil), people...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Order < sorted[j].Order })
	var out []nfoActor
	for i, p := range sorted {
		if i == nfoMaxCast {
			break
		}
		if p.Name != "" {
			out = append(out, nfoActor{Name: p.Name, Role: p.Role, Order: len(out), Thumb: p.Thumb})
		}
	}
	return out
}

func nfoDay(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

func orText(a, b string) string {
	if a = strings.TrimSpace(a); a != "" {
		return a
	}
	return strings.TrimSpace(b)
}

func orList(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

func originalTitle(t mediafiles.Title, x *metadata.ExportTitle) string {
	if t.OriginalName != nil && strings.TrimSpace(*t.OriginalName) != "" {
		return strings.TrimSpace(*t.OriginalName)
	}
	return x.OriginalTitle
}

func titleYear(t mediafiles.Title) int {
	if t.Year != nil {
		return *t.Year
	}
	return 0
}

// movieNFO is a movie's full details file. A movie needs a title, so when
// none of the languages has one the Library's own name stands in.
func movieNFO(t mediafiles.Title, x *metadata.ExportTitle, langs nfoLanguages) []byte {
	overview := ""
	if t.Overview != nil {
		overview = *t.Overview
	}
	m := nfoMovie{
		Title:         orText(langs.pick(t.Name, x.Texts, textName), t.Name),
		OriginalTitle: originalTitle(t, x),
		Ratings:       nfoTitleRatings(t, x),
		Plot:          langs.pick(overview, x.Texts, textOverview),
		Tagline:       langs.pick("", x.Texts, textTagline),
		Runtime:       t.RuntimeMinutes,
		MPAA:          orText(t.Rating, x.Certification),
		UniqueIDs:     nfoIDs(t.SourceIDs, x.IDs, []string{"tmdb", "imdb", "tvdb"}),
		Genres:        langs.genres(t.Genres, x.Genres),
		Countries:     x.Countries,
		Credits:       x.Writers,
		Directors:     orList(t.Directors, x.Directors),
		Premiered:     orText(nfoDay(t.CinemaDate), x.Premiered),
		Year:          titleYear(t),
		Studios:       orList(nonEmpty(t.Studio), x.Studios),
		Actors:        nfoCast(x.Cast),
	}
	if m.Runtime == 0 {
		m.Runtime = x.Runtime
	}
	if x.Collection != "" {
		m.Set = &nfoSet{Name: x.Collection}
	}
	return nfoDocument(m)
}

func nonEmpty(s string) []string {
	if s = strings.TrimSpace(s); s != "" {
		return []string{s}
	}
	return nil
}

// showNFO is a show's full details file, with the seasons' names.
func showNFO(t mediafiles.Title, x *metadata.ExportTitle, seasons map[int]map[string]string, langs nfoLanguages) []byte {
	overview, network := "", ""
	if t.Overview != nil {
		overview = *t.Overview
	}
	if t.Network != nil {
		network = *t.Network
	}
	title := orText(langs.pick(t.Name, x.Texts, textName), t.Name)
	m := nfoShow{
		Title:         title,
		OriginalTitle: originalTitle(t, x),
		ShowTitle:     title,
		Ratings:       nfoTitleRatings(t, x),
		Plot:          langs.pick(overview, x.Texts, textOverview),
		Tagline:       langs.pick("", x.Texts, textTagline),
		Runtime:       x.Runtime,
		MPAA:          orText(t.Rating, x.Certification),
		UniqueIDs:     nfoIDs(t.SourceIDs, x.IDs, []string{"tvdb", "tmdb", "imdb"}),
		Genres:        langs.genres(t.Genres, x.Genres),
		Premiered:     x.Premiered,
		Year:          titleYear(t),
		Status:        x.Status,
		Studios:       orList(nonEmpty(network), x.Studios),
		Credits:       x.Creators,
		Actors:        nfoCast(x.Cast),
	}
	var numbers []int
	for n := range seasons {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	for _, n := range numbers {
		texts := map[string]metadata.TitleText{}
		for l, name := range seasons[n] {
			texts[l] = metadata.TitleText{Name: name}
		}
		if name := langs.pick("", texts, textName); name != "" {
			m.NamedSeasons = append(m.NamedSeasons, nfoNamedSeason{Number: n, Name: name})
		}
	}
	return nfoDocument(m)
}

// nfoEpisodePart is one episode a video file holds, with what the details
// source has for it (nil when it has nothing).
type nfoEpisodePart struct {
	Item   mediafiles.Item
	Source *metadata.ExportEpisode
}

// episodeNFO is the details file beside an episode's video. A file holding
// several episodes gets one block for each, as Kodi reads them.
func episodeNFO(t mediafiles.Title, show *metadata.ExportTitle, parts []nfoEpisodePart, langs nfoLanguages) []byte {
	showTitle := orText(langs.pick(t.Name, show.Texts, textName), t.Name)
	var blocks []any
	for _, p := range parts {
		src := p.Source
		if src == nil {
			src = &metadata.ExportEpisode{}
		}
		local := ""
		if p.Item.Name != nil {
			local = *p.Item.Name
		}
		e := nfoEpisode{
			Title:     langs.pick(local, src.Texts, textName),
			ShowTitle: showTitle,
			Plot:      langs.pick("", src.Texts, textOverview),
			Credits:   src.Writers,
			Directors: src.Directors,
			Actors:    nfoCast(src.Guests),
			Aired:     src.Aired,
			Runtime:   src.Runtime,
		}
		if e.Title == "" {
			e.Title = orText(local, src.Texts["en"].Name)
		}
		if n := p.Item.Numbers; n.Season != nil {
			e.Season = *n.Season
		}
		if n := p.Item.Numbers; n.Episode != nil {
			e.Episode = *n.Episode
		}
		if p.Item.AirDay != nil && *p.Item.AirDay != "" {
			e.Aired = *p.Item.AirDay
		}
		if p.Item.Runtime != nil && *p.Item.Runtime > 0 {
			e.Runtime = *p.Item.Runtime
		}
		ids := map[string]string{}
		for k, v := range p.Item.SourceIDs {
			ids[k] = v
		}
		if ids["tmdb"] == "" && src.TMDBID != "" {
			ids["tmdb"] = src.TMDBID
		}
		e.UniqueIDs = nfoIDs(ids, nil, []string{"tvdb", "tmdb", "imdb"})
		if src.Score > 0 {
			e.Ratings = &nfoRatings{Rating: []nfoRating{{Name: "themoviedb", Max: 10, Default: true, Value: nfoScore(src.Score), Votes: src.Votes}}}
		}
		blocks = append(blocks, e)
	}
	return nfoDocument(blocks...)
}

// nfoDocument writes the XML header, HolyArrs' mark and each root element.
func nfoDocument(roots ...any) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString("<!-- " + localNFOMark + " -->\n")
	for _, r := range roots {
		out, err := xml.MarshalIndent(r, "", "  ")
		if err != nil {
			continue
		}
		b.Write(out)
		b.WriteString("\n")
	}
	return b.Bytes()
}
