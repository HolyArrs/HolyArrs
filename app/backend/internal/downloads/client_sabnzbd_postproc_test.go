package downloads

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// postprocJobs are the jobs of the recorded finished list, by id.
func postprocJobs(t *testing.T) map[string]Job {
	t.Helper()
	var h sabHistory
	if err := json.Unmarshal([]byte(recorded(t, "history-postproc.json")), &h); err != nil {
		t.Fatal(err)
	}
	out := map[string]Job{}
	for _, x := range h.History.Slots {
		out[x.ID] = x.job()
	}
	return out
}

// SABnzbd lists a job it gave up on as Queued until its turn to be processed
// comes. It must show under Problems, apart from jobs that really wait or work.
func TestSabnzbdPostprocRows(t *testing.T) {
	t.Parallel()
	jobs := postprocJobs(t)
	sab := domain.Downloader{Writable: true, ID: 3, Name: "S", Adapter: "sabnzbd", Protocol: "usenet"}
	for id, want := range map[string]struct {
		hint, stage string
		progress    float64
	}{
		"aborted":    {"incomplete", "failed", 0},
		"translated": {"incomplete", "failed", 0},
		"encrypted":  {"client_failed", "failed", 0},
		"waiting":    {"pp_waiting", "importing", 1},
		"empty":      {"pp_waiting", "importing", 1},
		"verifying":  {"verifying", "importing", 1},
		"repairing":  {"repairing", "importing", 1},
		"extracting": {"unpacking", "importing", 1},
	} {
		r := clientRow(sab, jobs[id])
		if r.ClientHint != want.hint || stageOf(r) != want.stage || r.Progress != want.progress {
			t.Errorf("%s: hint %q stage %q progress %v, want %+v", id, r.ClientHint, stageOf(r), r.Progress, want)
		}
		b, _ := json.Marshal(r)
		for _, leak := range []string{"SECRET", "http", "encryption", "not-complete"} {
			if strings.Contains(string(b), leak) {
				t.Errorf("%s: the row carries %q: %s", id, leak, b)
			}
		}
	}
}

// The sync keeps following a job SABnzbd gave up on until SABnzbd itself says
// Failed, at full progress so that the stall clock never runs on it.
func TestSabnzbdPostprocKeepsState(t *testing.T) {
	t.Parallel()
	for id, j := range postprocJobs(t) {
		if j.State != StateDownloading || j.Progress != 1 {
			t.Errorf("%s: state %q progress %v", id, j.State, j.Progress)
		}
	}
}

// The queue's own Queued is a job waiting to download, whatever the finished
// list means by that word.
func TestSabnzbdQueuedInTheQueueStillWaits(t *testing.T) {
	t.Parallel()
	r := clientRow(domain.Downloader{ID: 3, Adapter: "sabnzbd", Protocol: "usenet"}, Job{ID: "q", State: StateQueued, Detail: "Queued"})
	if r.ClientHint != "" || stageOf(r) != "queued" {
		t.Fatalf("hint %q stage %q", r.ClientHint, stageOf(r))
	}
}

// HolyArrs' own SABnzbd downloads say the same as jobs it did not send, for
// people who may not manage the Library too. Other Downloaders' rows are left alone.
func TestDownloadsViewOwnSabnzbdStep(t *testing.T) {
	t.Parallel()
	x := seed41(t, mediafiles.SlotDownloading, "downloading")
	var did int64
	var ext string
	if err := x.s.Read().QueryRow("SELECT downloader_id, external_id FROM downloads").Scan(&did, &ext); err != nil {
		t.Fatal(err)
	}
	exec41(t, x.s, "UPDATE downloads SET progress = 1")
	x.dl.DLSync = &Sync{Store: &Store{}, DB: x.s}
	jobs := postprocJobs(t)
	for _, c := range []struct {
		adapter, job, hint, stage string
		progress                  float64
	}{
		{"sabnzbd", "aborted", "incomplete", "failed", 0},
		{"sabnzbd", "waiting", "pp_waiting", "importing", 1},
		{"sabnzbd", "verifying", "verifying", "importing", 1},
		{"nzbget", "verifying", "", "importing", 1},
	} {
		exec41(t, x.s, "UPDATE downloaders SET protocol = 'usenet', adapter = '"+c.adapter+"'")
		j := jobs[c.job]
		j.ID = ext
		x.dl.DLSync.Store.Apply(did, 0, "", []Job{j}, time.Now())
		rows := view(t, x.srv.URL+"/api/v1/downloads/view").Downloads
		if len(rows) != 1 {
			t.Fatalf("rows %+v", rows)
		}
		if r := rows[0]; r.ClientHint != c.hint || stageOf(r) != c.stage || r.Progress != c.progress {
			t.Errorf("%s %s: hint %q stage %q progress %v", c.adapter, c.job, r.ClientHint, stageOf(r), r.Progress)
		}
	}
}

// Queued with a fail message, then Failed: many polls of the first do nothing,
// and the second removes the job and searches again exactly once.
func TestSabnzbdAbortedActsOnceWhenFailed(t *testing.T) {
	w, m := setup(t)
	letChange(t, m)
	m.StallAfter, m.ActAfter = 10*time.Minute, 10*time.Minute
	ctx := context.Background()
	var mu sync.Mutex
	status, deletes := "", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		switch mode := q.Get("mode"); {
		case q.Get("name") == "delete":
			if mode == "history" {
				deletes++
			}
			_, _ = w.Write([]byte(`{"status":true}`))
		case mode == "version":
			_, _ = w.Write([]byte(`{"version":"5.1.3"}`))
		case mode == "get_cats":
			_, _ = w.Write([]byte(`{"categories":["*","movies"]}`))
		case mode == "addurl" || mode == "addfile":
			_, _ = w.Write([]byte(`{"status":true,"nzo_ids":["sab-1"]}`))
		case mode == "history" && status != "":
			fmt.Fprintf(w, `{"history":{"noofslots":1,"last_history_update":1,"slots":[{"nzo_id":"sab-1","name":"Gone.Job","category":"movies","bytes":0,
				"status":%q,"fail_message":"Aborted, cannot be completed - https://sabnzbd.org/not-complete","action_line":""}]}}`, status)
		case mode == "history":
			_, _ = w.Write([]byte(`{"history":{"noofslots":0,"last_history_update":1,"slots":[]}}`))
		default:
			_, _ = w.Write([]byte(`{"queue":{"status":"Idle","kbpersec":"0","noofslots_total":0,"slots":[]}}`))
		}
	}))
	t.Cleanup(srv.Close)
	m.FromVault = func(context.Context, int64) (string, error) { return sabKey, nil }
	var ref, relID int64
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO secrets (kind, value, created_at, created_by, updated_at, updated_by) VALUES ('downloader_key', 'sealed', '', '{}', '', '{}')`)
		if err != nil {
			return err
		}
		ref, err = res.LastInsertId()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.addDownloader(t, &domain.Downloader{Writable: true, Name: "SAB", Adapter: "sabnzbd", Protocol: "usenet", URL: srv.URL, Category: "movies", Priority: 1, AllowLocal: true, SecretRef: &ref})
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		r := &domain.Release{SourceID: 1, Name: "Gone.Job", LinkRef: "http://fake-indexer/q.nzb", Protocol: "usenet",
			Size: 100 << 20, Flags: []string{}, Parsed: map[string]any{}, MatchedSlotIDs: []int64{w.slotID}, Verdict: map[string]any{}, FoundBy: "auto_search", State: "chosen"}
		if _, err := database.Insert(tx, "releases", r, domain.System); err != nil {
			return err
		}
		relID = r.ID
		_, err := tx.Exec("UPDATE slots SET chosen_release_id = ? WHERE id = ?", r.ID, w.slotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dlID, err := m.Grab(ctx, w.slotID, relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	poll := func(s string, n int) {
		mu.Lock()
		status = s
		mu.Unlock()
		for range n {
			w.clock = w.clock.Add(time.Minute)
			if _, err := m.SyncOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	poll("Queued", 30)
	if d := w.download(t, dlID); d.State != "downloading" || deletes != 0 || len(w.failedSlots) != 0 {
		t.Fatalf("still Queued: state %q, %d deletes, searched %v", d.State, deletes, w.failedSlots)
	}
	poll("Failed", 5)
	if d := w.download(t, dlID); d.State != "failed" || deletes != 1 || len(w.failedSlots) != 1 {
		t.Fatalf("Failed: state %q, %d deletes, searched %v", d.State, deletes, w.failedSlots)
	}
}

// The live patch of an own row carries the step, clears it once the job is
// processed, and adds nothing for another Downloader.
func TestOwnNumbersCarrySabnzbdStep(t *testing.T) {
	t.Parallel()
	j := postprocJobs(t)["aborted"]
	sab, nzb := domain.Downloader{Adapter: "sabnzbd"}, domain.Downloader{Adapter: "nzbget"}
	m := ownNumbers(sab, j)
	if m["client_hint"] != "incomplete" || m["progress"] != 0.0 {
		t.Fatalf("aborted: %v", m)
	}
	next := changed(m, ownNumbers(sab, Job{State: StateFinished, Detail: "Completed", Progress: 1}))
	if v, ok := next["client_hint"]; !ok || v != nil || next["progress"] != 1.0 {
		t.Fatalf("processed: %v", next)
	}
	if h := ownNumbers(nzb, Job{State: StateDownloading, Detail: "UNPACKING", Progress: 1})["client_hint"]; h != nil {
		t.Fatalf("another Downloader: %v", h)
	}
}
