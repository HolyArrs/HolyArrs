package webserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTagForAndNotModified(t *testing.T) {
	t.Parallel()
	if TagFor("a", "bc") == TagFor("ab", "c") {
		t.Fatal("TagFor collided across part boundary")
	}
	tag := TagFor("titles", "boot-1", "kind=movie")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/titles?kind=movie", nil)
	WriteJSONWithTag(rec, req, tag, map[string]any{"titles": []int{1, 2}})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != tag {
		t.Fatalf("first response: code=%d etag=%q want 200 %q", rec.Code, rec.Header().Get("ETag"), tag)
	}

	// Exact match -> 304 with empty body.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/titles?kind=movie", nil)
	req2.Header.Set("If-None-Match", tag)
	if !NotModified(rec2, req2, tag) {
		t.Fatal("expected NotModified=true on exact match")
	}
	if rec2.Code != http.StatusNotModified || rec2.Body.Len() != 0 {
		t.Fatalf("304 response: code=%d body=%d", rec2.Code, rec2.Body.Len())
	}

	// Weak ETag match -> 304.
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/titles?kind=movie", nil)
	req3.Header.Set("If-None-Match", "W/"+tag)
	if !NotModified(rec3, req3, tag) {
		t.Fatal("expected NotModified=true on weak match")
	}

	// Stale tag -> 200 and leaves ETag unset so error paths never emit a bogus ETag.
	rec4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodGet, "/api/v1/titles?kind=movie", nil)
	req4.Header.Set("If-None-Match", TagFor("titles", "boot-0", "kind=movie"))
	if NotModified(rec4, req4, tag) {
		t.Fatal("expected NotModified=false on stale tag")
	}
	if rec4.Header().Get("ETag") != "" {
		t.Fatalf("expected empty ETag when NotModified=false, got %q", rec4.Header().Get("ETag"))
	}
}
