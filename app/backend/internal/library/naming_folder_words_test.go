package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie folder pattern with file words saves (#1254): the folder is filled
// in at import and renamed after it.
func TestPutNamingAcceptsFileWordsInFolderPattern(t *testing.T) {
	s := open(t)
	h := &OrganiseHandlers{OrganiseDeps{Store: s}}
	pat := "{title} ({year}) {edition} {quality} {group} {video_codec}"
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/naming", strings.NewReader(`{"folder_pattern":"`+pat+`"}`))
	rec := httptest.NewRecorder()
	h.putNaming(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	ns, err := mediafiles.ReadNaming(context.Background(), s.Read())
	if err != nil || ns.FolderPattern != pat {
		t.Fatalf("saved %q, %v", ns.FolderPattern, err)
	}
}
