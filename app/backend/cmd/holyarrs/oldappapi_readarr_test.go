package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/arrapi"
)

func TestOldAppReadarrKeyAuthAndSwitchOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	f := newOldAppFix(t)
	f.turnOn()

	// Settings includes readarr side while books switch is on.
	if st, body := f.session("GET", "/api/v1/settings/old-app-api", ""); st != http.StatusOK || !strings.Contains(body, `"side":"readarr"`) {
		t.Fatalf("settings with books on: %d %s", st, body)
	}

	st, body := f.session("POST", "/api/v1/settings/old-app-api/keys/readarr", "")
	if st != http.StatusCreated {
		t.Fatalf("Readarr key: %d %s", st, body)
	}
	key := aiField(body, "key")

	for _, ep := range []string{"system/status", "rootfolder", "qualityprofile", "metadataprofile", "author", "book", "queue", "history", "wanted/missing"} {
		path := "/readarr/api/v1/" + ep
		if st, header, body := f.arr(key, "GET", path, ""); st != http.StatusOK || header.Get("X-Application-Version") != arrapi.ReadarrVersion {
			t.Errorf("%s: %d %s", path, st, body)
		}
		if st, _, body := f.arr("00000000000000000000000000000000", "GET", path, ""); st != http.StatusUnauthorized {
			t.Errorf("%s with wrong key: expected 401, got %d %s", path, st, body)
		}
		if st, _, body := f.arr(f.sonarrKey, "GET", path, ""); st != http.StatusUnauthorized && st != http.StatusForbidden {
			t.Errorf("%s with Sonarr key: %d %s", path, st, body)
		}
	}

	// Switch off: Readarr disappears from settings, key creation is 404, and /readarr/ is 404.
	t.Setenv("HOLYARRS_FLAGS", "")
	if st, body := f.session("GET", "/api/v1/settings/old-app-api", ""); st != http.StatusOK || strings.Contains(body, "readarr") {
		t.Fatalf("settings with books off should omit readarr: %d %s", st, body)
	}
	if st, body := f.session("POST", "/api/v1/settings/old-app-api/keys/readarr", ""); st != http.StatusNotFound {
		t.Fatalf("make readarr key with books off: expected 404, got %d %s", st, body)
	}
	if st, _, body := f.arr(key, "GET", "/readarr/api/v1/system/status", ""); st != http.StatusNotFound {
		t.Fatalf("/readarr with books off: expected 404, got %d %s", st, body)
	}
}
