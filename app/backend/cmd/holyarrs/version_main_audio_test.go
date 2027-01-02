package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// A Library folder's audio languages reach a movie added there, and the
// Library's bulk edit sets them on any title's main copy by "main".
// route: PUT /api/v1/titles/{id}/versions/{vid}
// route: PUT /api/v1/library-folders/{id}
func TestFolderAudioAndMainVersionEdit(t *testing.T) {
	t.Parallel()
	srv, _, _ := lbLibSetup(t)
	var lf library.FolderView
	_ = json.Unmarshal(lbDo(t, "POST", srv.URL+"/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"movie","label":"IT","new_title_audio":["IT"]}`, t.TempDir()), 201), &lf)
	if len(lf.NewTitleAudio) != 1 || lf.NewTitleAudio[0] != "it" {
		t.Fatalf("folder %+v", lf)
	}
	lbDo(t, "PUT", srv.URL+"/api/v1/library-folders/"+lbItoa(lf.ID), `{"new_title_audio":["??"]}`, 400)
	var added struct {
		Title TitleView `json:"title"`
	}
	_ = json.Unmarshal(lbDo(t, "POST", srv.URL+"/api/v1/titles", fmt.Sprintf(`{"id":"tmdb:693134","library_folder_id":%d}`, lf.ID), 201), &added)
	base := srv.URL + "/api/v1/titles/" + lbItoa(added.Title.ID) + "/versions/"
	b := lbDo(t, "PUT", base+"main", `{"audio_languages":["it","en"]}`, 200)
	if !strings.Contains(string(b), `"audio_languages":["it","en"]`) || !strings.Contains(string(b), `"main":true`) {
		t.Fatalf("main edit %s", b)
	}
	lbDo(t, "PUT", base+"main", `{"audio_languages":["not a code"]}`, 400)
	lbDo(t, "PUT", srv.URL+"/api/v1/titles/999/versions/main", `{"audio_languages":["it"]}`, 404)
}

// Audio languages sent when adding a movie or a show go on its main copy; a
// code that is not one is a bad request.
// route: POST /api/v1/titles
// route: POST /api/v1/shows
func TestAddWithAudioLanguages(t *testing.T) {
	t.Parallel()
	movies, ms, _ := lbLibSetup(t)
	lbDo(t, "POST", movies.URL+"/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"movie","label":"IT","new_title_audio":["it"]}`, t.TempDir()), 201)
	shows, ss := rqShowSetup(t)
	for _, c := range []struct {
		url string
		s   *database.Store
	}{
		{movies.URL + "/api/v1/titles", ms},
		{shows.URL + "/api/v1/shows", ss},
	} {
		id := "tmdb:693134"
		if c.s == ss {
			id = "tmdb:100"
		}
		lbDo(t, "POST", c.url, fmt.Sprintf(`{"id":%q,"audio_languages":["spanish"]}`, id), 400)
		lbDo(t, "POST", c.url, fmt.Sprintf(`{"id":%q,"audio_languages":["ES"]}`, id), 201)
		var got string
		if err := c.s.Read().QueryRow("SELECT audio_languages FROM versions WHERE is_main = 1").Scan(&got); err != nil || got != `["es"]` {
			t.Errorf("%s: main copy audio %s %v", c.url, got, err)
		}
	}
}
