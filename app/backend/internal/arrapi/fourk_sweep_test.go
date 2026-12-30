package arrapi

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// getRoutes reads every GET route out of the package's own source, so a route
// added later is swept too.
func getRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`HandleFunc\("GET /([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// Every GET route of a 4K address is called with a Library that also holds a
// movie, a show and files with no 4K copy. None of them may show in an answer.
func TestFourKSweep(t *testing.T) {
	r := newFourKRig(t)
	show := r.exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, year, source_ids, metadata_source, why_added, state, keep_up_to_date)
		VALUES (?, '{}', ?, '{}', 'show', 'Plain Show', 'plain show', 2020, '{"tvdb":"56"}', 'tvdb', 'import', 'active', 1)`, pinStamp, pinStamp)
	part := r.exec(`INSERT INTO parts (created_at, created_by, updated_at, updated_by, title_id, kind, number, name, keep_up_to_date) VALUES (?, '{}', ?, '{}', ?, 'season', 1, 'Season 1', 1)`, pinStamp, pinStamp, show)
	ver := r.exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main)
		SELECT created_at, '{}', updated_at, '{}', ?, 'Main', pick_rules_id, library_folder_id, 'Plain Show', 1 FROM versions WHERE id = ?`, show, r.lib.mainVer)
	var items, slots []int64
	for e := 1; e <= 2; e++ {
		it := r.exec(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, part_id, kind, numbers, name, air_date, keep_up_to_date)
			VALUES (?, '{}', ?, '{}', ?, ?, 'episode', json_object('season', 1, 'episode', ?), 'Plain Episode', '2025-01-06T02:00:00Z', 1)`, pinStamp, pinStamp, show, part, e)
		items = append(items, it)
		slots = append(slots, r.exec("INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state) VALUES (?, '{}', ?, '{}', ?, ?, 'wanted')", pinStamp, pinStamp, it, ver))
	}
	epFile := r.file(ver, "Plain Show/Season 1/plain.mkv", slots[0])
	var movieSlot int64
	if err := r.st.Read().QueryRow("SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ?", r.plain).Scan(&movieSlot); err != nil {
		t.Fatal(err)
	}
	r.exec("UPDATE titles SET digital_date = '2025-01-06T00:00:00Z' WHERE kind = 'movie'")
	r.exec("UPDATE items SET air_timed = 1 WHERE kind = 'episode'")
	r.exec("UPDATE slots SET state = 'better_wanted' WHERE id IN (?, ?)", movieSlot, slots[0])
	r.exec("INSERT INTO compat_title_tags (tag_id, title_id) VALUES (?, ?), (?, ?)", r.lib.tag, r.plain, r.lib.tag, show)
	src := r.exec(`INSERT INTO sources (created_at, created_by, updated_at, updated_by, name, protocol, format, url, state) VALUES (?, '{}', ?, '{}', 'Site', 'torrent', 'torznab', 'http://x', 'disabled')`, pinStamp, pinStamp)
	client := r.exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url) VALUES (?, '{}', ?, '{}', 'qb', 'qbittorrent', 'torrent', 'http://x')`, pinStamp, pinStamp)
	for _, x := range []struct {
		name        string
		title, slot int64
	}{{"Plain.Movie", r.plain, movieSlot}, {"Plain.Show", show, slots[0]}, {"Main.Copy.Movie", r.lib.movie, r.lib.slots["movie"]}, {"Main.Copy.Show", r.lib.show, r.lib.slots["e1"]}} {
		on := "[" + itoa(x.slot) + "]"
		rel := r.exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, size, matched_slot_ids, found_by, state)
			VALUES (?, '{}', ?, '{}', ?, ?, 'x', 'torrent', 7000, ?, 'hand_search', 'turned_down')`, pinStamp, pinStamp, src, x.name, on)
		dl := r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, release_id, slot_ids, external_id, progress, state, started_by)
			VALUES (?, '{}', ?, '{}', ?, ?, ?, ?, 0.5, 'downloading', '{}')`, pinStamp, pinStamp, client, rel, on, x.name)
		r.exec(`INSERT INTO jobs (created_at, created_by, updated_at, updated_by, kind, state, subject, params, run_after, dedupe_key, asked_by)
			VALUES (?, '{}', ?, '{}', 'search_slot', 'queued', ?, '{}', ?, ?, '{}')`, pinStamp, pinStamp, `{"type":"slot","id":`+itoa(x.slot)+`}`, pinStamp, x.name)
		if err := r.st.AddEvent(t.Context(), &database.Event{At: pinClock, Kind: "download_sent", TitleID: &x.title, SlotID: &x.slot, DownloadID: &dl, Actor: domain.System, Summary: x.name}); err != nil {
			t.Fatal(err)
		}
	}
	d := Deps{Store: r.st, Library: &library.Service{Store: r.st}, Search: &sources.Searcher{Store: r.st}, Now: func() time.Time { return pinClock }}
	r.rad, r.son = Radarr(d), Sonarr(d)

	ids := []int64{r.plain, show, r.plainFile, epFile, items[0], r.hdFile, r.episodeHD, r.lib.movie, r.lib.show, r.movieFile4k, r.episodeFile4k, r.episode1}
	common := "start=2025-01-05&end=2025-01-08&unmonitored=true&pageSize=100&includeSeries=true&includeMovie=true&includeEpisode=true&includeEpisodeFile=true&includeUnknownMovieItems=true&includeUnknownSeriesItems=true"
	queries := []string{common, common + "&monitored=false", common + "&title=Plain.Movie.2020.1080p.WEB-DL.x264-GRP", common + "&title=Plain.Show.S01E01.1080p.WEB-DL.x264-GRP"}
	for _, id := range []int64{r.plain, show, r.lib.movie, r.lib.show} {
		queries = append(queries, common+"&movieId="+itoa(id)+"&seriesId="+itoa(id)+"&tmdbId=55&tvdbId=56")
	}
	queries = append(queries, common+"&episodeIds="+itoa(items[0])+"&episodeFileIds="+itoa(epFile)+"&movieFileIds="+itoa(r.plainFile))
	// A name, a path or a number that only another copy has.
	bad := regexp.MustCompile(`(?i)plain[ .](movie|show|episode)|plain\.mkv|main\.copy|/hd\.mkv|Lab Show/|Lab Movie \(2024\)["/]|"(movieId|seriesId)":(` + itoa(r.plain) + `|` + itoa(show) + `)\b|"(movieIds|seriesIds)":\[[^\]]*\b(` + itoa(r.plain) + `|` + itoa(show) + `)\b`)
	// A parse repeats the name it was asked about, so there only a title counts.
	tells := func(route, body string) string {
		if route == "parse" {
			return regexp.MustCompile(`"(movie|series)":\{`).FindString(body)
		}
		return bad.FindString(body)
	}
	found := map[string]bool{}    // routes that tell of the main copies on the main address
	answered := map[string]bool{} // routes a 4K address answers
	for _, route := range getRoutes(t) {
		if route == "release" || strings.Contains(route, "lookup") {
			continue // refused on a 4K address; the lookups ask the details server
		}
		paths := []string{route}
		if strings.Contains(route, "{id}") {
			paths = nil
			for _, id := range ids {
				paths = append(paths, strings.ReplaceAll(strings.ReplaceAll(route, "{id}", itoa(id)), "{file}", "poster.jpg"))
			}
		}
		for _, side := range []string{"radarr", "sonarr"} {
			for _, p := range paths {
				for _, q := range queries {
					st4, b4 := r.at(side+"4k", "GET", p+"?"+q, "")
					st, b := r.at(side, "GET", p+"?"+q, "")
					if st4 >= 500 && st < 500 {
						t.Errorf("GET /%s4k %s?%s: %d %s", side, p, strings.TrimPrefix(q, common), st4, b4)
					}
					if st4 == 200 {
						answered[side+" "+route] = true
						// A tag, a rule or a setting may share a number with a title or file; its answer still holds none of these.
						if m := tells(route, b4); m != "" {
							t.Errorf("GET /%s4k %s?%s tells of another copy: %q", side, p, strings.TrimPrefix(q, common), m)
						}
					}
					if st == 200 && tells(route, b) != "" {
						found[side+" "+route] = true
					}
				}
			}
		}
	}
	// The sweep is worth something only if the same calls do show them on the main address.
	for _, want := range []string{"radarr movie", "radarr movie/{id}", "radarr moviefile", "radarr moviefile/{id}", "radarr calendar", "radarr queue", "radarr queue/details", "radarr history", "radarr history/movie",
		"radarr wanted/cutoff", "radarr blocklist", "radarr command", "radarr parse", "radarr tag/detail", "sonarr series", "sonarr series/{id}", "sonarr episode", "sonarr episode/{id}", "sonarr episodefile", "sonarr episodefile/{id}",
		"sonarr calendar", "sonarr queue", "sonarr queue/details", "sonarr history", "sonarr history/series", "sonarr wanted/missing", "sonarr wanted/cutoff", "sonarr blocklist", "sonarr command", "sonarr parse", "sonarr tag/detail"} {
		if !found[want] {
			t.Errorf("the main address does not tell of the main copies at %s, so the sweep proves nothing there", want)
		}
		if !answered[want] {
			t.Errorf("the 4K address never answers %s", want)
		}
	}
}
