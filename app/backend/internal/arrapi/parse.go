package arrapi

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// videoExt is the file extension a release name may carry when it is
// really a file name; the old apps leave it out of releaseTitle.
var videoExt = regexp.MustCompile(`(?i)\.(mkv|mp4|m4v|avi|mov|wmv|ts|m2ts|iso|torrent|nzb)$`)

// movieIDs are the ids a movie release name may carry: "tt0463985" or
// "{imdb-tt0463985}", "{tmdb-9615}" or "tmdbid-9615".
var (
	nameIMDb = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(tt\d{7,9})(?:$|[^0-9])`)
	nameTMDb = regexp.MustCompile(`(?i)tmdb(?:id)?[-=: ]?(\d+)`)
)

// bracketHash is the CRC a fansub name ends with: "... [EEE88720]".
var bracketHash = regexp.MustCompile(`\[([0-9A-Fa-f]{8})\]$`)

func releaseHash(release string) string {
	if m := bracketHash.FindStringSubmatch(strings.TrimSpace(release)); m != nil {
		return m[1]
	}
	return ""
}

// parsedLanguages names a parse's languages as the old apps number them.
// Only the id 0 "Unknown" is certain for a name that says none.
func parsedLanguages() []language { return []language{{ID: 0, Name: "Unknown"}} }

// parseRefs lists the Library titles of one kind a name can be matched
// with, one small record each, as a feed is matched.
func (h *handler) parseRefs(r *http.Request) ([]mediafiles.TitleRef, []mediafiles.Title, error) {
	kind := "movie"
	if h.side == "sonarr" {
		kind = "show"
	}
	ts, err := database.Select[mediafiles.Title](r.Context(), h.Store.Read(), "titles", "kind = ? AND state NOT IN ('removed', 'lookup_failed')", kind)
	if err != nil {
		return nil, nil, err
	}
	refs := make([]mediafiles.TitleRef, 0, len(ts))
	for _, t := range ts {
		ref := mediafiles.TitleRef{ID: t.ID, Name: t.SearchName(), Aliases: t.SearchAliases()}
		if t.Year != nil {
			ref.Year = *t.Year
		}
		if t.OriginalLanguage != nil {
			ref.OriginalLanguage = *t.OriginalLanguage
		}
		if kind == "show" {
			ref.Kind = "show"
		}
		refs = append(refs, ref)
	}
	return refs, ts, nil
}

// parseTitle is GET /parse?title=: it reads a release name and says which
// Library title it names. Qui and cross-seed ask this to turn a torrent
// name into tvdb, tmdb and imdb ids. A name nothing in the Library matches
// still answers 200, without a series or movie, as the old apps do.
func (h *handler) parseTitle(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(query(r, "title"))
	if name == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	refs, titles, err := h.parseRefs(r)
	if err != nil {
		internalError(w, err)
		return
	}
	out := map[string]any{"title": name, "customFormatScore": 0, "languages": parsedLanguages(), "customFormats": []any{}}
	if h.side == "sonarr" {
		out["episodes"] = []episode{}
	}
	if h.side == "radarr" {
		err = h.parseMovie(r, name, refs, titles, out)
	} else {
		err = h.parseShow(r, name, refs, out)
	}
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// matched is the Library title a parse names; a guess is not enough for
// an answer that callers take ids from, except that a name of several
// shows with one name is read as the oldest, as Sonarr reads it.
func matched(p releasename.Result, refs []mediafiles.TitleRef) *mediafiles.TitleRef {
	if t := sureMatch(p, refs); t != nil {
		return t
	}
	// "Show AKA Other Name 1999": the first name is the show's.
	if i := strings.Index(p.Title.Value, " AKA "); i > 0 {
		q := p
		q.Title.Value = p.Title.Value[:i]
		if t := sureMatch(q, refs); t != nil {
			return t
		}
		p = q
	}
	return oldestOfName(p, refs)
}

func sureMatch(p releasename.Result, refs []mediafiles.TitleRef) *mediafiles.TitleRef {
	m := mediafiles.MatchRelease(p, refs)
	if m.Title == nil || (m.Conf != releasename.Sure && m.Conf != releasename.Likely) {
		return nil
	}
	return m.Title
}

// oldestOfName is the oldest of several Library shows named like a show
// release (of the year it names, if it names one); nil when the name is
// one show's, or no show's. A show name that says a year no such show
// began in is another show and stays unmatched.
func oldestOfName(p releasename.Result, refs []mediafiles.TitleRef) *mediafiles.TitleRef {
	if !p.IsShow() {
		return nil
	}
	want := releasename.CleanName(p.Title.Value)
	var best *mediafiles.TitleRef
	n := 0
	for i := range refs {
		t := &refs[i]
		if !releasename.SameName(t.Name, want) && !slices.ContainsFunc(t.Aliases, func(a string) bool { return releasename.SameName(a, want) }) {
			continue
		}
		if p.Year.Value > 0 && t.Year != p.Year.Value {
			continue
		}
		n++
		if best == nil || (t.Year > 0 && (best.Year == 0 || t.Year < best.Year)) || (t.Year == best.Year && t.ID < best.ID) {
			best = t
		}
	}
	if n < 2 {
		return nil
	}
	return best
}

// parseMovie answers for the Radarr side. A name that reads as a show
// episode is no movie, so it is answered with nothing but its title.
func (h *handler) parseMovie(r *http.Request, name string, refs []mediafiles.TitleRef, titles []mediafiles.Title, out map[string]any) error {
	p := releasename.Parse(name, releasename.Hints{})
	if p.IsShow() || p.Music != nil || p.Title.Value == "" {
		return nil
	}
	info, imdb, tmdb := parsedMovie(name, p)
	found := movieByID(titles, refs, imdb, tmdb)
	if found == nil {
		found = matched(p, refs)
	}
	out["parsedMovieInfo"] = info
	out["languages"] = parsedLanguages()
	out["customFormats"] = []any{}
	if found == nil {
		return nil
	}
	ms, err := h.loadMovies(r.Context(), false, "id = ?", found.ID)
	if err != nil || len(ms) == 0 {
		return err
	}
	out["movie"] = ms[0]
	return nil
}

// movieByID finds a Library movie by an id its release name carries.
func movieByID(titles []mediafiles.Title, refs []mediafiles.TitleRef, imdb string, tmdb int) *mediafiles.TitleRef {
	for i, t := range titles {
		if (imdb != "" && strings.EqualFold(t.SourceIDs["imdb"], imdb)) || (tmdb > 0 && t.SourceIDs["tmdb"] == strconv.Itoa(tmdb)) {
			return &refs[i]
		}
	}
	return nil
}

// parsedMovie is a movie name read the way Radarr's parsedMovieInfo shows it.
func parsedMovie(name string, p releasename.Result) (info map[string]any, imdb string, tmdb int) {
	release := videoExt.ReplaceAllString(name, "")
	year := p.Year.Value
	if m := nameIMDb.FindStringSubmatch(name); m != nil {
		imdb = strings.ToLower(m[1])
	}
	if m := nameTMDb.FindStringSubmatch(name); m != nil {
		tmdb = int(atoi64(m[1]))
	}
	title := p.Title.Value
	return map[string]any{
		"movieTitle": title, "primaryMovieTitle": title, "movieTitles": []string{title},
		"originalTitle": name, "releaseTitle": release, "simpleReleaseTitle": release,
		"quality":      parsedQuality("radarr", p),
		"languages":    parsedLanguages(),
		"releaseGroup": p.Group.Value, "releaseHash": releaseHash(release), "edition": strings.Join(p.Edition, " "),
		"year": year, "imdbId": imdb, "tmdbId": tmdb,
	}, imdb, tmdb
}

// parsedQuality names a parse's quality as the old apps do; REPACK and
// PROPER raise the revision.
func parsedQuality(side string, p releasename.Result) map[string]any {
	name := qualityName(p.Source.Value, p.Resolution.Value)
	if p.Source.Value == "" && p.Resolution.Value > 0 {
		// No source: the old apps read it as broadcast TV.
		name = "SDTV"
		if p.Resolution.Value >= 720 {
			name = fmt.Sprintf("HDTV-%dp", p.Resolution.Value)
		}
	}
	q := fullQuality(side, name, p.Resolution.Value)
	if p.Fix > 0 {
		q["revision"] = map[string]any{"version": 1 + p.Fix, "real": 0, "isRepack": true}
	}
	return q
}

// parseShow answers for the Sonarr side. A name that is no show episode
// is answered with nothing but its title.
func (h *handler) parseShow(r *http.Request, name string, refs []mediafiles.TitleRef, out map[string]any) error {
	hint := releasename.Hints{}
	p := releasename.Parse(name, hint)
	if !p.IsShow() {
		// Read again as a show name ("Show - 12" is an episode number).
		hint.Show = true
		p = mediafiles.ParseForLibrary(name, hint, refs)
	}
	if !p.IsShow() || p.Title.Value == "" {
		return nil
	}
	out["parsedEpisodeInfo"] = parsedEpisode(name, p)
	out["episodes"] = []episode{}
	out["languages"] = parsedLanguages()
	out["customFormats"] = []any{}
	found := matched(p, refs)
	if found == nil {
		return nil
	}
	ss, err := h.loadSeries(r.Context(), "id = ?", found.ID)
	if err != nil || len(ss) == 0 {
		return err
	}
	out["series"] = ss[0]
	eps, err := h.parsedEpisodes(r, found.ID, p)
	if err != nil {
		return err
	}
	out["episodes"] = eps
	return nil
}

// parsedEpisodes are the episodes of a show a parse names: those of its
// numbers, the whole season of a pack, or the day of a daily show.
func (h *handler) parsedEpisodes(r *http.Request, titleID int64, p releasename.Result) ([]episode, error) {
	sh := p.Show
	where, args := "title_id = ?", []any{titleID}
	if len(sh.Seasons) == 1 && sh.AirDate == "" && len(sh.Absolute) == 0 {
		where += " AND json_extract(numbers, '$.season') = ?"
		args = append(args, sh.Seasons[0])
	}
	all, err := h.episodesWhere(r.Context(), where, args...)
	if err != nil {
		return nil, err
	}
	out := []episode{}
	for _, e := range all {
		switch {
		case sh.AirDate != "":
			if strings.HasPrefix(e.AirDate, sh.AirDate) {
				out = append(out, e)
			}
		case len(sh.Absolute) > 0 && len(sh.Seasons) == 0:
			if e.AbsoluteEpisodeNumber != nil && containsInt(sh.Absolute, *e.AbsoluteEpisodeNumber) {
				out = append(out, e)
			}
		case len(sh.Seasons) == 1 && e.SeasonNumber == sh.Seasons[0] && (len(sh.Episodes) == 0 || containsInt(sh.Episodes, e.EpisodeNumber)):
			out = append(out, e)
		}
	}
	return out, nil
}

func containsInt(l []int, n int) bool {
	for _, v := range l {
		if v == n {
			return true
		}
	}
	return false
}

// parsedEpisode is a show name read the way Sonarr's parsedEpisodeInfo shows it.
func parsedEpisode(name string, p releasename.Result) map[string]any {
	sh := p.Show
	season := 0
	if len(sh.Seasons) > 0 {
		season = sh.Seasons[0]
	}
	nums := func(l []int) []int {
		if l == nil {
			return []int{}
		}
		return l
	}
	release := videoExt.ReplaceAllString(name, "")
	whole := len(sh.Episodes) == 0 && sh.AirDate == "" && len(sh.Absolute) == 0 && len(sh.Seasons) > 0
	kind := "singleEpisode"
	switch {
	case whole:
		kind = "seasonPack"
	case len(sh.Episodes) > 1 || len(sh.Absolute) > 1:
		kind = "multiEpisode"
	}
	title := p.Title.Value
	info := map[string]any{
		"releaseTitle": release, "seriesTitle": title,
		"seriesTitleInfo": map[string]any{"title": title, "titleWithoutYear": title, "year": 0},
		"quality":         parsedQuality("sonarr", p),
		"seasonNumber":    season, "episodeNumbers": nums(sh.Episodes), "absoluteEpisodeNumbers": nums(sh.Absolute),
		"specialAbsoluteEpisodeNumbers": []int{}, "languages": parsedLanguages(),
		"fullSeason": whole, "isPartialSeason": false, "isMultiSeason": len(sh.Seasons) > 1,
		"isSeasonExtra": false, "isSplitEpisode": false, "isMiniSeries": false, "special": sh.Special,
		"releaseGroup": p.Group.Value, "releaseHash": releaseHash(release), "seasonPart": 0, "releaseType": kind,
		"isDaily": sh.AirDate != "", "isAbsoluteNumbering": len(sh.Absolute) > 0 && len(sh.Seasons) == 0,
		"isPossibleSpecialEpisode": sh.Special, "isPossibleSceneSeasonSpecial": false,
	}
	if sh.AirDate != "" {
		info["airDate"] = sh.AirDate
	}
	return info
}
