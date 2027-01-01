package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	neturl "net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// Finding a theme: ThemerrDB first, by the title's own ids and media type.
// Its record names a YouTube page, which is kept as a link for a person to
// review; HolyArrs saves audio from it only when PrimaryAudio can give
// permitted audio for that page. Otherwise TelevisionTunes is searched by
// name: tracks are grouped by title, compared by name, year and media type,
// and the main theme is preferred over alternate versions. One clear match
// is saved; several are offered to choose from.

// ThemeCandidate is one theme song a provider offers for a title.
type ThemeCandidate struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Track    string `json:"track"`
	Year     int    `json:"year,omitempty"`
	// Page is the provider page the track is on, for a person to open.
	Page string `json:"page"`
	// Download is the audio address read from the provider; kept with the
	// title, never sent to the web app.
	Download string `json:"download,omitempty"`
	Score    int    `json:"score"`
}

// ThemeLink is a provider page a person may open to judge a theme.
type ThemeLink struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
}

// themeLookup is what one look for a title's theme found.
type themeLookup struct {
	// Auto is the one candidate clear enough to save without asking.
	Auto *ThemeCandidate
	// Audio is Auto's checked audio when the primary provider gave it.
	Audio      []byte
	Candidates []ThemeCandidate
	Links      []ThemeLink
	Provider   string
	Source     string
}

// ThemeFinder looks for theme songs at the providers.
type ThemeFinder struct {
	fetch *themeFetch
	// PrimaryAudio gives the audio of the page a ThemerrDB record names,
	// when that page's source permits saving it. Nil: no source does, and
	// the page stays a link only.
	PrimaryAudio func(ctx context.Context, kind, page string) ([]byte, error)
}

// NewThemeFinder makes a finder that asks themerr and tunes (normally
// ThemerrDBURL and TelevisionTunesURL) through client; nil uses a client
// that reaches public addresses only.
func NewThemeFinder(themerr, tunes string, client *http.Client) *ThemeFinder {
	return &ThemeFinder{fetch: newThemeFetch(client, themerr, tunes)}
}

var (
	digitsOnly = regexp.MustCompile(`^[0-9]{1,12}$`)
	imdbID     = regexp.MustCompile(`^tt[0-9]{5,12}$`)
)

// themerrRecord is the part of a ThemerrDB record a lookup reads.
type themerrRecord struct {
	ID      json.Number `json:"id"`
	IMDB    string      `json:"imdb_id"`
	YouTube string      `json:"youtube_theme_url"`
}

// themerr answers the source page ThemerrDB names for the title, "" when it
// has none for these ids and this media type.
func (f *ThemeFinder) themerr(ctx context.Context, t themeTitle) (string, error) {
	var by, id string
	switch {
	case t.Kind == "movie" && digitsOnly.MatchString(t.TMDB):
		by, id = "movies/themoviedb", t.TMDB
	case t.Kind == "movie" && imdbID.MatchString(t.IMDB):
		by, id = "movies/imdb", t.IMDB
	case t.Kind == "show" && digitsOnly.MatchString(t.TMDB):
		by, id = "tv_shows/themoviedb", t.TMDB
	default:
		return "", nil
	}
	body, err := f.fetch.page(ctx, f.fetch.Themerr+"/ThemerrDB/"+by+"/"+id+".json", themeJSONLimit)
	if errors.Is(err, errThemeNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var rec themerrRecord
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&rec); err != nil {
		return "", errors.New("ThemerrDB did not answer with a record")
	}
	// A record for other ids is not this title's, whatever its name.
	if strings.HasSuffix(by, "themoviedb") && rec.ID.String() != id {
		return "", nil
	}
	if by == "movies/imdb" && rec.IMDB != "" && rec.IMDB != id {
		return "", nil
	}
	return youTubePage(rec.YouTube), nil
}

// youTubePage answers raw when it is a plain YouTube watch page, else "".
func youTubePage(raw string) string {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	switch strings.ToLower(u.Host) {
	case "www.youtube.com", "youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
		return u.String()
	}
	return ""
}

// lookup asks ThemerrDB, then TelevisionTunes unless ThemerrDB gave audio.
// It fails only when neither provider answered at all.
func (f *ThemeFinder) lookup(ctx context.Context, t themeTitle) (themeLookup, error) {
	var out themeLookup
	page, perr := f.themerr(ctx, t)
	if page != "" {
		out.Links = append(out.Links, ThemeLink{Provider: "themerrdb", URL: page})
		out.Provider, out.Source = "themerrdb", page
		if f.PrimaryAudio != nil && stillOn(ctx) {
			b, err := f.PrimaryAudio(ctx, t.Kind, page)
			if err == nil && checkMP3(b) == nil {
				out.Auto = &ThemeCandidate{ID: themeCandidateID("themerrdb", page), Provider: "themerrdb", Title: t.Name, Track: "Main Theme", Year: t.Year, Page: page, Score: 100}
				out.Audio = b
				return out, nil
			}
		}
	}
	if !stillOn(ctx) {
		return out, errThemeStopped
	}
	cands, search, unsure, terr := f.tunes(ctx, t)
	if search != "" {
		out.Links = append(out.Links, ThemeLink{Provider: "televisiontunes", URL: search})
	}
	out.Candidates = cands
	if auto := pickTheme(cands); auto != nil && !unsure {
		out.Auto = auto
		out.Provider, out.Source = auto.Provider, auto.Page
	}
	if perr != nil && terr != nil {
		return out, errors.Join(perr, terr)
	}
	return out, nil
}

// tunesTrack is one track listed on a TelevisionTunes page.
type tunesTrack struct {
	Title, Version, Page string
}

var (
	tunesInfo     = regexp.MustCompile(`(?s)<a\s[^>]*class="song-info"[^>]*>`)
	tunesHub      = regexp.MustCompile(`(?s)<a\s[^>]*class="song-item"[^>]*>`)
	tunesHref     = regexp.MustCompile(`href="([^"]*)"`)
	tunesTitle    = regexp.MustCompile(`(?s)^.{0,400}?<div class="song-title">(.*?)</div>`)
	tunesVersion  = regexp.MustCompile(`(?s)^\s*<div class="song-version">(.*?)</div>`)
	tunesDownload = regexp.MustCompile(`href="(/download\.php\?f=[^"]+)"`)
	tunesYear     = regexp.MustCompile(`\(\s*((?:19|20)[0-9]{2})(?:\s*[-–]\s*[0-9]{2,4})?\s*\)`)
	tunesTags     = regexp.MustCompile(`<[^>]*>`)
)

// tunesPage reads the tracks and title hubs a search or title page lists.
func tunesPage(body string) (tracks []tunesTrack, hubs []tunesTrack) {
	for _, loc := range tunesInfo.FindAllStringIndex(body, -1) {
		href := tunesHref.FindStringSubmatch(body[loc[0]:loc[1]])
		rest := body[loc[1]:]
		m := tunesTitle.FindStringSubmatchIndex(rest)
		if href == nil || m == nil {
			continue
		}
		tr := tunesTrack{Page: html.UnescapeString(href[1]), Title: tunesText(rest[m[2]:m[3]])}
		if v := tunesVersion.FindStringSubmatch(rest[m[1]:]); v != nil {
			tr.Version = tunesText(v[1])
		}
		if tr.Title != "" {
			tracks = append(tracks, tr)
		}
	}
	for _, loc := range tunesHub.FindAllStringIndex(body, -1) {
		href := tunesHref.FindStringSubmatch(body[loc[0]:loc[1]])
		m := tunesTitle.FindStringSubmatch(body[loc[1]:])
		if href == nil || m == nil || !strings.HasPrefix(href[1], "/show/") {
			continue
		}
		hubs = append(hubs, tunesTrack{Page: html.UnescapeString(href[1]), Title: tunesText(m[1])})
	}
	return tracks, hubs
}

func tunesText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tunesTags.ReplaceAllString(s, " "))), " ")
}

// tunes searches TelevisionTunes for the title and answers the tracks that
// fit it, best first, with the search page a person can open. unsure says a
// person should choose even from one candidate: a movie whose name is also
// a TV show's there may meet its TV adaptation.
func (f *ThemeFinder) tunes(ctx context.Context, t themeTitle) (cands []ThemeCandidate, search string, unsure bool, err error) {
	names := themeNames(t)
	if len(names) == 0 {
		return nil, "", false, nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[normTheme(n)] = true
	}
	seen := map[string]bool{}
	var found []tunesTrack
	var hubs []string
	tvHub := false
	var firstErr error
	for _, n := range names {
		addr := f.fetch.Tunes + "/search?q=" + neturl.QueryEscape(n)
		if search == "" {
			search = addr
		}
		body, err := f.fetch.page(ctx, addr, themePageLimit)
		if err != nil {
			if !errors.Is(err, errThemeNotFound) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		tracks, hs := tunesPage(string(body))
		for _, tr := range tracks {
			if !seen[tr.Page] {
				seen[tr.Page] = true
				found = append(found, tr)
			}
		}
		for _, h := range hs {
			if !want[normTheme(h.Title)] {
				continue
			}
			// TelevisionTunes keeps a hub for TV shows only: one by this
			// name means a movie may meet a TV adaptation of itself.
			tvHub = true
			if t.Kind == "show" && !seen[h.Page] && len(hubs) < 2 {
				seen[h.Page] = true
				hubs = append(hubs, h.Page)
			}
		}
	}
	// A show's own hub lists every one of its tracks.
	for _, h := range hubs {
		addr, err := f.fetch.resolve(f.fetch.Tunes+"/", h)
		if err != nil {
			continue
		}
		body, err := f.fetch.page(ctx, addr, themePageLimit)
		if err != nil {
			continue
		}
		tracks, _ := tunesPage(string(body))
		for _, tr := range tracks {
			if !seen[tr.Page] {
				seen[tr.Page] = true
				found = append(found, tr)
			}
		}
	}
	var out []ThemeCandidate
	for _, tr := range found {
		if c, ok := f.fitTrack(t, want, tr); ok {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > 12 {
		out = out[:12]
	}
	out = withThemeIDs(out)
	if len(out) == 0 && firstErr != nil {
		return nil, search, false, firstErr
	}
	return out, search, t.Kind == "movie" && tvHub, nil
}

// fitTrack answers the track as a candidate when it is this title's.
func (f *ThemeFinder) fitTrack(t themeTitle, want map[string]bool, tr tunesTrack) (ThemeCandidate, bool) {
	if !want[normTheme(tr.Title)] {
		return ThemeCandidate{}, false
	}
	year := 0
	if m := tunesYear.FindStringSubmatch(tr.Title); m != nil {
		year, _ = strconv.Atoi(m[1])
	}
	if year > 0 && t.Year > 0 && (year-t.Year > 1 || t.Year-year > 1) {
		return ThemeCandidate{}, false
	}
	if otherKind(t.Kind, tr.Title+" "+tr.Version) {
		return ThemeCandidate{}, false
	}
	page, err := f.fetch.resolve(f.fetch.Tunes+"/", tr.Page)
	if err != nil || strings.HasPrefix(tr.Page, "/show/") {
		return ThemeCandidate{}, false
	}
	track := tr.Version
	if track == "" {
		track = "Theme"
	}
	return ThemeCandidate{Provider: "televisiontunes", Title: tr.Title, Track: track, Year: year, Page: page, Score: trackScore(tr.Version)}, true
}

// pickTheme answers the one candidate clear enough to save without asking:
// every candidate is the same title, and the best is a main theme no other
// track ties with. nil when a person should choose.
func pickTheme(cs []ThemeCandidate) *ThemeCandidate {
	if len(cs) == 0 {
		return nil
	}
	groups := map[string]bool{}
	for _, c := range cs {
		groups[normTheme(c.Title)+"|"+strconv.Itoa(c.Year)] = true
	}
	best := cs[0]
	if len(groups) != 1 || best.Score < 90 || (len(cs) > 1 && cs[1].Score >= best.Score) {
		return nil
	}
	return &best
}

// trackScore ranks a track's version: the main theme first, then a plain
// theme or opening, then the rest.
func trackScore(version string) int {
	v := strings.Join(strings.FieldsFunc(strings.ToLower(version), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	for _, alt := range []string{"ending", "closing", "end credits", "extended", "remix", "cover", "alternate", "alt", "version", "season",
		"trailer", "ringtone", "live", "short", "full", "reprise", "credits", "edit", "mix", "rerecord", "re record"} {
		if v == alt || strings.HasPrefix(v, alt+" ") || strings.HasSuffix(v, " "+alt) || strings.Contains(v, " "+alt+" ") {
			return 20
		}
	}
	switch v {
	case "main theme":
		return 100
	case "", "theme", "theme song", "main title", "main titles", "opening theme", "title theme":
		return 90
	case "opening", "intro", "opening titles":
		return 70
	case "instrumental":
		return 50
	}
	return 40
}

// otherKind says words mark a track as another media type's: a movie of
// a show, or the TV series of a movie.
func otherKind(kind, words string) bool {
	w := " " + strings.Join(strings.FieldsFunc(strings.ToLower(words), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	marks := []string{" tv series ", " series ", " tv show ", " animated series ", " cartoon series "}
	if kind == "show" {
		marks = []string{" movie ", " the movie ", " film ", " motion picture "}
	}
	for _, m := range marks {
		if strings.Contains(w, m) {
			return true
		}
	}
	return false
}

// themeNames are the names to search by: the title's own, then its
// original one when that differs.
func themeNames(t themeTitle) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range []string{t.Name, t.Original} {
		n = strings.TrimSpace(n)
		k := normTheme(n)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, n)
	}
	return out
}

// normTheme makes names comparable: accents folded, & as and, a year in
// brackets and a leading article dropped, only letters and digits kept.
func normTheme(s string) string {
	s = tunesYear.ReplaceAllString(html.UnescapeString(s), " ")
	s = strings.ReplaceAll(releasename.FoldAccents(strings.ToLower(s)), "&", " and ")
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > 1 && (words[0] == "the" || words[0] == "a" || words[0] == "an") {
		words = words[1:]
	}
	return strings.Join(words, " ")
}

// audio fetches a candidate's theme song and checks it is MP3 audio.
func (f *ThemeFinder) audio(ctx context.Context, c ThemeCandidate) ([]byte, error) {
	if c.Provider != "televisiontunes" {
		return nil, errors.New("this theme has no audio HolyArrs may save; open its page instead")
	}
	dl := c.Download
	if dl == "" {
		var err error
		if dl, err = f.downloadLink(ctx, c.Page); err != nil {
			return nil, err
		}
	}
	b, err := f.fetch.audio(ctx, dl)
	if err != nil {
		return nil, err
	}
	if err := checkMP3(b); err != nil {
		return nil, fmt.Errorf("the provider's file: %w", err)
	}
	return b, nil
}

// downloadLink reads the download address a track page publishes.
func (f *ThemeFinder) downloadLink(ctx context.Context, page string) (string, error) {
	if _, err := f.fetch.resolve(f.fetch.Tunes+"/", page); err != nil {
		return "", err
	}
	body, err := f.fetch.page(ctx, page, themePageLimit)
	if err != nil {
		return "", err
	}
	m := tunesDownload.FindStringSubmatch(string(body))
	if m == nil {
		return "", errors.New("the track page offers no download")
	}
	return f.fetch.resolve(page, html.UnescapeString(m[1]))
}

// themeCandidateID names a candidate by its provider and page, so the same
// theme keeps its id when a look runs again and an id never comes to mean
// another theme's audio, in a choice or in a kept preview.
func themeCandidateID(provider, page string) string {
	sum := sha256.Sum256([]byte(provider + "\n" + page))
	return provider[:2] + hex.EncodeToString(sum[:8])
}

// withThemeIDs gives each candidate its id and keeps only the first of two
// that are the same page.
func withThemeIDs(cs []ThemeCandidate) []ThemeCandidate {
	seen := map[string]bool{}
	out := cs[:0]
	for _, c := range cs {
		c.ID = themeCandidateID(c.Provider, c.Page)
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out
}
