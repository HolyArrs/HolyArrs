package downloads

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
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

// Each wait in a row is at least twice the last, from a minute, so a Source
// that keeps saying no is read a few times in the hour. The last wait ends by
// the hour after the send was first tried; a wait that would end later is not
// started, and the send fails like any other.
func TestSourceWaitsGrowAndEndByTheHour(t *testing.T) {
	w, m := setup(t)
	ctx := context.Background()
	askingToWait(t, w, 5)
	for _, c := range []struct {
		name  string
		age   time.Duration
		waits int
		want  time.Duration
	}{
		{"first", 0, 0, time.Minute},
		{"second", 0, 1, 2 * time.Minute},
		{"fifth", 0, 4, 16 * time.Minute},
		{"just fits", 43 * time.Minute, 4, 16 * time.Minute},
		{"ends past the hour", 45 * time.Minute, 4, 0},
		{"older than the hour", sourceWaitMost + time.Minute, 0, 0},
	} {
		run := grabRun(w, 1)
		run.Job.CreatedAt = time.Now().Add(-c.age)
		if c.waits > 0 {
			run.Job.Result = map[string]any{"source_waits": float64(c.waits)}
		}
		err := m.HandleGrab(ctx, run)
		if got := run.Again(); got != c.want || (err == nil) != (c.want > 0) {
			t.Errorf("%s: waits %v (error %v), want %v", c.name, got, err, c.want)
		}
		if n, _ := run.Result()["source_waits"].(float64); c.want > 0 && int(n) != c.waits+1 {
			t.Errorf("%s: %v waits counted", c.name, n)
		}
	}
	if len(w.fake.added) != 0 {
		t.Fatalf("added %v", w.fake.added)
	}
	// A Source that asks for longer than the hour is not waited for at all.
	askingToWait(t, w, 7200)
	run := grabRun(w, 1)
	run.Job.CreatedAt = time.Now()
	if err := m.HandleGrab(ctx, run); err == nil || run.Again() != 0 || len(w.fake.added) != 0 {
		t.Fatalf("waits %v for two hours (error %v), added %v", run.Again(), err, w.fake.added)
	}
}

// The grab waits only when every Downloader that answered was told to wait. A
// Downloader that refused for its own reason, or a send that may have been
// accepted, ends the wait.
func TestOnlySourceWait(t *testing.T) {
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
		{"the other refused it", grabFailed{refused, wait}, false},
		{"none", grabFailed{}, false},
		{"only one that did not answer", grabFailed{down}, false},
		{"other", errors.New("boom"), false},
	} {
		if _, ok := onlySourceWait(c.err); ok != c.ok {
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
