package mediaservers

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Several titles are marked Keep in one call: they leave the Leaving soon
// list at once, a title that is gone is not counted, and the others stay as
// they were.
func TestKeepManyTitles(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 4)
	ctx := context.Background()
	other, left, gone := addMovie(t, w, "Second"), addMovie(t, w, "Third"), addMovie(t, w, "Gone")
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET state = 'removed' WHERE id = ?", gone)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	saveRule(t, w, CleanupRule{GraceDays: 5, Conditions: CleanupConditions{LastWatchedDays: intp(0)}})
	if res, _ := c.Run(ctx, domain.System); res.Marked != 1 {
		t.Fatalf("not marked: %+v", res)
	}
	do := cleanupMux(w, c)
	kept := func(id int64) bool {
		k, err := mediafiles.TitleKeep(ctx, w.s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	ids := func(list ...int64) string {
		var s []string
		for _, id := range list {
			s = append(s, strconv.FormatInt(id, 10))
		}
		return strings.Join(s, ",")
	}

	rec := do(nil, "POST", "/api/v1/titles/keep", `{"keep":true,"ids":[`+ids(movie, other, other, gone, 999999)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"applied":2`) {
		t.Fatalf("keep: %d %s", rec.Code, rec.Body)
	}
	if !kept(movie) || !kept(other) || kept(left) {
		t.Fatal("the wrong titles were marked")
	}
	if marks, _ := listCleanupMarks(ctx, w.s.Read()); len(marks) != 0 {
		t.Fatalf("a kept title is still leaving: %v", marks)
	}

	if rec = do(nil, "POST", "/api/v1/titles/keep", `{"keep":false,"ids":[`+ids(movie, other)+`]}`); rec.Code != http.StatusOK || kept(movie) || kept(other) {
		t.Fatalf("allow again: %d %s", rec.Code, rec.Body)
	}
}

// Episodes of a kept show leave the Leaving soon list too.
func TestKeepManyTakesOffEpisodes(t *testing.T) {
	w, show, _, c, _ := episodeWorld(t)
	ctx := context.Background()
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 7, Conditions: CleanupConditions{KeepNewest: intp(1)}})
	if res, _ := c.Run(ctx, domain.System); res.Marked != 3 {
		t.Fatalf("not marked: %+v", res)
	}
	if rec := cleanupMux(w, c)(nil, "POST", "/api/v1/titles/keep", `{"keep":true,"ids":[`+strconv.FormatInt(show, 10)+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("keep: %d %s", rec.Code, rec.Body)
	}
	if marks, _ := listEpisodeMarks(ctx, w.s.Read()); len(marks) != 0 {
		t.Fatalf("Keep left marks: %v", marks)
	}
}

func TestKeepManyRefusesABadCall(t *testing.T) {
	w, movie, c, _ := cleanupWorld(t, 0)
	do := cleanupMux(w, c)
	id := strconv.FormatInt(movie, 10)
	for name, body := range map[string]string{
		"no ids":        `{"keep":true,"ids":[]}`,
		"no keep":       `{"ids":[` + id + `]}`, // left out by mistake, it must not open titles to the rules
		"not JSON":      `{"ids":`,
		"more than max": `{"keep":true,"ids":[` + strings.TrimSuffix(strings.Repeat(id+",", library.BulkMax+1), ",") + `]}`,
	} {
		if rec := do(nil, "POST", "/api/v1/titles/keep", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if got := accounts.RoutePerms["POST /api/v1/titles/keep"]; got != webserver.NeedUsers {
		t.Errorf("permission %q, want the same as one title's Keep", got)
	}
}
