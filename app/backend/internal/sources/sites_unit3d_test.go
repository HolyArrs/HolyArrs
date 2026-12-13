package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/logs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const unit3dReport = "General\r\nComplete name : x.mkv\r\nFormat : Matroska\r\n\r\n" +
	"Video\r\nLanguage : English\r\n\r\n" +
	"Audio #1\r\nFormat : AC-3\r\nTitle : Дубляж\r\nLanguage : Ukrainian\r\n\r\n" +
	"Audio #2\r\nFormat : DTS\r\nLanguage : English (US)\r\n\r\n" +
	"Audio #3\r\nTitle : Director commentary\r\nLanguage : French\r\n\r\n" +
	"Text #1\r\nLanguage : German\r\n"

const unit3dList = `{"data":[{"type":"torrent","id":"123","attributes":{
"name":"The Odyssey 2026 WEBRip 1080p-SPiLNO","media_info":` + "%REPORT%" + `,"size":4294967296,"num_file":1,
"freeleech":"100%","double_upload":true,"seeders":7,"leechers":2,"tmdb_id":1368337,"imdb_id":33764258,"tvdb_id":null,
"created_at":"2026-12-01T10:00:00.000000Z",
"download_link":"https://tracker.example/torrent/download/123.0123456789abcdef0123456789abcdef",
"magnet_link":null,"details_link":"https://tracker.example/torrents/123"}}],"links":{},"meta":{}}`

func unit3dServer(t *testing.T, answer func(r *http.Request) string) (*Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"message":"Unauthenticated."}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/torrents/filter" {
			t.Errorf("path %s", r.URL.Path)
		}
		asked = append(asked, r.URL.RawQuery)
		_, _ = w.Write([]byte(answer(r)))
	}))
	t.Cleanup(srv.Close)
	return New(Config{URL: srv.URL, APIKey: "tok", Protocol: "torrent", Format: "site", Site: siteUnit3D, AllowLocal: true}), &asked
}

func unit3dFull() string {
	report := strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(unit3dReport)
	return strings.Replace(unit3dList, "%REPORT%", `"`+report+`"`, 1)
}

func TestUnit3DReadsTheTracker(t *testing.T) {
	c, asked := unit3dServer(t, func(*http.Request) string { return unit3dFull() })
	items, err := c.Search(context.Background(), Query{Title: "The Odyssey", Year: 2026, TMDb: 1368337, IMDb: "tt33764258"})
	if err != nil || len(items) != 1 {
		t.Fatalf("items %v, err %v", items, err)
	}
	if want := "perPage=100&tmdbId=1368337"; len(*asked) != 1 || (*asked)[0] != want {
		t.Fatalf("asked %v, want %s", *asked, want)
	}
	it := items[0]
	if !slices.Equal(it.Languages, []string{"uk", "en"}) {
		t.Errorf("languages %v", it.Languages)
	}
	if !it.Freeleech || !it.DoubleUpload || it.Size != 4<<30 || it.Seeders == nil || *it.Seeders != 7 || *it.Peers != 9 {
		t.Errorf("item %+v", it)
	}
	if it.TMDb != 1368337 || it.IMDb != "33764258" || it.Published.IsZero() || it.InfoURL != "https://tracker.example/torrents/123" {
		t.Errorf("item %+v", it)
	}
	if got := logs.RedactPatterns("fetch " + it.Link + " failed"); strings.Contains(got, "0123456789abcdef") {
		t.Errorf("the rsskey is not masked: %s", got)
	}
}

func TestUnit3DAsksByNameWhenTheIDFindsNothing(t *testing.T) {
	c, asked := unit3dServer(t, func(r *http.Request) string {
		if r.URL.Query().Has("name") {
			return unit3dFull()
		}
		return `{"data":[]}`
	})
	items, err := c.Search(context.Background(), Query{Title: "Some Show", TV: true, Season: 2, Episode: "5", TVDB: 42})
	if err != nil || len(items) != 1 {
		t.Fatalf("items %v, err %v", items, err)
	}
	want := []string{"episodeNumber=5&perPage=100&seasonNumber=2&tvdbId=42", "name=Some+Show+S02E05&perPage=100"}
	if !slices.Equal(*asked, want) {
		t.Fatalf("asked %v, want %v", *asked, want)
	}
}

func TestUnit3DRefusals(t *testing.T) {
	c, _ := unit3dServer(t, func(*http.Request) string { return "<html>sign in</html>" })
	_, err := c.Search(context.Background(), Query{Title: "x"})
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindBroken {
		t.Errorf("a web page: %v", err)
	}
	c.cfg.APIKey = "wrong"
	_, err = c.Search(context.Background(), Query{Title: "x"})
	if !errors.As(err, &se) || se.Kind != KindLoginRefused {
		t.Errorf("a wrong token: %v", err)
	}
}

func TestUnit3DSourceNeedsItsAddress(t *testing.T) {
	_, err := Add(context.Background(), nil, nil, Input{Name: "UTP", Format: "site", Site: siteUnit3D, APIKey: "tok"}, domain.Actor{})
	if !errors.Is(err, ErrURL) {
		t.Fatalf("err %v, want ErrURL", err)
	}
}
