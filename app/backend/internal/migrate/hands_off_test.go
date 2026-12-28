package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// heldLab is a move lab whose queue asks the real part switches, with
// stand-ins for the searches, feed checks and list syncs an import pauses.
type heldLab struct {
	*moveLab
	t    *testing.T
	c    *parts.Control
	runs atomic.Int32
	stop context.CancelFunc
}

var heldKinds = []string{"search_missing", "feed_check", "sync_outside_lists"}

func newHeldLab(t *testing.T) *heldLab {
	parts.Register()
	l := &heldLab{moveLab: newMoveLab(t), t: t}
	for _, k := range heldKinds {
		l.q.Handle(k, func(context.Context, *jobs.Run) error { l.runs.Add(1); return nil })
	}
	return l
}

// start is an app start: the part switches are read again, moves are
// recovered and the queue picks up what waits.
func (l *heldLab) start() {
	l.t.Helper()
	ctx := context.Background()
	l.c = &parts.Control{Store: l.st, Reg: jobs.NewRegistry()}
	if err := l.c.Load(ctx); err != nil {
		l.t.Fatal(err)
	}
	l.q.SetGate(l.c)
	if err := l.mv.Recover(ctx); err != nil {
		l.t.Fatal(err)
	}
	app, stop := context.WithCancel(ctx)
	l.stop = stop
	if err := l.q.Start(app); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { stop(); l.q.Stop() })
}

func (l *heldLab) shutDown() { l.stop(); l.q.Stop() }

func (l *heldLab) handsOff(on bool) {
	l.t.Helper()
	if err := parts.SetHandsOff(context.Background(), l.st, l.c, on, domain.System); err != nil {
		l.t.Fatal(err)
	}
}

func (l *heldLab) begin() int64 {
	l.t.Helper()
	mv, err := l.mv.Start(context.Background(), l.snaps, Choices{PathRules: l.rules, People: l.people}, PlanHash(l.plan(l.t)), domain.Actor{Kind: "user", ID: 1})
	if err != nil {
		l.t.Fatal(err)
	}
	return mv.ID
}

func (l *heldLab) until(what string, ok func() bool) {
	l.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	l.t.Fatal("never happened: " + what)
}

// othersRun queues one of each paused kind and waits until all have run.
func (l *heldLab) othersRun(when string) {
	l.t.Helper()
	want := l.runs.Load() + int32(len(heldKinds))
	l.queueOthers()
	l.until("searches, feed checks and list syncs run "+when, func() bool { return l.runs.Load() == want })
}

func (l *heldLab) queueOthers() {
	l.t.Helper()
	for _, k := range heldKinds {
		if _, _, err := l.q.Enqueue(context.Background(), k, nil, nil, "", domain.System); err != nil {
			l.t.Fatal(err)
		}
	}
}

func (l *heldLab) state(id int64) Move {
	l.t.Helper()
	mv, err := GetMove(context.Background(), l.st, id)
	if err != nil {
		l.t.Fatal(err)
	}
	return mv
}

// held is what the import page and the list of earlier imports are told.
func (l *heldLab) held() bool {
	l.t.Helper()
	one, all := l.heldAnswers(false)
	if one != all {
		l.t.Fatalf("held: %v on the import, %v in the list", one, all)
	}
	return one
}

func (l *heldLab) heldAnswers(safeMode bool) (one, all bool) {
	l.t.Helper()
	r := webserver.NewRouter()
	(&Handlers{Store: l.st, Mover: func() *Mover { return l.mv }, SafeMode: func() bool { return safeMode }}).Routes(r)
	get := func(path string, out any) {
		l.t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req = req.WithContext(webserver.ContextWith(req.Context(), webserver.Caller{UserID: 1, Name: "owner", Role: webserver.RoleOwner, Via: "session"}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil || rec.Code != http.StatusOK {
			l.t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	var page struct{ Move Move }
	var list struct{ Moves []Move }
	get("/api/v1/migrate/moves/1", &page)
	get("/api/v1/migrate/moves", &list)
	if len(list.Moves) != 1 {
		l.t.Fatalf("%d imports listed, want 1", len(list.Moves))
	}
	return page.Move.Held, list.Moves[0].Held
}

// finishes turns the mode off and checks the import then ends whole.
func (l *heldLab) finishes(id int64) {
	l.t.Helper()
	l.handsOff(false)
	l.until("the import ends", func() bool { s := l.state(id).State; return s == "done" || s == "failed" })
	mv := l.state(id)
	if mv.State != "done" || mv.Report == nil || mv.Report.Counts[ResFailed] != 0 {
		l.t.Fatalf("the import ended %s: %+v", mv.State, mv.Report)
	}
	if n := l.count(l.t, "SELECT count(*) FROM files"); n != 1 {
		l.t.Fatalf("%d files in the Library, want the one the import brings", n)
	}
	if l.held() {
		l.t.Fatal("a finished import still says it waits")
	}
}

// Hands-off mode goes on while an import runs and the app restarts: the import
// waits for the mode, says so, and holds nothing else up, also after another
// restart. It ends once the mode is off.
func TestImportCutOffInHandsOffModeHoldsNothingUp(t *testing.T) {
	l := newHeldLab(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	l.mv.PartOn = func(string) bool {
		once.Do(func() { close(entered) })
		<-release
		return true
	}
	id := l.begin()
	l.start()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the import never started")
	}
	l.handsOff(true)
	if l.held() {
		t.Fatal("an import that runs says it waits")
	}
	l.stop()
	close(release)
	l.q.Stop()

	l.start()
	l.othersRun("after the restart")
	if !l.held() {
		t.Fatal("the pages are not told that the import waits for hands-off mode")
	}
	if one, all := l.heldAnswers(true); one || all {
		t.Fatal("safe mode blames hands-off mode")
	}
	l.shutDown()
	l.start()
	l.othersRun("after a second restart")
	if s := l.state(id).State; s != "running" {
		t.Fatalf("the import is %s in hands-off mode", s)
	}
	// It is still unfinished, so no other import or undo may start.
	if _, err := l.mv.Start(context.Background(), l.snaps, Choices{PathRules: l.rules, People: l.people}, PlanHash(l.plan(t)), domain.System); !errors.Is(err, ErrMoveBusy) {
		t.Fatalf("a second import: %v, want %v", err, ErrMoveBusy)
	}
	if _, err := l.mv.StartUndo(context.Background(), id, domain.System); !errors.Is(err, ErrMoveBusy) {
		t.Fatalf("an undo: %v, want %v", err, ErrMoveBusy)
	}
	l.finishes(id)
	l.othersRun("after the import")
}

// Hands-off mode goes on before a queued import starts.
func TestImportQueuedInHandsOffModeHoldsNothingUp(t *testing.T) {
	l := newHeldLab(t)
	id := l.begin()
	l.handsOff(true)
	l.start()
	l.othersRun("while the import waits")
	if s := l.state(id).State; s != "queued" {
		t.Fatalf("the import is %s in hands-off mode", s)
	}
	if !l.held() {
		t.Fatal("the pages are not told that the import waits for hands-off mode")
	}
	l.finishes(id)
}

// Hands-off mode does not hold an undo: it ends, and what it paused runs.
func TestUndoEndsInHandsOffMode(t *testing.T) {
	l := newHeldLab(t)
	id := l.begin()
	l.start()
	l.until("the import ends", func() bool { return l.state(id).State == "done" })
	l.shutDown()
	if _, err := l.mv.StartUndo(context.Background(), id, domain.Actor{Kind: "user", ID: 1}); err != nil {
		t.Fatal(err)
	}
	l.handsOff(true)
	if l.held() {
		t.Fatal("an undo says it waits for hands-off mode")
	}
	l.queueOthers()
	l.start()
	l.until("the undo ends", func() bool { return l.state(id).State == "undone" })
	l.until("the paused work runs", func() bool { return l.runs.Load() == int32(len(heldKinds)) })
}
