package downloads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// A Release of a site whose card isn't here keeps waiting: its page or file is
// not fetched, the Release is not turned down and no try is used up. After a
// day it goes back to wanted. A magnet needs no card.
func TestGrabWaitsForItsSitesCard(t *testing.T) {
	w, m := setup(t)
	ctx := context.Background()
	var calls atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("<html>sign in</html>"))
	}))
	t.Cleanup(site.Close)
	w.exec(t, "UPDATE releases SET info_hash = NULL, link_ref = ?", site.URL+"/torrent/1/x/")
	w.exec(t, `UPDATE sources SET allow_local_network = 1, format = 'site', url = ?, extra = '{"site":"not-listed"}'`, site.URL)
	m.Link = func(ctx context.Context, rel domain.Release) (string, error) {
		return sources.GrabLink(ctx, w.s, nil, rel)
	}
	m.SourceHeader = sources.FileHeaders(nil)
	run := grabRun(w, 5)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(ctx, run); err != nil {
		t.Fatalf("a try was used up: %v", err)
	}
	state := func() string {
		var s string
		if err := w.s.Read().QueryRow("SELECT state FROM releases WHERE id = ?", w.relID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := w.slot(t); s.State != mediafiles.SlotChosen || state() == "turned_down" || calls.Load() != 0 || len(w.fake.added) != 0 {
		t.Fatalf("slot %s, release %s, %d calls, added %v", s.State, state(), calls.Load(), w.fake.added)
	}
	run = grabRun(w, 5)
	run.Job.CreatedAt = time.Now().Add(-siteWaitMost - time.Hour)
	if err := m.HandleGrab(ctx, run); err == nil {
		t.Fatal("it still waits after a day")
	}
	if s := w.slot(t); s.State != mediafiles.SlotWanted || state() == "turned_down" || calls.Load() != 0 {
		t.Fatalf("after a day: slot %s, release %s", s.State, state())
	}
}

func TestMagnetNeedsNoCard(t *testing.T) {
	w, m := setup(t)
	w.exec(t, "UPDATE releases SET link_ref = ?", "magnet:?xt=urn:btih:"+hash)
	w.exec(t, `UPDATE sources SET format = 'site', extra = '{"site":"not-listed"}'`)
	m.Link = func(ctx context.Context, rel domain.Release) (string, error) {
		return sources.GrabLink(ctx, w.s, nil, rel)
	}
	m.SourceHeader = sources.FileHeaders(nil)
	if _, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System); err != nil || len(w.fake.added) != 1 {
		t.Fatalf("%v, added %v", err, w.fake.added)
	}
}
