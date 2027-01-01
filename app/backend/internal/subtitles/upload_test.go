package subtitles

import (
	"bytes"
	"context"
	"database/sql"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

const srtBody = "1\n00:00:01,000 --> 00:00:03,000\nHello there.\n\n2\n00:00:04,000 --> 00:00:06,000\nGeneral Kenobi.\n"

type upField struct{ name, filename, value string }

func multipartBody(t *testing.T, fields ...upField) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for _, f := range fields {
		h := textproto.MIMEHeader{}
		disp := `form-data; name="` + f.name + `"`
		if f.filename != "" {
			disp += `; filename="` + f.filename + `"`
			h.Set("Content-Type", "application/octet-stream")
		}
		h.Set("Content-Disposition", disp)
		w, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f.value))
	}
	_ = mw.Close()
	return &b, mw.FormDataContentType()
}

func postUpload(t *testing.T, f *fix, fileID int64, fields ...upField) *httptest.ResponseRecorder {
	t.Helper()
	body, ct := multipartBody(t, fields...)
	m := http.NewServeMux()
	NewHandlers(f.st, nil, &Service{Store: f.st}).Routes(m)
	req := httptest.NewRequest("POST", "/api/v1/files/"+itoa(fileID)+"/subtitles/upload", body)
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)
	return rec
}

func okFields(name, lang string) []upField {
	return []upField{{"file", name, srtBody}, {"language", "", lang}}
}

func TestUpload_MovieAndEpisodeNamedFromTheVideo(t *testing.T) {
	f := newFix(t)
	cases := []struct {
		file int64
		rel  string
	}{
		{f.movieFile, "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt"},
		{f.ep1File, "Quiet Harbour (2019)/Season 01/Quiet Harbour - S01E02.en.srt"},
	}
	for _, c := range cases {
		// The upload's own file name must play no part, whatever it holds.
		rec := postUpload(t, f, c.file, upField{"file", "../../evil/x.de.srt", srtBody}, upField{"language", "", "English"})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%d: %s", rec.Code, rec.Body)
		}
		b, err := os.ReadFile(f.abs(c.rel))
		if err != nil || !strings.Contains(string(b), "General Kenobi.") {
			t.Fatalf("%s: %v", c.rel, err)
		}
		rows, _ := ListFor(context.Background(), f.st.Read(), c.file)
		var found bool
		for _, r := range rows {
			if r.Place == "beside" && r.State == "present" && r.Origin == "by_hand" && r.Language == "en" && r.RelativePath != nil && *r.RelativePath == c.rel {
				found = true
			}
		}
		if !found {
			t.Fatalf("no by_hand row for %s: %+v", c.rel, rows)
		}
	}
	if _, err := os.Stat(filepath.Join(f.lib, "evil")); err == nil {
		t.Fatal("the upload's file name made a folder")
	}
}

func TestUpload_InvalidWritesNothing(t *testing.T) {
	f := newFix(t)
	dir := filepath.Dir(f.abs(movieRel))
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nHi\n"
	ass := "[Script Info]\nScriptType: v4.00+\n[Events]\nDialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,Hi\n"
	cases := map[string][]upField{
		"not subtitle": {{"file", "a.srt", "just some words\n"}, {"language", "", "en"}},
		"webvtt":       {{"file", "a.srt", vtt}, {"language", "", "en"}},
		"ass":          {{"file", "a.srt", ass}, {"language", "", "en"}},
		"zip":          {{"file", "a.srt", "PK\x03\x04" + srtBody}, {"language", "", "en"}},
		"binary":       {{"file", "a.srt", "\x00\x01\x02\x03"}, {"language", "", "en"}},
		"empty":        {{"file", "a.srt", ""}, {"language", "", "en"}},
		"unknown lang": {{"file", "a.srt", srtBody}, {"language", "", "klingon"}},
		"empty lang":   {{"file", "a.srt", srtBody}, {"language", "", ""}},
		"und lang":     {{"file", "a.srt", srtBody}, {"language", "", "und"}},
		"missing file": {{"language", "", "en"}},
		"missing lang": {{"file", "a.srt", srtBody}},
		"extra field":  {{"file", "a.srt", srtBody}, {"language", "", "en"}, {"path", "", "x"}},
		"two files":    {{"file", "a.srt", srtBody}, {"file", "b.srt", srtBody}, {"language", "", "en"}},
		"huge lang":    {{"file", "a.srt", srtBody}, {"language", "", strings.Repeat("e", 100)}},
	}
	for name, fields := range cases {
		before, _ := os.ReadDir(dir)
		if rec := postUpload(t, f, f.movieFile, fields...); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if after, _ := os.ReadDir(dir); len(after) != len(before) {
			t.Errorf("%s: the folder changed", name)
		}
	}
	rows, _ := ListFor(context.Background(), f.st.Read(), f.movieFile)
	for _, r := range rows {
		if r.Place == "beside" {
			t.Fatalf("a row was written: %+v", r)
		}
	}
	if rec := postUpload(t, f, 9999, okFields("a.srt", "en")...); rec.Code != http.StatusNotFound {
		t.Errorf("unknown file: %d", rec.Code)
	}
	if rec := postUpload(t, f, f.movieFile); rec.Code != http.StatusBadRequest {
		t.Errorf("no fields: %d", rec.Code)
	}
}

func TestUpload_NotMultipartAndTooLarge(t *testing.T) {
	f := newFix(t)
	m := http.NewServeMux()
	NewHandlers(f.st, nil, &Service{Store: f.st}).Routes(m)
	url := "/api/v1/files/" + itoa(f.movieFile) + "/subtitles/upload"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", url, strings.NewReader(`{"language":"en"}`))
	req.Header.Set("Content-Type", "application/json")
	m.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("json: %d", rec.Code)
	}
	// A file over the subtitle limit: refused as too large, nothing written.
	big := srtBody + strings.Repeat("x", subtext.MaxText)
	if rec := postUpload(t, f, f.movieFile, upField{"file", "a.srt", big}, upField{"language", "", "en"}); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big file: %d", rec.Code)
	}
	// A body whose declared length is over the limit is refused before it is read.
	body, ct := multipartBody(t, upField{"file", "a.srt", strings.Repeat("y", maxUploadBody)}, upField{"language", "", "en"})
	req = httptest.NewRequest("POST", url, &failReader{t: t, r: body})
	req.ContentLength = int64(body.Len())
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("declared length: %d", rec.Code)
	}
	if _, err := os.Stat(f.abs("The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt")); err == nil {
		t.Error("a file was written")
	}
}

// failReader fails the test if the handler reads a body it should have refused by length.
type failReader struct {
	t *testing.T
	r *bytes.Buffer
}

func (f *failReader) Read(p []byte) (int, error) {
	f.t.Error("the body was read")
	return f.r.Read(p)
}

func TestUpload_ExistingNameIsNeverReplaced(t *testing.T) {
	f := newFix(t)
	rel := "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt"
	// A person's own file.
	if err := os.WriteFile(f.abs(rel), []byte("MINE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := postUpload(t, f, f.movieFile, okFields("a.srt", "en")...); rec.Code != http.StatusConflict {
		t.Fatalf("own file: %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(f.abs(rel)); string(b) != "MINE" {
		t.Fatalf("replaced: %q", b)
	}
	// A dangling link counts as taken too.
	ep := "Quiet Harbour (2019)/Season 01/Quiet Harbour - S01E02.en.srt"
	if err := os.Symlink(filepath.Join(f.lib, "nowhere"), f.abs(ep)); err != nil {
		t.Skip("no symlinks")
	}
	if rec := postUpload(t, f, f.ep1File, okFields("a.srt", "en")...); rec.Code != http.StatusConflict {
		t.Fatalf("link: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(f.lib, "nowhere")); err == nil {
		t.Fatal("the link was written through")
	}
	// A repeat of a good upload gets 409 and keeps the first bytes, even
	// though the app itself saved that file.
	if rec := postUpload(t, f, f.ep2File, okFields("a.srt", "en")...); rec.Code != http.StatusNoContent {
		t.Fatalf("first: %d", rec.Code)
	}
	ep2 := f.abs("Quiet Harbour (2019)/Season 01/Quiet Harbour - S01E03.en.srt")
	first, _ := os.ReadFile(ep2)
	other := strings.Replace(srtBody, "Hello there.", "Changed.", 1)
	if rec := postUpload(t, f, f.ep2File, upField{"file", "a.srt", other}, upField{"language", "", "en"}); rec.Code != http.StatusConflict {
		t.Fatalf("repeat: %d", rec.Code)
	}
	if b, _ := os.ReadFile(ep2); !bytes.Equal(b, first) {
		t.Fatal("the saved file changed")
	}
	// No temporary files are left behind.
	ents, _ := os.ReadDir(filepath.Dir(ep2))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".holyarrs-sub-") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

// A file that appears after the check and before the install is not replaced,
// and the save's journal entry goes without touching it.
func TestUpload_FileAppearingBeforeInstallIsKept(t *testing.T) {
	f := newFix(t)
	rel := "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt"
	saveHoldCrash = func(int) error { return os.WriteFile(f.abs(rel), []byte("RACER"), 0o644) }
	t.Cleanup(func() { saveHoldCrash = nil })
	s := &Service{Store: f.st}
	if _, err := s.Upload(context.Background(), f.movieFile, "en", []byte(srtBody), domain.System); err != ErrSubtitleExists {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(f.abs(rel)); string(b) != "RACER" {
		t.Fatalf("replaced: %q", b)
	}
	var n int
	if err := f.st.Read().QueryRow("SELECT count(*) FROM subtitle_saves").Scan(&n); err != nil || n != 0 {
		t.Fatalf("journal rows %d %v", n, err)
	}
	// Looking at the File later does not record or delete the racer.
	saveHoldCrash = nil
	if _, err := s.Look(context.Background(), f.movieFile, domain.System); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f.abs(rel)); string(b) != "RACER" {
		t.Fatalf("after look: %q", b)
	}
	rows, _ := ListFor(context.Background(), f.st.Read(), f.movieFile)
	for _, r := range rows {
		if r.Origin == "by_hand" {
			t.Fatalf("by_hand row for a file we did not write: %+v", r)
		}
	}
}

func TestUpload_LanguageVariantNamesAndNoLeakedPaths(t *testing.T) {
	f := newFix(t)
	if rec := postUpload(t, f, f.movieFile, okFields("a.srt", "pt-BR")...); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(f.abs("The Lantern (2010)/The Lantern (2010) 1080p BluRay.pt-BR.srt")); err != nil {
		t.Fatal(err)
	}
	// An unknown File answers without a path in it.
	rec := postUpload(t, f, 9999, okFields("a.srt", "en")...)
	if strings.Contains(rec.Body.String(), f.lib) {
		t.Fatal("the answer names the library path")
	}
}

func TestUpload_LookOnlyLibraryIsRefused(t *testing.T) {
	f := newFix(t)
	err := f.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE library_folders SET look_only = 1")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := postUpload(t, f, f.movieFile, okFields("a.srt", "en")...)
	if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), f.lib) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(f.abs("The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt")); err == nil {
		t.Fatal("written into a look-only folder")
	}
}

func TestInstallNeverReplaces(t *testing.T) {
	for name, install := range map[string]func(string, string) error{"installNew": installNew, "linkInto": linkInto} {
		dir := t.TempDir()
		tmp, dst := filepath.Join(dir, "tmp"), filepath.Join(dir, "a.en.srt")
		_ = os.WriteFile(tmp, []byte("NEW"), 0o644)
		_ = os.WriteFile(dst, []byte("OLD"), 0o644)
		if err := install(tmp, dst); err != ErrSubtitleExists {
			t.Fatalf("%s onto a file: %v", name, err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "OLD" {
			t.Fatalf("%s replaced: %q", name, b)
		}
		_ = os.Remove(dst)
		if err := install(tmp, dst); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "NEW" {
			t.Fatalf("%s: %q", name, b)
		}
	}
}

// A good upload tells media servers once: the saved event names the title,
// slot, language and path. Refused uploads tell nothing.
func TestUpload_EmitsSavedEventOnlyOnSuccess(t *testing.T) {
	f := newFix(t)
	if rec := postUpload(t, f, f.movieFile, upField{"file", "a.srt", "nope\n"}, upField{"language", "", "en"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid: %d", rec.Code)
	}
	if es := eventsOf(t, f.st, EventSaved); len(es) != 0 {
		t.Fatalf("invalid upload emitted %d events", len(es))
	}
	if rec := postUpload(t, f, f.movieFile, okFields("a.srt", "en")...); rec.Code != http.StatusNoContent {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	es := eventsOf(t, f.st, EventSaved)
	if len(es) != 1 {
		t.Fatalf("want 1 event, got %d", len(es))
	}
	e := es[0]
	if e.TitleID == nil || e.SlotID == nil {
		t.Fatalf("event lacks title or slot: %+v", e)
	}
	if e.Data["language"] != "en" || e.Data["path"] != "The Lantern (2010)/The Lantern (2010) 1080p BluRay.en.srt" || e.Data["file_id"] == nil {
		t.Fatalf("data: %+v", e.Data)
	}
	if rec := postUpload(t, f, f.movieFile, okFields("a.srt", "en")...); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	if es := eventsOf(t, f.st, EventSaved); len(es) != 1 {
		t.Fatalf("duplicate emitted: %d events", len(es))
	}
}
