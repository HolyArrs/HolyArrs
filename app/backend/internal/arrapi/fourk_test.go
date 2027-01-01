package arrapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// fourKRig is the file rig with a 4K copy of the lab movie and the lab show,
// each copy with a file of its own, and a second movie without a 4K copy.
type fourKRig struct {
	*fileRig
	movie4k, slot4k            int64 // the movie's 4K Version and its Slot
	hdFile, movieFile4k        int64
	episodeHD, episodeFile4k   int64
	plain, plainFile, episode1 int64
}

func newFourKRig(t *testing.T) *fourKRig {
	r := &fourKRig{fileRig: newFileRig(t)}
	r.exec("UPDATE versions SET four_k = 1 WHERE id = ?", r.lib.wideVer)
	copyOf := func(title int64, label, folder string, main, fourK int) int64 {
		return r.exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, four_k)
			SELECT created_at, '{}', updated_at, '{}', ?, ?, pick_rules_id, library_folder_id, ?, ?, ? FROM versions WHERE id = ?`, title, label, folder, main, fourK, r.lib.movieVer)
	}
	slot := func(item, version int64) int64 {
		return r.exec("INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state) VALUES (?, '{}', ?, '{}', ?, ?, 'wanted')", pinStamp, pinStamp, item, version)
	}
	item := func(slot int64) (id int64) {
		if err := r.st.Read().QueryRow("SELECT item_id FROM slots WHERE id = ?", slot).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	r.movie4k = copyOf(r.lib.movie, "4K", "Lab Movie (2024) 4K", 0, 1)
	r.slot4k = slot(item(r.lib.slots["movie"]), r.movie4k)
	r.hdFile = r.file(r.lib.movieVer, "Lab Movie (2024)/hd.mkv", r.lib.slots["movie"])
	r.movieFile4k = r.file(r.movie4k, "Lab Movie (2024) 4K/uhd.mkv", r.slot4k)
	r.episodeHD = r.file(r.lib.mainVer, "Lab Show/Season 1/e1.mkv", r.lib.slots["e1"])
	r.episodeFile4k = r.file(r.lib.wideVer, "Lab Show 4K/Season 1/e1.mkv", r.lib.slots["4k1"])
	r.episode1 = item(r.lib.slots["e1"])

	r.plain = r.exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, year, source_ids, metadata_source, why_added, state, keep_up_to_date)
		VALUES (?, '{}', ?, '{}', 'movie', 'Plain Movie', 'plain movie', 2020, '{"tmdb":"55"}', 'tmdb', 'import', 'active', 1)`, pinStamp, pinStamp)
	pv := copyOf(r.plain, "Main", "Plain Movie (2020)", 1, 0)
	pi := r.exec("INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind) VALUES (?, '{}', ?, '{}', ?, 'movie')", pinStamp, pinStamp, r.plain)
	r.plainFile = r.file(pv, "Plain Movie (2020)/plain.mkv", slot(pi, pv))
	return r
}

// shown is what the tests read of a movie, a show or an episode.
type shown struct {
	ID, MovieFileID, EpisodeFileID int64
	Path                           string
	HasFile, Monitored             bool
	Statistics                     struct{ EpisodeFileCount int }
}

// at calls an address the way the server hands it on: "radarr4k" and
// "sonarr4k" pass fourKAddress first, like the others.
func (r *fourKRig) at(address, method, path, body string) (int, string) {
	r.t.Helper()
	req := httptest.NewRequest(method, "/"+address+"/api/v3/"+path, strings.NewReader(body))
	req, _ = fourKAddress(req.WithContext(webserver.ContextWith(req.Context(), r.caller)))
	rec := httptest.NewRecorder()
	srv := r.rad
	if strings.HasPrefix(address, "sonarr") {
		srv = r.son
	}
	srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (r *fourKRig) get(address, path string, into any) {
	r.t.Helper()
	st, b := r.at(address, "GET", path, "")
	if st != 200 {
		r.t.Fatalf("GET /%s %s: %d %s", address, path, st, b)
	}
	if err := json.Unmarshal([]byte(b), into); err != nil {
		r.t.Fatalf("GET /%s %s: %v in %s", address, path, err, b)
	}
}

// /radarr4k lists only the movies with a 4K copy, each with that copy's file
// and folder; /radarr answers as before.
func TestFourKMovies(t *testing.T) {
	r := newFourKRig(t)
	var ms []shown
	r.get("radarr4k", "movie", &ms)
	if len(ms) != 1 || ms[0].ID != r.lib.movie || ms[0].MovieFileID != r.movieFile4k || !strings.HasSuffix(ms[0].Path, "Lab Movie (2024) 4K") || !ms[0].HasFile || !ms[0].Monitored {
		t.Fatalf("the 4K list: %+v", ms)
	}
	r.get("radarr", "movie", &ms)
	if len(ms) != 2 || ms[0].MovieFileID != r.hdFile || ms[1].MovieFileID != r.plainFile {
		t.Fatalf("the main list: %+v", ms)
	}
	var fs []shown
	r.get("radarr4k", "moviefile?movieId="+itoa(r.lib.movie), &fs)
	if len(fs) != 1 || fs[0].ID != r.movieFile4k {
		t.Fatalf("the 4K movie's files: %+v", fs)
	}
	for _, p := range []string{"movie/" + itoa(r.plain), "moviefile/" + itoa(r.hdFile), "moviefile/" + itoa(r.plainFile), "history/movie?movieId=" + itoa(r.plain)} {
		if st, b := r.at("radarr4k", "GET", p, ""); st != 404 {
			t.Errorf("GET /radarr4k %s: %d %s", p, st, b)
		}
	}
}

// /sonarr4k answers the 4K copy's episode files, and counts only those.
func TestFourKShows(t *testing.T) {
	r := newFourKRig(t)
	for _, c := range []struct {
		address, folder string
		file, other     int64
	}{{"sonarr4k", "Lab Show 4K", r.episodeFile4k, r.episodeHD}, {"sonarr", "Lab Show", r.episodeHD, r.episodeFile4k}} {
		var ss []shown
		r.get(c.address, "series", &ss)
		if len(ss) != 1 || !strings.HasSuffix(ss[0].Path, c.folder) || ss[0].Statistics.EpisodeFileCount != 1 {
			t.Fatalf("/%s series: %+v", c.address, ss)
		}
		var es []shown
		r.get(c.address, "episode?seriesId="+itoa(r.lib.show), &es)
		if len(es) != 3 || es[0].EpisodeFileID != c.file || es[1].HasFile || es[2].HasFile {
			t.Fatalf("/%s episodes: %+v", c.address, es)
		}
		if st, b := r.at(c.address, "GET", "episodefile/"+itoa(c.file), ""); st != 200 || !strings.Contains(b, c.folder) {
			t.Errorf("/%s its own file: %d %s", c.address, st, b)
		}
		if st, _ := r.at(c.address, "GET", "episodefile/"+itoa(c.other), ""); st != 404 {
			t.Errorf("/%s the other copy's file: %d", c.address, st)
		}
	}
	// A show whose 4K copy is gone is not on the 4K address at all.
	r.exec("UPDATE versions SET four_k = 0 WHERE id = ?", r.lib.wideVer)
	var ss []shown
	if r.get("sonarr4k", "series", &ss); len(ss) != 0 {
		t.Errorf("no 4K copy: %+v", ss)
	}
	if st, _ := r.at("sonarr4k", "GET", "episode?seriesId="+itoa(r.lib.show), ""); st != 404 {
		t.Errorf("episodes of a show with no 4K copy: %d", st)
	}
	if st, _ := r.at("sonarr4k", "GET", "episode/"+itoa(r.episode1), ""); st != 404 {
		t.Errorf("an episode with no 4K copy: %d", st)
	}
}

// Monitored and the missing lists follow the 4K copy's own choice.
func TestFourKKeptAndMissing(t *testing.T) {
	r := newFourKRig(t)
	total := func(address, path string) int {
		var p struct{ TotalRecords int }
		r.get(address, path, &p)
		return p.TotalRecords
	}
	if n := total("radarr4k", "wanted/missing"); n != 0 {
		t.Fatalf("nothing is missing yet: %d", n)
	}
	r.exec("UPDATE slots SET file_id = NULL, state = 'wanted' WHERE id IN (?, ?)", r.slot4k, r.lib.slots["4k1"])
	if a, b := total("radarr4k", "wanted/missing"), total("radarr", "wanted/missing"); a != 1 || b != 0 {
		t.Errorf("missing movies: %d on 4K, %d on main", a, b)
	}
	if a, b := total("sonarr4k", "wanted/missing"), total("sonarr", "wanted/missing"); a != 1 || b != 2 {
		t.Errorf("missing episodes: %d on 4K, %d on main", a, b)
	}
	r.exec("UPDATE slots SET state = 'better_wanted' WHERE id = ?", r.slot4k)
	if a, b := total("radarr4k", "wanted/cutoff"), total("radarr", "wanted/cutoff"); a != 1 || b != 0 {
		t.Errorf("upgrades: %d on 4K, %d on main", a, b)
	}
	// The 4K copies switched off; one episode still asked for in 4K.
	r.exec("UPDATE versions SET keep_up_to_date = 0 WHERE four_k = 1")
	r.exec("UPDATE slots SET keep_up_to_date = 1 WHERE id = ?", r.lib.slots["4k1"])
	if a, b := total("radarr4k", "wanted/missing"), total("sonarr4k", "wanted/missing"); a != 0 || b != 1 {
		t.Errorf("switched off: %d movies, %d episodes", a, b)
	}
	checkOff := func(when string, want [6]int) {
		t.Helper()
		got := [6]int{total("radarr4k", "wanted/missing"), total("radarr4k", "wanted/missing?monitored=false"), total("sonarr4k", "wanted/missing"),
			total("sonarr4k", "wanted/missing?monitored=false"), total("radarr4k", "wanted/cutoff"), total("radarr4k", "wanted/cutoff?monitored=false")}
		if got != want {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	checkOff("4K off, one episode on by hand", [6]int{0, 1, 1, 0, 0, 1})
	r.exec("UPDATE versions SET keep_up_to_date = 1 WHERE four_k = 1")
	r.exec("UPDATE slots SET keep_up_to_date = 0 WHERE id = ?", r.lib.slots["4k1"])
	checkOff("4K on, one episode off by hand", [6]int{1, 0, 0, 1, 1, 0})
	r.exec("UPDATE versions SET keep_up_to_date = 0 WHERE four_k = 1")
	r.exec("UPDATE slots SET keep_up_to_date = 1 WHERE id = ?", r.lib.slots["4k1"])
	var m shown
	if r.get("radarr4k", "movie/"+itoa(r.lib.movie), &m); m.Monitored {
		t.Error("the 4K copy is off but reads monitored")
	}
	if r.get("radarr", "movie/"+itoa(r.lib.movie), &m); !m.Monitored {
		t.Error("the main copy changed")
	}
	var es []shown
	if r.get("sonarr4k", "episode?seriesId="+itoa(r.lib.show), &es); !es[0].Monitored || es[1].Monitored {
		t.Errorf("episodes kept in 4K: %+v", es)
	}
}

// History and the queue tell of the 4K copy's downloads only.
func TestFourKHistoryAndQueue(t *testing.T) {
	r := newFourKRig(t)
	hd, uhd := r.lib.slots["movie"], r.slot4k
	for _, s := range []*int64{&hd, &uhd, nil} {
		if err := r.st.AddEvent(t.Context(), &database.Event{At: pinClock, Kind: "download_sent", TitleID: &r.lib.movie, SlotID: s, Actor: domain.System, Summary: "sent"}); err != nil {
			t.Fatal(err)
		}
	}
	var p struct{ TotalRecords int }
	if r.get("radarr4k", "history", &p); p.TotalRecords != 1 {
		t.Errorf("4K history: %d rows", p.TotalRecords)
	}
	if r.get("radarr", "history", &p); p.TotalRecords != 3 {
		t.Errorf("main history: %d rows", p.TotalRecords)
	}
	var rows []struct{ MovieID int64 }
	if r.get("radarr4k", "history/movie?movieId="+itoa(r.lib.movie), &rows); len(rows) != 1 {
		t.Errorf("4K movie history: %+v", rows)
	}
	h := &handler{Deps: Deps{Store: r.st}, side: "radarr", which: mediafiles.FourKCopy}
	if got, err := h.slotsHere(t.Context(), []int64{hd, uhd, r.lib.slots["e1"]}); err != nil || len(got) != 1 || got[0] != uhd {
		t.Errorf("the queue's Slots on the 4K address: %v %v", got, err)
	}
}

// No call on a 4K address changes anything, even with file deletes switched
// on: both copies, their files and their settings stay.
func TestFourKChangesNothing(t *testing.T) {
	r := newFourKRig(t)
	r.on = true
	id, show, ep := itoa(r.lib.movie), itoa(r.lib.show), itoa(r.episode1)
	for _, c := range [][4]string{
		{"radarr4k", "DELETE", "movie/" + id + "?deleteFiles=true", ""},
		{"radarr4k", "DELETE", "MOVIE/" + id + "/?deleteFiles=true", ""},
		{"radarr4k", "DELETE", "moviefile/" + itoa(r.movieFile4k), ""},
		{"radarr4k", "DELETE", "movie/editor", `{"movieIds":[` + id + `],"deleteFiles":true}`},
		{"radarr4k", "PUT", "movie/" + id, `{"id":` + id + `,"monitored":false}`},
		{"radarr4k", "PUT", "movie/editor", `{"movieIds":[` + id + `],"monitored":false}`},
		{"radarr4k", "POST", "movie", `{"tmdbId":1}`},
		{"radarr4k", "POST", "tag", `{"label":"x"}`},
		{"radarr4k", "POST", "qualityprofile", `{}`},
		{"radarr4k", "POST", "notification", `{}`},
		{"radarr4k", "POST", "release", `{}`},
		{"radarr4k", "GET", "release?movieId=" + id, ""},
		{"radarr4k", "POST", "command", `{"name":"MoviesSearch","movieIds":[` + id + `]}`},
		{"radarr4k", "PATCH", "movie/" + id, `{}`},
		{"sonarr4k", "DELETE", "series/" + show + "?deleteFiles=true", ""},
		{"sonarr4k", "DELETE", "episodefile/" + itoa(r.episodeFile4k), ""},
		{"sonarr4k", "PUT", "episode/monitor", `{"episodeIds":[` + ep + `],"monitored":false}`},
		{"sonarr4k", "POST", "seasonpass", `{}`},
		{"sonarr4k", "POST", "command", `{"name":"SeriesSearch","seriesId":` + show + `}`},
		{"sonarr4k", "POST", "command", `{"name":"MissingEpisodeSearch"}`},
	} {
		if st, b := r.at(c[0], c[1], c[2], c[3]); st != 405 || !strings.Contains(b, "only reads") {
			t.Errorf("%s /%s %s: %d %s", c[1], c[0], c[2], st, b)
		}
	}
	for v, rel := range map[int64]string{r.lib.movieVer: "Lab Movie (2024)/hd.mkv", r.movie4k: "Lab Movie (2024) 4K/uhd.mkv",
		r.lib.mainVer: "Lab Show/Season 1/e1.mkv", r.lib.wideVer: "Lab Show 4K/Season 1/e1.mkv"} {
		if !r.onDisk(v, rel) {
			t.Errorf("%s is gone", rel)
		}
	}
	var n int
	if err := r.st.Read().QueryRow("SELECT count(*) FROM titles WHERE state = 'active' AND keep_up_to_date = 1").Scan(&n); err != nil || n != 3 {
		t.Errorf("titles left as they were: %d %v", n, err)
	}
}

// Only the two 4K prefixes are rewritten, and only as whole path parts.
func TestFourKAddress(t *testing.T) {
	for in, want := range map[string]string{
		"/radarr4k/api/v3/movie": "/radarr/api/v3/movie", "/sonarr4k/ping": "/sonarr/ping",
		"/radarr/api/v3/movie": "", "/radarr4k": "", "/radarr4kx/api": "", "/lidarr4k/api": "", "/x/radarr4k/api": "",
	} {
		r := httptest.NewRequest("GET", in+"?apikey=k", nil)
		got, clean := fourKAddress(r)
		marked, _ := got.Context().Value(fourKMark{}).(bool)
		if !clean {
			t.Errorf("%s reads as untidy", in)
		}
		if want == "" {
			if marked || got.URL.Path != in {
				t.Errorf("%s became %s, marked %v", in, got.URL.Path, marked)
			}
			continue
		}
		if !marked || got.URL.Path != want || got.URL.RawQuery != "apikey=k" || r.URL.Path != in {
			t.Errorf("%s became %s, marked %v; the request it came from has %s", in, got.URL.Path, marked, r.URL.Path)
		}
	}
}

// A 4K address with a doubled slash or a dot part is told apart, so the mux
// never redirects it to the main address.
func TestFourKUntidyAddress(t *testing.T) {
	for _, in := range []string{"/radarr4k//api/v3/movie", "/sonarr4k/api/v3//series", "/radarr4k/./api/v3/movie", "/radarr4k/x/../api/v3/movie"} {
		if _, clean := fourKAddress(httptest.NewRequest("GET", in, nil)); clean {
			t.Errorf("%s reads as tidy", in)
		}
	}
	if _, clean := fourKAddress(httptest.NewRequest("GET", "/sonarr4k/api/v3/series/", nil)); !clean {
		t.Error("a closing slash reads as untidy")
	}
}

// A release name read on a 4K address names only a title with a 4K copy, and
// answers with that copy's file.
func TestFourKParse(t *testing.T) {
	r := newFourKRig(t)
	var p struct {
		Movie, Series *shown
		Episodes      []shown
	}
	parse := func(address, name string) {
		t.Helper()
		p.Movie, p.Series, p.Episodes = nil, nil, nil
		r.get(address, "parse?title="+name, &p)
	}
	for address, file := range map[string]int64{"radarr4k": r.movieFile4k, "radarr": r.hdFile} {
		if parse(address, "Lab.Movie.2024.2160p.WEB-DL.x265-GRP"); p.Movie == nil || p.Movie.MovieFileID != file {
			t.Errorf("/%s: %+v, want file %d", address, p.Movie, file)
		}
	}
	if parse("radarr4k", "Plain.Movie.2020.1080p.WEB-DL.x264-GRP"); p.Movie != nil {
		t.Errorf("a movie with no 4K copy: %+v", p.Movie)
	}
	if parse("radarr", "Plain.Movie.2020.1080p.WEB-DL.x264-GRP"); p.Movie == nil {
		t.Error("the main address does not know the movie")
	}
	for address, file := range map[string]int64{"sonarr4k": r.episodeFile4k, "sonarr": r.episodeHD} {
		if parse(address, "Lab.Show.S01E01.2160p.WEB-DL.x265-GRP"); p.Series == nil || len(p.Episodes) != 1 || p.Episodes[0].EpisodeFileID != file {
			t.Errorf("/%s: %+v %+v, want file %d", address, p.Series, p.Episodes, file)
		}
	}
	r.exec("UPDATE versions SET four_k = 0 WHERE id = ?", r.lib.wideVer)
	if parse("sonarr4k", "Lab.Show.S01E01.2160p.WEB-DL.x265-GRP"); p.Series != nil || len(p.Episodes) != 0 {
		t.Errorf("a show with no 4K copy: %+v %+v", p.Series, p.Episodes)
	}
}

// A 4K file that is gone from the disk is missing on the 4K address alone.
func TestFourKFileGone(t *testing.T) {
	r := newFourKRig(t)
	r.exec("UPDATE files SET state = 'missing' WHERE id IN (?, ?)", r.movieFile4k, r.episodeFile4k)
	for address, has := range map[string]bool{"radarr4k": false, "radarr": true} {
		var m shown
		if r.get(address, "movie/"+itoa(r.lib.movie), &m); m.HasFile != has {
			t.Errorf("/%s movie has a file: %v", address, m.HasFile)
		}
	}
	for address, has := range map[string]bool{"sonarr4k": false, "sonarr": true} {
		var es []shown
		if r.get(address, "episode?seriesId="+itoa(r.lib.show), &es); len(es) != 3 || es[0].HasFile != has {
			t.Errorf("/%s episodes: %+v", address, es)
		}
	}
}

// The queue, the running searches and the blocklist tell of the 4K copy only.
func TestFourKQueueSearchesAndBlocklist(t *testing.T) {
	r := newFourKRig(t)
	src := r.exec(`INSERT INTO sources (created_at, created_by, updated_at, updated_by, name, protocol, format, url, state) VALUES (?, '{}', ?, '{}', 'Site', 'torrent', 'torznab', 'http://x', 'disabled')`, pinStamp, pinStamp)
	client := r.exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url) VALUES (?, '{}', ?, '{}', 'qb', 'qbittorrent', 'torrent', 'http://x')`, pinStamp, pinStamp)
	for name, slot := range map[string]int64{"hd": r.lib.slots["movie"], "uhd": r.slot4k, "ehd": r.lib.slots["e1"], "euhd": r.lib.slots["4k1"]} {
		slots := "[" + itoa(slot) + "]"
		r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, slot_ids, external_id, progress, state, started_by)
			VALUES (?, '{}', ?, '{}', ?, ?, ?, 0.5, 'downloading', '{}')`, pinStamp, pinStamp, client, slots, name)
		r.exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, size, matched_slot_ids, found_by, state)
			VALUES (?, '{}', ?, '{}', ?, ?, 'x', 'torrent', 7000, ?, 'hand_search', 'turned_down')`, pinStamp, pinStamp, src, "blocked-"+name, slots)
		r.exec(`INSERT INTO jobs (created_at, created_by, updated_at, updated_by, kind, state, subject, params, run_after, dedupe_key, asked_by)
			VALUES (?, '{}', ?, '{}', 'search_slot', 'queued', ?, '{}', ?, ?, '{}')`, pinStamp, pinStamp, `{"type":"slot","id":`+itoa(slot)+`}`, pinStamp, name)
	}
	d := Deps{Store: r.st, Search: &sources.Searcher{Store: r.st}}
	r.rad, r.son = Radarr(d), Sonarr(d)
	for address, own := range map[string]string{"radarr": "hd", "radarr4k": "uhd", "sonarr": "ehd", "sonarr4k": "euhd"} {
		// The main address lists these for every copy, as before.
		want := map[bool]int{true: 1, false: 2}[strings.HasSuffix(address, "4k")]
		var q struct{ Records []struct{ DownloadID string } }
		r.get(address, "queue", &q)
		queued := map[string]bool{}
		for _, x := range q.Records {
			queued[strings.ToLower(x.DownloadID)] = true
		}
		if len(queued) != want || !queued[own] {
			t.Errorf("/%s queue: %+v", address, q.Records)
		}
		var cs []struct{ Name string }
		if r.get(address, "command", &cs); len(cs) != want {
			t.Errorf("/%s searches: %+v", address, cs)
		}
		var b struct {
			Records []struct{ SourceTitle string }
		}
		r.get(address, "blocklist", &b)
		names := map[string]bool{}
		for _, x := range b.Records {
			names[x.SourceTitle] = true
		}
		if len(names) != want || !names["blocked-"+own] {
			t.Errorf("/%s blocklist: %+v", address, b.Records)
		}
	}
}

// The calendar, the upgrades list and a show's own flags follow the 4K copy's
// choice, not the title's.
func TestFourKCalendarFollowsTheCopy(t *testing.T) {
	r := newFourKRig(t)
	r.exec("UPDATE titles SET digital_date = '2025-01-06T00:00:00Z' WHERE id = ?", r.lib.movie)
	r.exec("UPDATE items SET air_timed = 1 WHERE kind = 'episode'")
	r.exec("UPDATE slots SET state = 'better_wanted' WHERE id IN (?, ?)", r.slot4k, r.lib.slots["movie"])
	const day = "calendar?start=2025-01-05&end=2025-01-08"
	count := func(address, path string) int {
		t.Helper()
		var l []shown
		r.get(address, path, &l)
		return len(l)
	}
	upgrades := func(address string) int {
		t.Helper()
		var p struct{ TotalRecords int }
		r.get(address, "wanted/cutoff", &p)
		return p.TotalRecords
	}
	check := func(when string, movies4k, movies, episodes4k, episodes, better4k, better int) {
		t.Helper()
		got := [6]int{count("radarr4k", day), count("radarr", day), count("sonarr4k", day), count("sonarr", day), upgrades("radarr4k"), upgrades("radarr")}
		if want := [6]int{movies4k, movies, episodes4k, episodes, better4k, better}; got != want {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	check("both kept", 1, 1, 1, 3, 1, 1)
	r.exec("UPDATE versions SET keep_up_to_date = 0 WHERE four_k = 1")
	check("4K off", 0, 1, 0, 3, 0, 1)
	if n := count("radarr4k", day+"&unmonitored=true"); n != 1 {
		t.Errorf("4K off, asked for all: %d", n)
	}
	type show struct {
		Monitored bool
		Seasons   []struct{ Monitored bool }
	}
	for address, on := range map[string]bool{"sonarr4k": false, "sonarr": true} {
		var s show
		if r.get(address, "series/"+itoa(r.lib.show), &s); s.Monitored != on || len(s.Seasons) != 1 || s.Seasons[0].Monitored != on {
			t.Errorf("/%s show with 4K off: %+v", address, s)
		}
	}
	r.exec("UPDATE slots SET keep_up_to_date = 1 WHERE id IN (?, ?)", r.slot4k, r.lib.slots["4k1"])
	check("4K off, but asked for one by one", 1, 1, 1, 3, 1, 1)
	r.exec("UPDATE items SET keep_up_to_date = 0")
	check("only 4K wants them", 1, 1, 1, 0, 1, 1)
	// A title that is off wants nothing, whatever its 4K copy says.
	r.exec("UPDATE titles SET keep_up_to_date = 0")
	check("titles off", 0, 0, 0, 0, 0, 0)
	r.exec("UPDATE slots SET file_id = NULL, state = 'wanted'")
	r.exec("UPDATE items SET keep_up_to_date = 1")
	r.exec("UPDATE versions SET keep_up_to_date = 1")
	for _, address := range []string{"radarr4k", "sonarr4k"} {
		var p struct{ TotalRecords int }
		if r.get(address, "wanted/missing", &p); p.TotalRecords != 0 || count(address, day) != 0 {
			t.Errorf("/%s lists a title that is off: %d missing, %d in the calendar", address, p.TotalRecords, count(address, day))
		}
	}
}

// A lookup on a 4K address knows only the shows with a 4K copy.
func TestFourKLookupShow(t *testing.T) {
	r := newFourKRig(t)
	ids := map[string]string{"tvdb": "200"}
	for _, c := range []struct {
		which mediafiles.Copy
		fourK int
		want  int64
	}{{mediafiles.MainCopy, 1, r.lib.show}, {mediafiles.FourKCopy, 1, r.lib.show}, {mediafiles.MainCopy, 0, r.lib.show}, {mediafiles.FourKCopy, 0, 0}} {
		r.exec("UPDATE versions SET four_k = ? WHERE id = ?", c.fourK, r.lib.wideVer)
		h := &handler{Deps: Deps{Store: r.st}, side: "sonarr", which: c.which}
		if id, err := h.showHere(t.Context(), ids); err != nil || id != c.want {
			t.Errorf("%+v: %d %v", c, id, err)
		}
	}
}

// A search polled by id is there only on the address whose copy it is for, and
// the last search, kept per episode, is on the main address alone.
func TestFourKSearchByID(t *testing.T) {
	r := newFourKRig(t)
	job := func(kind, subject, params string) string {
		return itoa(r.exec(`INSERT INTO jobs (created_at, created_by, updated_at, updated_by, kind, state, subject, params, run_after, dedupe_key, asked_by)
			VALUES (?, '{}', ?, '{}', ?, 'done', ?, ?, ?, ?, '{}')`, pinStamp, pinStamp, kind, subject, params, pinStamp, kind+subject+params))
	}
	slot := func(id int64) string { return job("search_slot", `{"type":"slot","id":`+itoa(id)+`}`, "{}") }
	season := func(version int64) string {
		return job("search_season", `{"type":"part","id":1}`, `{"version_id":`+itoa(version)+`}`)
	}
	for _, c := range []struct {
		side, id  string
		main, uhd int
	}{
		{"radarr", slot(r.lib.slots["movie"]), 200, 404}, {"radarr", slot(r.slot4k), 200, 200},
		{"sonarr", slot(r.lib.slots["e1"]), 200, 404}, {"sonarr", slot(r.lib.slots["4k1"]), 200, 200},
		{"sonarr", season(r.lib.mainVer), 200, 404}, {"sonarr", season(r.lib.wideVer), 200, 200},
		{"sonarr", job("search_missing", "null", "{}"), 200, 404},
	} {
		a, _ := r.at(c.side, "GET", "command/"+c.id, "")
		b, _ := r.at(c.side+"4k", "GET", "command/"+c.id, "")
		if a != c.main || b != c.uhd {
			t.Errorf("%s search %s: %d on main and %d on 4K, want %d and %d", c.side, c.id, a, b, c.main, c.uhd)
		}
	}
	r.exec("UPDATE items SET last_searched_at = ?", pinStamp)
	for address, has := range map[string]bool{"sonarr": true, "sonarr4k": false} {
		if _, b := r.at(address, "GET", "episode/"+itoa(r.episode1), ""); strings.Contains(b, "lastSearchTime") != has {
			t.Errorf("/%s last search: %s", address, b)
		}
	}
	for address, key := range map[string]string{"sonarr4k": "episodes.lastSearchTime", "radarr4k": "movies.lastSearchTime"} {
		var p struct{ SortKey string }
		if r.get(address, "wanted/missing?sortKey="+key, &p); strings.EqualFold(p.SortKey, key) {
			t.Errorf("/%s sorts by a search that may be another copy's", address)
		}
	}
}

// anyMovie is a details server that knows every movie by its TMDB id.
type anyMovie struct{ downMetadata }

func (anyMovie) Movie(_ context.Context, ref string) (metadata.Movie, error) {
	return metadata.Movie{IDs: map[string]string{"tmdb": strings.TrimPrefix(ref, "tmdb:")}}, nil
}

// A movie without a 4K copy is looked up on /radarr4k as one not in the Library.
func TestFourKLookupMovie(t *testing.T) {
	r := newFourKRig(t)
	r.rad = Radarr(Deps{Store: r.st, Metadata: anyMovie{}})
	for _, c := range []struct {
		address, tmdb string
		id            int64
	}{{"radarr", "55", r.plain}, {"radarr4k", "55", 0}, {"radarr", "693134", r.lib.movie}, {"radarr4k", "693134", r.lib.movie}} {
		var ms []shown
		if r.get(c.address, "movie/lookup?term=tmdb:"+c.tmdb, &ms); len(ms) != 1 || ms[0].ID != c.id {
			t.Errorf("/%s %s: %+v, want id %d", c.address, c.tmdb, ms, c.id)
		}
	}
}

// An import row on the 4K address names only the 4K copy's episodes.
func TestFourKHistoryImportedFiles(t *testing.T) {
	r := newFourKRig(t)
	hd, uhd := r.lib.slots["e1"], r.lib.slots["4k1"]
	if err := r.st.AddEvent(t.Context(), &database.Event{At: pinClock, Kind: "import_done", TitleID: &r.lib.show, SlotID: &uhd, Actor: domain.System, Summary: "imported",
		Data: map[string]any{"paths": []any{map[string]any{"from": "/dl/a.mkv", "to": "/tv/a.mkv", "slots": itoa(uhd) + "," + itoa(hd)}}}}); err != nil {
		t.Fatal(err)
	}
	var p struct{ Records []struct{ EpisodeID int64 } }
	if r.get("sonarr4k", "history", &p); len(p.Records) != 1 || p.Records[0].EpisodeID != r.episode1 {
		t.Errorf("4K import rows: %+v", p.Records)
	}
}
