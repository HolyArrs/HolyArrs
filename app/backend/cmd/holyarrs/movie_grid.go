package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/discover"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func (a *handlers) movieGrid(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key, values := range q {
		if len(values) != 1 || !slices.Contains([]string{"kind", "q", "sort", "dir", "offset", "limit", "view"}, key) {
			webserver.Fail(w, 400, "unsupported grid parameter")
			return
		}
	}
	if q.Get("kind") != "movie" || (q.Has("sort") && q.Get("sort") != "added") || (q.Has("dir") && q.Get("dir") != "desc") {
		webserver.Fail(w, 400, "expected Movies sorted by newest added")
		return
	}
	offset, limit := 0, 96
	var err error
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
	}
	if err != nil || offset < 0 {
		webserver.Fail(w, 400, "invalid offset")
		return
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
	}
	if err != nil || limit < 1 || limit > 100 {
		webserver.Fail(w, 400, "invalid limit")
		return
	}

	var movies []mediafiles.MovieGridKey
	lang := metadata.TextLanguage(r)
	if a.partIsOn(parts.Movies) || (a.s.Parts != nil && a.s.Parts.SafeMode) {
		if lang == "en" {
			movies, err = mediafiles.MovieGridKeys(r.Context(), a.s.Store)
		} else {
			var titles []mediafiles.Title
			titles, err = mediafiles.SearchTitlesOfKind(r.Context(), a.s.Store, "", "movie")
			if err == nil {
				fill := discover.TitleTextFiller(r, a.s.Metadata, titles)
				for _, t := range titles {
					v := TitleView{Name: t.Name, Kind: t.Kind, CustomName: t.CustomName != nil}
					fill(&v, t.TrustedTMDB())
					movies = append(movies, mediafiles.MovieGridKey{ID: t.ID, Name: v.Name, CreatedAt: t.CreatedAt, Rating: t.Rating, Year: t.Year})
				}
			}
		}
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	viewer := a.kidMax(r)
	movies = slices.DeleteFunc(movies, func(t mediafiles.MovieGridKey) bool { return !viewer.Allows("movie", t.Rating) })
	kindTotal := len(movies)
	query := q.Get("q")
	if utf8.RuneCountInString(query) > 256 {
		webserver.Fail(w, 400, mediafiles.ErrTitleSearchQuery.Error())
		return
	}
	query = strings.TrimSpace(query)
	if query != "" {
		ids, err := mediafiles.MovieGridSearchIDs(r.Context(), a.s.Store, query)
		if errors.Is(err, mediafiles.ErrTitleSearchQuery) {
			webserver.Fail(w, 400, err.Error())
			return
		}
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
		words := strings.Fields(strings.ToLower(query))
		movies = slices.DeleteFunc(movies, func(t mediafiles.MovieGridKey) bool {
			if ids[t.ID] {
				return false
			}
			name := strings.ToLower(t.Name)
			year := ""
			if t.Year != nil {
				year = strconv.Itoa(*t.Year)
			}
			for _, w := range words {
				if !strings.Contains(name, w) && w != year {
					return true
				}
			}
			return false
		})
	}
	for i := range movies {
		n := strings.ToLower(strings.TrimSpace(movies[i].Name))
		if pos := strings.IndexFunc(n, unicode.IsSpace); pos >= 0 && (n[:pos] == "the" || n[:pos] == "an" || n[:pos] == "a") {
			n = strings.TrimLeftFunc(n[pos:], unicode.IsSpace)
		}
		movies[i].Name = n
	}
	slices.SortFunc(movies, func(x, y mediafiles.MovieGridKey) int {
		if n := y.CreatedAt.Compare(x.CreatedAt); n != 0 {
			return n
		}
		if n := cmp.Compare(x.Name, y.Name); n != 0 {
			return n
		}
		return cmp.Compare(x.ID, y.ID)
	})
	h := sha256.New()
	var id [8]byte
	for _, t := range movies {
		binary.BigEndian.PutUint64(id[:], uint64(t.ID))
		h.Write(id[:])
	}
	who, _ := webserver.From(r.Context())
	view := webserver.TagFor(query, hex.EncodeToString(h.Sum(nil)), strconv.FormatInt(who.UserID, 10), who.Role, strconv.FormatInt(who.KeyID, 10), strconv.FormatBool(who.Has(webserver.PermManageLibrary)), strconv.FormatBool(who.Has(webserver.PermApprove)), lang, viewer.Max, strings.Join(viewer.Hidden, ","))
	if q.Has("view") && q.Get("view") != view {
		webserver.Fail(w, 409, "grid order changed")
		return
	}
	start := min(offset, len(movies))
	page := movies[start : start+min(limit, len(movies)-start)]
	rows := []gridTitle{}
	if len(page) > 0 {
		ids := make([]int64, len(page))
		for i, t := range page {
			ids[i] = t.ID
		}
		titles, err := mediafiles.MoviesByOrderedIDs(r.Context(), a.s.Store, ids)
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
		if len(titles) != len(page) {
			webserver.Fail(w, 409, "grid order changed")
			return
		}
		_, rows, err = a.buildTitleRows(r, titles, mediafiles.SelectTitleIDs(titles), "movie", true)
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	webserver.WriteTaggedJSON(w, r, map[string]any{"entries": rows, "offset": offset, "limit": limit, "entry_total": len(movies), "matched_titles": len(movies), "kind_total": kindTotal, "view": view})
}
