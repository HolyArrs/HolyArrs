package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// exportTMDB answers the reads a details export makes, in TMDB's own shape,
// and records each path and query so the test sees what was asked.
type exportTMDB struct {
	mu   sync.Mutex
	asks []string
}

func (f *exportTMDB) handle(t *testing.T, w http.ResponseWriter, r *http.Request, path string) {
	f.mu.Lock()
	f.asks = append(f.asks, path+"?"+r.URL.RawQuery)
	f.mu.Unlock()
	q := r.URL.Query()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/movie/693134":
		if got := q.Get("append_to_response"); got != "credits,external_ids,release_dates,translations,images" {
			t.Errorf("movie append %q", got)
		}
		if got := q.Get("include_image_language"); got != "de,fr,en,null" {
			t.Errorf("image languages %q", got)
		}
		_, _ = w.Write([]byte(`{"id":693134,"title":"Dune: Part Two","original_title":"Dune: Part Two","original_language":"en",
			"overview":"Paul unites with the Fremen.","tagline":"Long live the fighters.","release_date":"2024-02-27","runtime":167,
			"vote_average":8.2,"vote_count":5000,"status":"Released","imdb_id":"tt15239678",
			"genres":[{"id":878,"name":"Science Fiction"},{"id":12,"name":"Adventure"}],
			"production_companies":[{"name":"Legendary Pictures"}],"production_countries":[{"name":"United States of America"}],
			"belongs_to_collection":{"name":"Dune Collection"},
			"credits":{"cast":[{"name":"Zendaya","character":"Chani","order":1,"profile_path":"/z.jpg"},{"name":"Timothée Chalamet","character":"Paul Atreides","order":0}],
				"crew":[{"name":"Denis Villeneuve","job":"Director","department":"Directing"},{"name":"Jon Spaihts","job":"Screenplay","department":"Writing"}]},
			"external_ids":{"imdb_id":"tt15239678","tvdb_id":0},
			"release_dates":{"results":[{"iso_3166_1":"DE","release_dates":[{"certification":"12","type":3}]},
				{"iso_3166_1":"US","release_dates":[{"certification":"","type":1},{"certification":"PG-13","type":3}]}]},
			"translations":{"translations":[
				{"iso_639_1":"de","iso_3166_1":"DE","data":{"title":"Dune: Teil Zwei","overview":"Paul verbündet sich mit den Fremen.","tagline":"Lang leben die Kämpfer."}},
				{"iso_639_1":"fr","iso_3166_1":"FR","data":{"title":"","overview":"Paul s'allie aux Fremen.","tagline":""}}]},
			"images":{"posters":[{"file_path":"/de-poster.jpg","iso_639_1":"de","vote_average":5.5,"width":2000,"height":3000},{"file_path":"/en-poster.jpg","iso_639_1":"en"}],
				"backdrops":[{"file_path":"/plain.jpg","iso_639_1":null}],"logos":[{"file_path":"/logo.png","iso_639_1":"de"}]}}`))
	case path == "/genre/movie/list":
		switch q.Get("language") {
		case "de-DE", "de":
			_, _ = w.Write([]byte(`{"genres":[{"id":878,"name":"Science-Fiction"},{"id":12,"name":"Abenteuer"}]}`))
		case "fr-FR", "fr":
			_, _ = w.Write([]byte(`{"genres":[{"id":878,"name":"Science-Fiction"},{"id":12,"name":"Aventure"}]}`))
		default:
			t.Errorf("genre language %q", q.Get("language"))
			w.WriteHeader(404)
		}
	case path == "/tv/1399":
		if got := q.Get("append_to_response"); got != "credits,external_ids,content_ratings,translations,images" {
			t.Errorf("show append %q", got)
		}
		_, _ = w.Write([]byte(`{"id":1399,"name":"Game of Thrones","original_name":"Game of Thrones","original_language":"en",
			"overview":"Seven noble families fight.","first_air_date":"2011-04-17","episode_run_time":[60],"vote_average":8.4,"vote_count":20000,
			"status":"Ended","genres":[{"id":10765,"name":"Sci-Fi & Fantasy"}],"networks":[{"name":"HBO"}],"created_by":[{"name":"David Benioff"}],
			"credits":{"cast":[{"name":"Emilia Clarke","character":"Daenerys","order":0}]},
			"external_ids":{"imdb_id":"tt0944947","tvdb_id":121361},
			"content_ratings":{"results":[{"iso_3166_1":"DE","rating":"16"},{"iso_3166_1":"US","rating":"TV-MA"}]},
			"translations":{"translations":[{"iso_639_1":"de","iso_3166_1":"DE","data":{"name":"Game of Thrones – Das Lied von Eis und Feuer","overview":"Sieben Familien kämpfen."}}]},
			"images":{"posters":[],"backdrops":[],"logos":[]}}`))
	case path == "/genre/tv/list":
		_, _ = w.Write([]byte(`{"genres":[{"id":10765,"name":"Sci-Fi & Fantasy"}]}`))
	case path == "/tv/1399/season/1" && q.Get("language") == "":
		if q.Get("append_to_response") != "images" {
			t.Errorf("season append %q", q.Get("append_to_response"))
		}
		_, _ = w.Write([]byte(`{"name":"Season 1","episodes":[
			{"id":63056,"episode_number":1,"name":"Winter Is Coming","overview":"Ned is asked.","air_date":"2011-04-17","runtime":62,"still_path":"/s1.jpg","vote_average":8.1,"vote_count":300,
				"crew":[{"name":"Tim Van Patten","job":"Director","department":"Directing"},{"name":"David Benioff","job":"Writer","department":"Writing"}],
				"guest_stars":[{"name":"Jason Momoa","character":"Khal Drogo","order":2,"profile_path":"/j.jpg"}]},
			{"id":63057,"episode_number":2,"name":"The Kingsroad","overview":"","air_date":"2011-04-24","runtime":56}],
			"images":{"posters":[{"file_path":"/season-de.jpg","iso_639_1":"de"}]}}`))
	case path == "/tv/1399/season/1":
		if q.Get("language") != TMDBLanguage("de") {
			t.Errorf("season language %q", q.Get("language"))
		}
		// TMDB lists the translated episodes in its own order; numbers map them.
		_, _ = w.Write([]byte(`{"name":"Staffel 1","episodes":[
			{"id":63057,"episode_number":2,"name":"Der Königsweg","overview":"Die Reise beginnt."},
			{"id":63056,"episode_number":1,"name":"Der Winter naht","overview":"Ned wird gefragt."},
			{"id":99999,"episode_number":9,"name":"Nicht in der Liste"}]}`))
	default:
		t.Errorf("unexpected TMDB read %s?%s", path, r.URL.RawQuery)
		w.WriteHeader(404)
	}
}

// hostedExport is the production setup: no own TMDB key, so every read goes
// through the metadata server's /metadata/v1/tmdb with the install's credential.
func hostedExport(t *testing.T) (Provider, *exportTMDB) {
	t.Helper()
	f := &exportTMDB{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/metadata/v1/installations":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"schema_version":1,"` + "tok" + `en":"` + fixtureInstall + `"}`))
		case strings.HasPrefix(r.URL.Path, "/metadata/v1/tmdb/"):
			if r.Header.Get("Authorization") != "Bearer "+fixtureInstall {
				w.WriteHeader(401)
				return
			}
			f.handle(t, w, r, strings.TrimPrefix(r.URL.Path, "/metadata/v1/tmdb"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(EnvServiceURL, srv.URL)
	t.Setenv("HOLYARRS_METADATA_SERVICE_ALLOW_LOCAL", "true")
	t.Setenv("HOLYARRS_METADATA_SERVICE_TOKEN_FILE", "")
	t.Setenv(EnvTMDBKey, "")
	t.Setenv(EnvTokenFile, "")
	t.Setenv("HOLYARRS_TMDB_URL", "")
	h, err := NewHosted(testVault(t))
	if err != nil {
		t.Fatal(err)
	}
	var p Provider = h.TMDB()
	return p, f
}

func TestExportTitleMovieThroughMetadataServer(t *testing.T) {
	p, f := hostedExport(t)
	x, ok := ExporterFor(context.Background(), p)
	if !ok {
		t.Fatal("the production provider offers no export")
	}
	got, err := x.ExportTitle(context.Background(), "movie", "693134", []string{"de", "fr", "en", "de"})
	if err != nil {
		t.Fatal(err)
	}
	if got.OriginalTitle != "Dune: Part Two" || got.OriginalLanguage != "en" || got.Premiered != "2024-02-27" || got.Runtime != 167 ||
		got.Certification != "PG-13" || got.Score != 8.2 || got.Votes != 5000 || got.Collection != "Dune Collection" || got.Status != "Released" {
		t.Fatalf("facts %+v", got)
	}
	if got.IDs["tmdb"] != "693134" || got.IDs["imdb"] != "tt15239678" || got.IDs["tvdb"] != "" {
		t.Fatalf("ids %v", got.IDs)
	}
	if de := got.Texts["de"]; de.Name != "Dune: Teil Zwei" || de.Tagline != "Lang leben die Kämpfer." || de.Overview != "Paul verbündet sich mit den Fremen." {
		t.Fatalf("German %+v", de)
	}
	// A language missing a field leaves it empty, for the fallback to fill.
	if fr := got.Texts["fr"]; fr.Name != "" || fr.Overview != "Paul s'allie aux Fremen." {
		t.Fatalf("French %+v", fr)
	}
	if en := got.Texts["en"]; en.Name != "Dune: Part Two" || en.Tagline != "Long live the fighters." {
		t.Fatalf("English %+v", en)
	}
	if strings.Join(got.Genres["de"], ",") != "Science-Fiction,Abenteuer" || strings.Join(got.Genres["fr"], ",") != "Science-Fiction,Aventure" || strings.Join(got.Genres["en"], ",") != "Science Fiction,Adventure" {
		t.Fatalf("genres %v", got.Genres)
	}
	if len(got.Cast) != 2 || got.Cast[0].Name != "Zendaya" || got.Cast[0].Order != 1 || got.Cast[0].Thumb != ImageBase+"/original/z.jpg" || got.Cast[1].Thumb != "" {
		t.Fatalf("cast %+v", got.Cast)
	}
	if strings.Join(got.Directors, ",") != "Denis Villeneuve" || strings.Join(got.Writers, ",") != "Jon Spaihts" ||
		strings.Join(got.Studios, ",") != "Legendary Pictures" || strings.Join(got.Countries, ",") != "United States of America" {
		t.Fatalf("crew %v %v %v %v", got.Directors, got.Writers, got.Studios, got.Countries)
	}
	im := got.Images
	if len(im.Posters) != 2 || im.Posters[0].Path != ImageBase+"/original/de-poster.jpg" || im.Posters[0].Lang == nil || *im.Posters[0].Lang != "de" ||
		len(im.Backdrops) != 1 || im.Backdrops[0].Lang != nil || len(im.Logos) != 1 || im.Logos[0].Path != ImageBase+"/original/logo.png" {
		t.Fatalf("images %+v", im)
	}
	// One details read and one genre list per extra language, nothing more.
	if len(f.asks) != 3 {
		t.Fatalf("reads %v", f.asks)
	}
	again, err := x.ExportTitle(context.Background(), "movie", "693134", []string{"de", "fr"})
	if err != nil || again.Texts["de"].Name != "Dune: Teil Zwei" {
		t.Fatalf("again %+v %v", again.Texts, err)
	}
}

func TestExportTitleShowAndSeasonThroughMetadataServer(t *testing.T) {
	p, _ := hostedExport(t)
	x, ok := ExporterFor(context.Background(), p)
	if !ok {
		t.Fatal("the production provider offers no export")
	}
	ctx := context.Background()
	show, err := x.ExportTitle(ctx, "show", "1399", []string{"de"})
	if err != nil {
		t.Fatal(err)
	}
	if show.Texts["de"].Name != "Game of Thrones – Das Lied von Eis und Feuer" || show.OriginalTitle != "Game of Thrones" || show.Premiered != "2011-04-17" ||
		show.Runtime != 60 || show.Certification != "TV-MA" || show.IDs["tvdb"] != "121361" || show.IDs["imdb"] != "tt0944947" ||
		strings.Join(show.Studios, ",") != "HBO" || strings.Join(show.Creators, ",") != "David Benioff" || len(show.Cast) != 1 {
		t.Fatalf("show %+v", show)
	}
	se, err := x.ExportSeason(ctx, "1399", 1, []string{"de"})
	if err != nil {
		t.Fatal(err)
	}
	if se.Number != 1 || se.Names["en"] != "Season 1" || se.Names["de"] != "Staffel 1" || len(se.Posters) != 1 || se.Posters[0].Path != ImageBase+"/original/season-de.jpg" {
		t.Fatalf("season %+v", se)
	}
	if len(se.Episodes) != 2 {
		t.Fatalf("episodes %+v", se.Episodes)
	}
	e1, e2 := se.Episodes[0], se.Episodes[1]
	if e1.Number != 1 || e1.TMDBID != "63056" || e1.Aired != "2011-04-17" || e1.Runtime != 62 || e1.Score != 8.1 || e1.Votes != 300 ||
		e1.Still != ImageBase+"/original/s1.jpg" || strings.Join(e1.Directors, ",") != "Tim Van Patten" || strings.Join(e1.Writers, ",") != "David Benioff" {
		t.Fatalf("episode 1 %+v", e1)
	}
	if len(e1.Guests) != 1 || e1.Guests[0].Name != "Jason Momoa" || e1.Guests[0].Role != "Khal Drogo" || e1.Guests[0].Thumb != ImageBase+"/original/j.jpg" {
		t.Fatalf("guests %+v", e1.Guests)
	}
	if e1.Texts["de"].Name != "Der Winter naht" || e1.Texts["en"].Name != "Winter Is Coming" || e2.Texts["de"].Name != "Der Königsweg" || e2.Texts["de"].Overview != "Die Reise beginnt." || e2.Still != "" {
		t.Fatalf("translated episodes %+v %+v", e1.Texts, e2.Texts)
	}
	if _, err := x.ExportSeason(ctx, "1399", -1, nil); err == nil {
		t.Fatal("a bad season was read")
	}
	if _, err := x.ExportTitle(ctx, "music", "1", nil); err == nil {
		t.Fatal("a bad kind was read")
	}
}

// With the owner's own key the same export reads TMDB directly, and a
// Switch hands the export to the provider it picks.
func TestExportThroughOwnKeyAndSwitch(t *testing.T) {
	f := &exportTMDB{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fakeCred {
			w.WriteHeader(401)
			return
		}
		f.handle(t, w, r, strings.TrimPrefix(r.URL.Path, "/3"))
	}))
	t.Cleanup(srv.Close)
	own := newTMDB(srv, fakeCred)
	sw := &Switch{Use: func(context.Context) bool { return true }, Then: own, Else: nil}
	x, ok := ExporterFor(context.Background(), sw)
	if !ok {
		t.Fatal("a Switch to TMDB offers no export")
	}
	got, err := x.ExportTitle(context.Background(), "movie", "693134", []string{"de", "fr"})
	if err != nil || got.Texts["de"].Name != "Dune: Teil Zwei" {
		t.Fatalf("%+v %v", got.Texts, err)
	}
}
