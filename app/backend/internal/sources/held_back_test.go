package sources

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// A try HolyArrs holds back itself neither counts against the Source nor
// changes the wait it already has.
func TestHeldBackTryChangesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	outbound.Reset()
	f := seed(t, srv.URL)
	src := failAtOnce(t, f)
	for range 2 {
		src = failAtOnce(t, f) // the third failure in a row starts the holding back
	}
	before := src.Extra["failures"]
	// failAtOnce leaves the wait over; a held-back try must not start a new one.
	src = failAtOnce(t, f)
	if src.Extra["failures"] != before || src.PausedUntil.After(time.Now()) || pausedLines(t, f) != 3 {
		t.Fatalf("failures %q -> %q, paused until %s, %d History lines", before, src.Extra["failures"], src.PausedUntil, pausedLines(t, f))
	}
}
