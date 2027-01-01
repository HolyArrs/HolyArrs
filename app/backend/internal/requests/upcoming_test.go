package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An approved movie whose release gate is still shut is Upcoming, with the
// gate's date, and the list counts it apart from Processing. Once it is out
// and looked for, it is Processing again.
func TestUpcomingMovieCountsApart(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := context.Background()
	res, err := r.svc.Ask(ctx, r.ana, "693134")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Approve(ctx, res.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || got.TitleID == nil {
		t.Fatalf("approve %+v %v", got, err)
	}
	exec := func(q string, args ...any) {
		if err := r.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE jobs SET state = 'done'")
	exec("UPDATE slots SET state = 'not_out_yet' WHERE item_id IN (SELECT id FROM items WHERE title_id = ?)", *got.TitleID)
	exec("UPDATE titles SET gate_opens_at = '2027-04-22T00:00:00Z' WHERE id = ?", *got.TitleID)
	exec("UPDATE items SET air_date = '2026-12-18T00:00:00Z' WHERE title_id = ?", *got.TitleID)

	m := http.NewServeMux()
	(&AskHandlers{Svc: r.svc, Person: func(*http.Request) Person { return r.ana }}).Routes(m)
	list := func() (View, map[string]int) {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/asks", nil))
		var out struct {
			Asks   []View
			Counts map[string]int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Asks) != 1 {
			t.Fatalf("list %v %s", err, w.Body)
		}
		return out.Asks[0], out.Counts
	}
	v, counts := list()
	if !v.Upcoming() || v.Step.OutAt == nil || v.Step.OutAt.Format("2006-01-02") != "2027-04-22" {
		t.Fatalf("not out yet: step %+v", v.Step)
	}
	if counts["upcoming"] != 1 || counts["processing"] != 0 {
		t.Fatalf("not out yet: counts %v", counts)
	}
	exec("UPDATE slots SET state = 'wanted' WHERE item_id IN (SELECT id FROM items WHERE title_id = ?)", *got.TitleID)
	v, counts = list()
	if v.Upcoming() || counts["upcoming"] != 0 || counts["processing"] != 1 {
		t.Fatalf("out and wanted: step %+v counts %v", v.Step, counts)
	}
}

// A show ask is Upcoming only while none of what it asked for has aired:
// one aired episode still missing makes it Processing.
func TestUpcomingShowOnlyWhenNothingAired(t *testing.T) {
	t.Parallel()
	r := showRig(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		if err := r.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	ana, err := r.svc.AskShow(ctx, r.ana, "tmdb:100", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, ana.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	bo, err := r.svc.AskShow(ctx, r.bo, "tmdb:100", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Approve(ctx, bo.Ask.ID, r.luis, ApproveOptions{}); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE jobs SET state = 'done'")
	exec("UPDATE slots SET state = 'not_out_yet'")
	// One episode of season 2 is out and wanted.
	exec(`UPDATE slots SET state = 'wanted' WHERE id = (SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id
		JOIN parts p ON p.id = i.part_id WHERE p.number = 2 ORDER BY s.id LIMIT 1)`)
	upcoming := func(id int64) bool {
		vs, err := r.svc.Views(ctx, "a.id = ?", id)
		if err != nil || len(vs) != 1 {
			t.Fatalf("views %v %v", vs, err)
		}
		r.svc.AddSteps(ctx, vs, true)
		return vs[0].Upcoming()
	}
	if !upcoming(ana.Ask.ID) {
		t.Error("season 1 has nothing out: want Upcoming")
	}
	if upcoming(bo.Ask.ID) {
		t.Error("season 2 has an aired episode missing: want Processing")
	}
}
