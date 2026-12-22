package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

// route: POST /api/v1/files/{id}/subtitles/upload
// A subtitle between the app-wide body limit and the subtitle limit reaches
// its handler, which sets the real bound; the same body elsewhere is refused.
func TestLimitBodiesLetsSubtitleUploadThrough(t *testing.T) {
	var got int64
	h := limitBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.Copy(io.Discard, r.Body)
	}))
	size := int64(3 << 20)
	if size > subtext.MaxText {
		t.Fatal("test size above the subtitle limit")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/7/subtitles/upload", bytes.NewReader(make([]byte, size)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || got != size {
		t.Fatalf("upload of %d bytes: status %d, read %d", size, rec.Code, got)
	}
	for _, p := range []string{"/api/v1/files/7/subtitles/choose", "/api/v1/files/x/subtitles/upload", "/api/v1/files/7/subtitles/upload/more"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, p, bytes.NewReader(make([]byte, size))))
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: status %d, want 413", p, rec.Code)
		}
	}
}
