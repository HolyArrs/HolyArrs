package downloads

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// askingToWait is a Source that answers every read of a Release link with a 429
// and the Retry-After in seconds; it counts the reads.
func askingToWait(t *testing.T, w *world, retryAfter int) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	src := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		rw.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		rw.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(src.Close)
	w.exec(t, "UPDATE releases SET link_ref = ?", src.URL+"/9/download")
	w.exec(t, "UPDATE sources SET allow_local_network = 1, url = ?", src.URL+"/api")
	return &calls
}

// A Source that asks to wait gets no link handed on. Prowlarr answers 429 for
// a minute after one failed download from an indexer; qBittorrent would get the
// same answer and drop the link without a word, and the Download would only be
// called lost minutes later. The grab asks again when the Source said, with no
// try used up, and does not read the link again for the next Downloader.
func TestGrabWaitsWhenTheSourceAsks(t *testing.T) {
	for name, hashless := range map[string]bool{"with a hash": false, "without a hash": true} {
		t.Run(name, func(t *testing.T) {
			w, m := setup(t)
			ctx := context.Background()
			calls := askingToWait(t, w, 90)
			if hashless {
				w.exec(t, "UPDATE releases SET info_hash = NULL")
			}
			other, _ := secondClient(t, w, 2)
			run := grabRun(w, 5)
			run.Job.CreatedAt = time.Now()
			if err := m.HandleGrab(ctx, run); err != nil {
				t.Fatalf("a try was used up: %v", err)
			}
			if len(w.fake.added) != 0 || len(other.added) != 0 || calls.Load() != 1 {
				t.Fatalf("added %v and %v, the link read %d times", w.fake.added, other.added, calls.Load())
			}
			if run.Again() != 90*time.Second {
				t.Fatalf("waits %v, the Source asked for 90s", run.Again())
			}
			var name string
			if err := w.s.Read().QueryRow("SELECT name FROM sources").Scan(&name); err != nil {
				t.Fatal(err)
			}
			if why := run.Result()["site_wait"]; why != "The Source "+name+" asked HolyArrs to slow down, so it waits a while" {
				t.Fatalf("shown %q", why)
			}
			if s := w.slot(t); s.State != mediafiles.SlotChosen {
				t.Fatalf("slot %s", s.State)
			}
			if st, _ := w.releaseState(t); st == "turned_down" {
				t.Fatal("the Release was turned down")
			}
		})
	}
}

// The least a wait lasts doubles each time, from a minute, and a wait ends at
// most an hour after the first one began. A wait that would end later is not
// started: the grab ends at once with the Slot wanted again, the Release not
// turned down and no try left to read the link again. An old grab still waits
// the first time.
func TestSourceWaitsGrowAndEndByTheHour(t *testing.T) {
	for _, c := range []struct {
		name       string
		retryAfter int
		since      time.Duration // how long ago the first wait was; 0: none yet
		waits      int
		want       time.Duration
	}{
		{"first", 5, 0, 0, time.Minute},
		{"second", 5, time.Minute, 1, 2 * time.Minute},
		{"fifth", 5, 20 * time.Minute, 4, 16 * time.Minute},
		{"just fits", 5, 43 * time.Minute, 4, 16 * time.Minute},
		{"ends past the hour", 5, 45 * time.Minute, 4, 0},
		{"the hour is up", 5, sourceWaitMost + time.Minute, 3, 0},
		{"asks for exactly the hour", 3600, 0, 0, time.Hour},
		{"asks for longer than the hour", 7200, 0, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, m := setup(t)
			ctx := context.Background()
			calls := askingToWait(t, w, c.retryAfter)
			run := grabRun(w, 1)
			run.Job.CreatedAt = time.Now().Add(-2 * time.Hour) // an old grab: its other waits do not count
			if c.waits > 0 {
				run.Job.Result = map[string]any{"source_waits": float64(c.waits), "source_wait_since": float64(time.Now().Add(-c.since).Unix())}
			}
			if err := m.HandleGrab(ctx, run); err != nil {
				t.Fatalf("a try was used up: %v", err)
			}
			if got := run.Again(); got != c.want {
				t.Fatalf("waits %v, want %v", got, c.want)
			}
			state, _ := w.releaseState(t)
			if c.want > 0 {
				n, _ := run.Result()["source_waits"].(float64)
				since, _ := run.Result()["source_wait_since"].(float64)
				if d := time.Since(time.Unix(int64(since), 0)); int(n) != c.waits+1 || d < c.since-2*time.Second || d > c.since+2*time.Second {
					t.Fatalf("%v waits counted since %v", n, since)
				}
				if s := w.slot(t); s.State != mediafiles.SlotChosen {
					t.Fatalf("slot %s while it waits", s.State)
				}
			} else if s := w.slot(t); s.State != mediafiles.SlotWanted || state == "turned_down" || run.Result()["not_sent"] == nil {
				t.Fatalf("at the end: slot %s, release %s, result %v", s.State, state, run.Result())
			}
			if calls.Load() != 1 || len(w.fake.added) != 0 {
				t.Fatalf("%d reads, added %v", calls.Load(), w.fake.added)
			}
		})
	}
}

// A Source that slows HolyArrs down while it reads the Release link itself (a
// site's Release page, a UNIT3D lookup) is waited for the same way: the next
// Downloader is not sent, which would read the link again, and no try is used.
func TestGrabWaitsWhenTheLinkLookupIsSlowedDown(t *testing.T) {
	w, m := setup(t)
	var reads atomic.Int32
	m.Link = func(context.Context, domain.Release) (string, error) {
		reads.Add(1)
		return "", &sources.Error{Kind: sources.KindRateLimited, Msg: "the Source asked us to slow down", RetryAfter: 90 * time.Second}
	}
	other, _ := secondClient(t, w, 2)
	run := grabRun(w, 5)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(context.Background(), run); err != nil {
		t.Fatalf("a try was used up: %v", err)
	}
	if run.Again() != 90*time.Second || reads.Load() != 1 || len(w.fake.added) != 0 || len(other.added) != 0 {
		t.Fatalf("waits %v after %d link reads; added %v and %v", run.Again(), reads.Load(), w.fake.added, other.added)
	}
	if n, _ := run.Result()["source_waits"].(float64); n != 1 {
		t.Fatalf("result %v", run.Result())
	}
}

// At the hour, a slow-down on the link lookup ends the grab with the same plain
// reason as one on the Release file, not the Source client's own error text.
func TestALinkLookupWaitPastTheHourEndsWithThePlainReason(t *testing.T) {
	w, m := setup(t)
	m.Link = func(context.Context, domain.Release) (string, error) {
		return "", &sources.Error{Kind: sources.KindRateLimited, Msg: "the Source asked us to slow down", RetryAfter: 2 * time.Hour}
	}
	run := grabRun(w, 5)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(context.Background(), run); err != nil {
		t.Fatalf("a try was used up: %v", err)
	}
	got, _ := run.Result()["not_sent"].(string)
	if run.Again() != 0 || !strings.Contains(got, sourceWaitMsg) || strings.Contains(got, "rate_limited") {
		t.Fatalf("waits %v, not sent %q", run.Again(), got)
	}
}

// A Downloader that reads the Release file through HolyArrs after its own read
// failed (Transmission, Deluge, rTorrent, aria2) waits on a 429 there too.
func TestFetchReleaseWaitsWhenTheSourceAsks(t *testing.T) {
	src := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Retry-After", "120")
		rw.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(src.Close)
	_, err := fetchRelease(context.Background(), src.URL+"/9/download", true, 128)
	if wait, ok := sourceWaitIn(fmt.Errorf("sending to A: %w", err)); !ok || wait.after != 2*time.Minute {
		t.Fatalf("got %v (%v, %v)", err, wait, ok)
	}
}

// The grab waits when a Downloader was told to wait, also after another one
// refused the Release. A send that may have been accepted does not wait.
func TestSourceWaitIn(t *testing.T) {
	wait := fmt.Errorf("sending to A: %w", sourceWait{msg: "wait", after: time.Minute})
	down := fmt.Errorf("sending to B: %w", errDownloaderUnavailable)
	refused := fmt.Errorf("sending to C: %w", releaseRefused{"no"})
	for _, c := range []struct {
		name string
		err  error
		ok   bool
	}{
		{"one", wait, true},
		{"all", grabFailed{wait, wait}, true},
		{"the other did not answer", grabFailed{down, wait}, true},
		{"the other refused it", grabFailed{refused, wait}, true},
		{"only refused", grabFailed{refused}, false},
		{"none", grabFailed{}, false},
		{"only one that did not answer", grabFailed{down}, false},
		{"other", errors.New("boom"), false},
	} {
		if _, ok := sourceWaitIn(c.err); ok != c.ok {
			t.Errorf("%s: ok=%v", c.name, ok)
		}
	}
	w, m := setup(t)
	run := &jobs.Run{}
	run.Job.CreatedAt = time.Now()
	if m.waitsForSource(context.Background(), run, w.relID, errors.Join(ErrUncertain, wait)) {
		t.Fatal("waits though the send may have been accepted")
	}
}

// When the first Downloader refuses the Release and reading the link for the
// next one gets a 429, the grab waits too: trying again within seconds would
// read the link again and use up a try each time.
func TestGrabWaitsAfterARefusal(t *testing.T) {
	w, m := setup(t)
	tor := []byte("d8:announce14:http://t/a/ann4:infod6:lengthi3e4:name5:dune.12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaaee")
	var calls atomic.Int32
	src := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = rw.Write(tor)
			return
		}
		rw.Header().Set("Retry-After", "90")
		rw.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(src.Close)
	w.exec(t, "UPDATE releases SET info_hash = NULL, link_ref = ?", src.URL+"/9/download")
	w.exec(t, "UPDATE sources SET allow_local_network = 1, url = ?", src.URL+"/api")
	w.fake.addFails = true
	other, _ := secondClient(t, w, 2)
	run := grabRun(w, 1)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(context.Background(), run); err != nil {
		t.Fatalf("a try was used up: %v", err)
	}
	if run.Again() != 90*time.Second || calls.Load() != 2 || len(other.added) != 0 {
		t.Fatalf("waits %v after %d reads, the second Downloader got %v", run.Again(), calls.Load(), other.added)
	}
}

// Another kind of wait in between keeps the Source waits counted so far, so
// the next 429 does not start again at a minute with a new hour.
func TestOtherWaitsKeepTheSourceWaits(t *testing.T) {
	counted := func() map[string]any {
		return map[string]any{"source_waits": float64(3), "source_wait_since": float64(time.Now().Add(-10 * time.Minute).Unix())}
	}
	check := func(t *testing.T, run *jobs.Run, key string) {
		t.Helper()
		want := run.Job.Result
		if got := run.Result(); run.Again() == 0 || key != "" && got[key] == nil || got["source_waits"] != want["source_waits"] || got["source_wait_since"] != want["source_wait_since"] {
			t.Fatalf("waits %v with result %v, want %q and the counts %v", run.Again(), got, key, want)
		}
	}
	t.Run("another episode's send", func(t *testing.T) {
		w, m, second, secondRel := sharedPack(t)
		if !m.beginSending(999, w.slotID, nil, hash) {
			t.Fatal("could not hold the torrent")
		}
		run := grabOf(second, secondRel, 1)
		run.Job.Result = counted()
		if err := m.HandleGrab(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		check(t, run, "")
	})
	t.Run("a missing site card", func(t *testing.T) {
		w, m := setup(t)
		m.Link = func(context.Context, domain.Release) (string, error) {
			return "", &sources.Error{Kind: sources.KindBroken, Detail: sources.BlockSiteGone, Msg: "the site is not in the list"}
		}
		run := grabRun(w, 5)
		run.Job.CreatedAt = time.Now()
		run.Job.Result = counted()
		if err := m.HandleGrab(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		check(t, run, "site_wait")
	})
	t.Run("another Download's file list", func(t *testing.T) {
		w, m, _, second, rel := seasonOf(t)
		w.exec(t, "UPDATE releases SET info_hash = NULL, link_ref = ? WHERE id = ?", "magnet:?xt=urn:btih:"+hash, rel)
		run := grabOf(second, rel, 1)
		run.Job.Result = counted()
		if err := m.HandleGrab(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		check(t, run, "")
	})
	t.Run("disk space", func(t *testing.T) {
		t.Setenv("HOLYARRS_FLAGS", "unpack_space")
		w, m := setup(t)
		setSpace(t, w, "", true)
		run := grabRun(w, 5)
		run.Job.Result = counted()
		if err := m.HandleGrab(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		check(t, run, "space_wait")
	})
}

// The wait is the Source's Retry-After; the grab sets the least it waits. A 503
// counts only with a Retry-After: without one the site is just down.
func TestSourceWaitReadsRetryAfter(t *testing.T) {
	for _, c := range []struct {
		code   int
		header string
		ok     bool
		want   time.Duration
	}{
		{http.StatusTooManyRequests, "30", true, 30 * time.Second},
		{http.StatusTooManyRequests, "", true, 0},
		{http.StatusTooManyRequests, "soon", true, 0},
		{http.StatusServiceUnavailable, "120", true, 2 * time.Minute},
		{http.StatusServiceUnavailable, "", false, 0},
		{http.StatusInternalServerError, "30", false, 0},
	} {
		resp := &http.Response{StatusCode: c.code, Header: http.Header{}}
		if c.header != "" {
			resp.Header.Set("Retry-After", c.header)
		}
		wait, ok := sourceWaitFor(resp)
		if ok != c.ok || wait.after != c.want {
			t.Errorf("%d %q: wait %v (%v), want %v (%v)", c.code, c.header, wait.after, ok, c.want, c.ok)
		}
	}
}

// A grab that waits for its Source shows on the Downloads page, also with the
// held-back disk-space feature off; with nothing waiting the list is empty,
// as it is with the feature on.
func TestDownloadsViewShowsASourceWait(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "")
	x := seed41(t, mediafiles.SlotDownloading, "downloading")
	if got := string(do(t, "GET", x.srv.URL+"/api/v1/downloads/view", "", 200)); !strings.Contains(got, `"space_waits":[]`) {
		t.Fatalf("no waits: %s", got)
	}
	why := "The Source Indexer asked HolyArrs to slow down, so it waits a while"
	if err := x.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs(kind, state, subject, params, run_after, asked_by, result, created_at, created_by, updated_at, updated_by)
			VALUES ('grab', 'queued', json_object('type', 'slot', 'id', ?), json_object('release_id', ?), 't', '{}', json_object('site_wait', ?), 't', '{}', 't', '{}')`,
			x.slotID, x.relID, why)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Waits []spaceNotice `json:"space_waits"`
	}
	if err := json.Unmarshal(do(t, "GET", x.srv.URL+"/api/v1/downloads/view", "", 200), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Waits) != 1 || v.Waits[0].Why != why {
		t.Fatalf("waits %+v", v.Waits)
	}
}

// NZBGet is handed the file HolyArrs read, so a Source that asks to wait
// stops that send too: the grab waits, NZBGet gets nothing, and the send
// attempt is closed, not left pending.
func TestNZBGetGrabWaitsWhenTheSourceAsks(t *testing.T) {
	w, m, _ := journalWorld(t)
	f, base := startNZBGet(t)
	calls := askingToWait(t, w, 90)
	m.Engine = func(domain.Downloader) (Engine, error) { return NewNZBGet(base, f.user, f.pass, nil), nil }
	run := grabRun(w, 1)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(context.Background(), run); err != nil {
		t.Fatalf("a try was used up: %v", err)
	}
	var pending int
	if err := w.s.Read().QueryRow("SELECT count(*) FROM downloader_attempts WHERE state = 'pending'").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if run.Again() != 90*time.Second || calls.Load() != 1 || f.adds != 0 || pending != 0 || w.slot(t).State != mediafiles.SlotChosen {
		t.Fatalf("waits %v, %d reads, %d adds, %d pending, slot %s", run.Again(), calls.Load(), f.adds, pending, w.slot(t).State)
	}
}
