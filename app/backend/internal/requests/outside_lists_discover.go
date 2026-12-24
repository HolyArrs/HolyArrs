package requests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// ListTMDBDiscover is an Outside list backed by a filtered TMDB discover query.
const ListTMDBDiscover = "tmdb_discover"

const (
	defaultDiscoverMaxItems = 20
	maxDiscoverMaxItems     = 100
	maxDiscoverPreviewItems = 20
)

var (
	ErrDiscoverRule = errors.New("ref must be valid TMDB discover rule JSON")
	discoverRegion  = regexp.MustCompile(`^[A-Z]{2}$`)
	discoverLang    = regexp.MustCompile(`^[a-z]{2}$`)
)

// DiscoverRule is the validated filter specification stored as JSON in ref
// for a tmdb_discover Outside list.
type DiscoverRule struct {
	WatchProviders  []int    `json:"watch_providers,omitempty"`
	WatchRegion     string   `json:"watch_region,omitempty"`
	Monetization    []string `json:"monetization,omitempty"`
	Language        string   `json:"language,omitempty"`
	Genres          []int    `json:"genres,omitempty"`
	WithoutGenres   []int    `json:"without_genres,omitempty"`
	MinRating       float64  `json:"min_rating,omitempty"`
	MinVotes        int      `json:"min_votes,omitempty"`
	LastDays        int      `json:"last_days,omitempty"`
	IncludeUpcoming bool     `json:"include_upcoming,omitempty"`
	Sort            string   `json:"sort,omitempty"`
	MaxItems        int      `json:"max_items,omitempty"`
}

// DiscoverPreviewItem is one match shown by the preview endpoint before saving.
type DiscoverPreviewItem struct {
	TMDBID string `json:"tmdb_id"`
	Name   string `json:"name"`
	Year   int    `json:"year,omitempty"`
	Poster string `json:"poster,omitempty"`
	Status string `json:"status"` // would_add, already, requested, never_add
}

// DiscoverGenre is one TMDB genre option for the rule form.
type DiscoverGenre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// DiscoverProvider is one TMDB watch provider option for the rule form.
type DiscoverProvider struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

var validMonetization = []string{"flatrate", "free", "ads", "rent", "buy"}

// ParseDiscoverRule parses and normalizes a TMDB discover rule JSON string.
func ParseDiscoverRule(raw string) (DiscoverRule, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	var r DiscoverRule
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, "", fmt.Errorf("%w: %v", ErrDiscoverRule, err)
	}
	r.WatchRegion = strings.ToUpper(strings.TrimSpace(r.WatchRegion))
	if r.WatchRegion != "" && !discoverRegion.MatchString(r.WatchRegion) {
		return r, "", fmt.Errorf("%w: watch_region must be a two-letter country code", ErrDiscoverRule)
	}
	r.Language = strings.ToLower(strings.TrimSpace(r.Language))
	if r.Language != "" && !discoverLang.MatchString(r.Language) {
		return r, "", fmt.Errorf("%w: language must be a two-letter ISO 639-1 code", ErrDiscoverRule)
	}
	r.WatchProviders = cleanPositiveIDs(r.WatchProviders)
	r.Genres = cleanPositiveIDs(r.Genres)
	r.WithoutGenres = cleanPositiveIDs(r.WithoutGenres)
	if len(r.Monetization) > 0 {
		out := make([]string, 0, len(r.Monetization))
		for _, m := range r.Monetization {
			m = strings.ToLower(strings.TrimSpace(m))
			if !slices.Contains(validMonetization, m) {
				return r, "", fmt.Errorf("%w: unknown monetization %q", ErrDiscoverRule, m)
			}
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
		slices.Sort(out)
		r.Monetization = out
	}
	if r.MinRating < 0 || r.MinRating > 10 {
		return r, "", fmt.Errorf("%w: min_rating must be between 0 and 10", ErrDiscoverRule)
	}
	if r.MinVotes < 0 {
		return r, "", fmt.Errorf("%w: min_votes cannot be negative", ErrDiscoverRule)
	}
	if r.LastDays < 0 || r.LastDays > 36500 {
		return r, "", fmt.Errorf("%w: last_days must be between 0 and 36500", ErrDiscoverRule)
	}
	r.Sort = strings.ToLower(strings.TrimSpace(r.Sort))
	switch r.Sort {
	case "", "popularity":
		r.Sort = "popularity"
	case "rating", "newest":
	default:
		return r, "", fmt.Errorf("%w: sort must be popularity, rating or newest", ErrDiscoverRule)
	}
	if r.MaxItems == 0 {
		r.MaxItems = defaultDiscoverMaxItems
	}
	if r.MaxItems < 1 || r.MaxItems > maxDiscoverMaxItems {
		return r, "", fmt.Errorf("%w: max_items must be between 1 and %d", ErrDiscoverRule, maxDiscoverMaxItems)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return r, "", err
	}
	return r, string(b), nil
}

func cleanPositiveIDs(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	out := make([]int, 0, len(in))
	for _, id := range in {
		if id > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// BuildDiscoverQuery converts a normalized DiscoverRule into TMDB /discover query params.
func BuildDiscoverQuery(rule DiscoverRule, titleKind string, now time.Time) url.Values {
	q := url.Values{
		"include_adult": {"false"},
		"language":      {"en-US"},
	}
	dateKey := "primary_release_date"
	if titleKind == "show" {
		dateKey = "first_air_date"
	}
	switch rule.Sort {
	case "rating":
		q.Set("sort_by", "vote_average.desc")
	case "newest":
		q.Set("sort_by", dateKey+".desc")
	default:
		q.Set("sort_by", "popularity.desc")
	}
	if len(rule.WatchProviders) > 0 || len(rule.Monetization) > 0 {
		region := rule.WatchRegion
		if region == "" {
			region = "US"
		}
		q.Set("watch_region", region)
	}
	if len(rule.WatchProviders) > 0 {
		q.Set("with_watch_providers", joinInts(rule.WatchProviders, "|"))
	}
	if len(rule.Monetization) > 0 {
		q.Set("with_watch_monetization_types", strings.Join(rule.Monetization, "|"))
	}
	if rule.Language != "" {
		q.Set("with_original_language", rule.Language)
	}
	if len(rule.Genres) > 0 {
		q.Set("with_genres", joinInts(rule.Genres, ","))
	}
	if len(rule.WithoutGenres) > 0 {
		q.Set("without_genres", joinInts(rule.WithoutGenres, ","))
	}
	if rule.MinRating > 0 {
		q.Set("vote_average.gte", strconv.FormatFloat(rule.MinRating, 'f', -1, 64))
	}
	if rule.MinVotes > 0 {
		q.Set("vote_count.gte", strconv.Itoa(rule.MinVotes))
	}
	if rule.LastDays > 0 {
		today := now.UTC()
		from := today.AddDate(0, 0, -rule.LastDays).Format("2006-01-02")
		q.Set(dateKey+".gte", from)
		if !rule.IncludeUpcoming {
			q.Set(dateKey+".lte", today.Format("2006-01-02"))
		}
	}
	return q
}

func joinInts(ids []int, sep string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, sep)
}

func (s *OutsideLists) tmdbAccess(ctx context.Context) (metadata.TMDBRoute, string, *http.Client, string, error) {
	route := metadata.TMDBRoute{Base: s.TMDBBase, Access: s.TMDBToken}
	if s.TMDBRoute != nil {
		var err error
		if route, err = s.TMDBRoute(ctx); err != nil {
			if errors.Is(err, metadata.ErrSourceOff) {
				return route, "", nil, "", ErrListsOff
			}
			return route, "", nil, "", err
		}
	}
	base, token, cl := route.Base, route.Access, route.HTTP
	if cl == nil {
		cl = s.client()
	}
	if token == nil {
		return route, "", nil, "", metadata.ErrNoAccess
	}
	tok, err := token(ctx)
	if err != nil || tok == "" {
		return route, "", nil, "", metadata.ErrNoAccess
	}
	base = strings.TrimRight(base, "/")
	if base == "" {
		base = "https://api.themoviedb.org/3"
	}
	return route, base, cl, tok, nil
}

type tmdbDiscoverItem struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Name         string `json:"name"`
	ReleaseDate  string `json:"release_date"`
	FirstAirDate string `json:"first_air_date"`
	PosterPath   string `json:"poster_path"`
}

func (s *OutsideLists) fetchTMDBDiscoverItems(ctx context.Context, rule DiscoverRule, titleKind string, capItems int) ([]tmdbDiscoverItem, error) {
	route, base, cl, tok, err := s.tmdbAccess(ctx)
	if err != nil {
		return nil, err
	}
	path := "/discover/movie"
	if titleKind == "show" {
		path = "/discover/tv"
	}
	limit := rule.MaxItems
	if limit <= 0 || limit > maxDiscoverMaxItems {
		limit = defaultDiscoverMaxItems
	}
	if capItems > 0 && limit > capItems {
		limit = capItems
	}
	q := BuildDiscoverQuery(rule, titleKind, s.now())
	pages := (limit + 19) / 20
	if pages > maxPages {
		pages = maxPages
	}
	out := make([]tmdbDiscoverItem, 0, limit)
	for page := 1; page <= pages && len(out) < limit; page++ {
		q.Set("page", strconv.Itoa(page))
		var body struct {
			TotalPages int                `json:"total_pages"`
			Results    []tmdbDiscoverItem `json:"results"`
		}
		u := base + path + "?" + q.Encode()
		u, hdr := route.ListAuth(u, tok)
		if _, err := s.getWith(ctx, cl, "TMDB", base, u, hdr, &body); err != nil {
			return nil, err
		}
		for _, it := range body.Results {
			if it.ID <= 0 {
				continue
			}
			out = append(out, it)
			if len(out) >= limit {
				break
			}
		}
		if page >= body.TotalPages {
			break
		}
	}
	return out, nil
}

func (s *OutsideLists) fetchTMDBDiscover(ctx context.Context, ref, titleKind string) ([]entry, error) {
	rule, _, err := ParseDiscoverRule(ref)
	if err != nil {
		return nil, err
	}
	items, err := s.fetchTMDBDiscoverItems(ctx, rule, titleKind, 0)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(items))
	for _, it := range items {
		name := it.Title
		if titleKind == "show" {
			name = it.Name
		}
		out = append(out, entry{tmdb: strconv.FormatInt(it.ID, 10), name: name})
	}
	return out, nil
}

func (s *OutsideLists) previewDiscoverItems(ctx context.Context, rawRef, titleKind string) ([]DiscoverPreviewItem, error) {
	rule, _, err := ParseDiscoverRule(rawRef)
	if err != nil {
		return nil, err
	}
	if titleKind == "" {
		titleKind = "movie"
	}
	if titleKind != "movie" && titleKind != "show" {
		return nil, ErrTitleKind
	}
	items, err := s.fetchTMDBDiscoverItems(ctx, rule, titleKind, maxDiscoverPreviewItems)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []DiscoverPreviewItem{}, nil
	}
	db := s.Store.Read()
	out := make([]DiscoverPreviewItem, 0, len(items))
	for _, it := range items {
		tmdbID := strconv.FormatInt(it.ID, 10)
		name := it.Title
		date := it.ReleaseDate
		if titleKind == "show" {
			name = it.Name
			date = it.FirstAirDate
		}
		var year int
		if len(date) >= 4 {
			year, _ = strconv.Atoi(date[:4])
		}
		status := "would_add"
		ids := map[string]string{"tmdb": tmdbID}
		if titleKind == "show" {
			if id, err := library.ShowByIDs(ctx, db, ids); err == nil && id != 0 {
				status = "already"
			} else if on, err := library.ShowOnNeverAdd(ctx, db, ids); err == nil && on {
				status = "never_add"
			}
		} else {
			if id, err := library.TitleByTMDB(ctx, db, tmdbID); err == nil && id != 0 {
				status = "already"
			} else if on, err := library.OnNeverAdd(ctx, db, tmdbID); err == nil && on {
				status = "never_add"
			}
		}
		if status == "would_add" {
			var n int
			err := db.QueryRowContext(ctx, anyAskSQL+"json_extract(source_ids, '$.tmdb') = ? OR tmdb_id = ?)", titleKind, tmdbID, tmdbID).Scan(&n)
			if err == nil && n > 0 {
				status = "requested"
			}
		}
		out = append(out, DiscoverPreviewItem{
			TMDBID: tmdbID,
			Name:   name,
			Year:   year,
			Poster: it.PosterPath,
			Status: status,
		})
	}
	return out, nil
}

func (s *OutsideLists) fetchDiscoverOptions(ctx context.Context, titleKind, region string) ([]DiscoverGenre, []DiscoverProvider, error) {
	route, base, cl, tok, err := s.tmdbAccess(ctx)
	if err != nil {
		return nil, nil, err
	}
	p := "movie"
	if titleKind == "show" {
		p = "tv"
	}
	region = strings.ToUpper(strings.TrimSpace(region))
	if !discoverRegion.MatchString(region) {
		region = "US"
	}
	var gBody struct {
		Genres []DiscoverGenre `json:"genres"`
	}
	gu, gh := route.ListAuth(base+"/genre/"+p+"/list?language=en-US", tok)
	if _, err := s.getWith(ctx, cl, "TMDB", base, gu, gh, &gBody); err != nil {
		return nil, nil, err
	}
	var pBody struct {
		Results []struct {
			ProviderID   int    `json:"provider_id"`
			ProviderName string `json:"provider_name"`
			DisplayOrder int    `json:"display_priority"`
		} `json:"results"`
	}
	pu, ph := route.ListAuth(base+"/watch/providers/"+p+"?language=en-US&watch_region="+url.QueryEscape(region), tok)
	if _, err := s.getWith(ctx, cl, "TMDB", base, pu, ph, &pBody); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(pBody.Results, func(a, b struct {
		ProviderID   int    `json:"provider_id"`
		ProviderName string `json:"provider_name"`
		DisplayOrder int    `json:"display_priority"`
	}) int {
		if a.DisplayOrder != b.DisplayOrder {
			return a.DisplayOrder - b.DisplayOrder
		}
		return strings.Compare(a.ProviderName, b.ProviderName)
	})
	providers := make([]DiscoverProvider, 0, len(pBody.Results))
	for _, pr := range pBody.Results {
		if pr.ProviderID > 0 {
			providers = append(providers, DiscoverProvider{ID: pr.ProviderID, Name: pr.ProviderName})
		}
	}
	if gBody.Genres == nil {
		gBody.Genres = []DiscoverGenre{}
	}
	return gBody.Genres, providers, nil
}

func (h *OutsideListHandlers) previewDiscover(w http.ResponseWriter, r *http.Request) {
	if h.Lists == nil {
		webserver.Fail(w, http.StatusServiceUnavailable, "TMDB discover is unavailable")
		return
	}
	var body struct {
		TitleKind string          `json:"title_kind"`
		Ref       string          `json:"ref"`
		Rule      json.RawMessage `json:"rule"`
	}
	if !webserver.Decode(w, r, &body, `send {"title_kind": "movie" or "show", "ref": "<discover rule JSON>"}`) {
		return
	}
	raw := body.Ref
	if len(body.Rule) > 0 {
		raw = string(body.Rule)
	}
	items, err := h.Lists.previewDiscoverItems(r.Context(), raw, body.TitleKind)
	if err != nil {
		if errors.Is(err, ErrDiscoverRule) || errors.Is(err, ErrTitleKind) {
			webserver.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, ErrListsOff) || errors.Is(err, metadata.ErrNoAccess) {
			webserver.Fail(w, http.StatusConflict, err.Error())
			return
		}
		webserver.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *OutsideListHandlers) discoverOptions(w http.ResponseWriter, r *http.Request) {
	if h.Lists == nil {
		webserver.Fail(w, http.StatusServiceUnavailable, "TMDB discover is unavailable")
		return
	}
	kind := r.URL.Query().Get("title_kind")
	if kind == "" {
		kind = "movie"
	}
	if kind != "movie" && kind != "show" {
		webserver.Fail(w, http.StatusBadRequest, ErrTitleKind.Error())
		return
	}
	region := r.URL.Query().Get("region")
	genres, providers, err := h.Lists.fetchDiscoverOptions(r.Context(), kind, region)
	if err != nil {
		if errors.Is(err, ErrListsOff) || errors.Is(err, metadata.ErrNoAccess) {
			webserver.Fail(w, http.StatusConflict, err.Error())
			return
		}
		webserver.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"genres": genres, "providers": providers})
}
