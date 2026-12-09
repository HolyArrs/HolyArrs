package downloads

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

func TestLinkHashSaysWhenTheSiteAsksToSlowDown(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer web.Close()
	_, _, err := LinkHash(context.Background(), web.URL+"/a.torrent", domain.Source{URL: web.URL, AllowLocal: true})
	if !errors.Is(err, sources.ErrLinkSlowDown) {
		t.Fatalf("err %v", err)
	}
}
