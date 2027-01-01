package arrapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

func (r *phoneRig) callAs(side, method, path, body string, who webserver.Caller) (int, []byte) {
	r.t.Helper()
	h := Sonarr(r.deps())
	if side == "radarr" {
		h = Radarr(r.deps())
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/"+side+"/api/v3/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(webserver.ContextWith(req.Context(), who))
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, b
}

func TestPhoneGrabOverRulesAndGuards(t *testing.T) {
	r := newPhoneRig(t)
	_, items := r.show("Lab Show", "4242", true, 3, func(k int) string { return pinDay(-k) })
	s1, s2, s3 := r.slotOf(items[0]), r.slotOf(items[1]), r.slotOf(items[2])
	movie := r.movie("Lab Movie", "693134", 1)
	var movieSlot int64
	if err := r.st.Read().QueryRow(`SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ? LIMIT 1`, movie).Scan(&movieSlot); err != nil {
		t.Fatal(err)
	}
	person := webserver.Caller{UserID: 7, Name: "Alex", Role: webserver.RoleMember, Perms: []webserver.Perm{webserver.PermManageLibrary}}
	grabBody := func(rel int64) string {
		return fmt.Sprintf(`{"guid":"%s%d","indexerId":%d}`, guidPrefix, rel, r.src)
	}
	checkChosenEvent := func(slotID int64, wantReason string) {
		t.Helper()
		evs, _, err := r.st.Events(context.Background(), database.EventFilter{
			Kinds:   []string{sources.EventChosenByHand},
			SlotIDs: []int64{slotID},
			Limit:   10,
		})
		if err != nil || len(evs) == 0 {
			t.Fatalf("events for slot %d: len=%d err=%v", slotID, len(evs), err)
		}
		ev := evs[0]
		dataBytes, _ := json.Marshal(ev.Data)
		dataJSON := string(dataBytes)
		if forced, _ := ev.Data["forced"].(bool); !forced {
			t.Fatalf("expected forced=true in event data: %s", dataJSON)
		}
		if !strings.Contains(dataJSON, wantReason) {
			t.Fatalf("expected %q in event data: %s", wantReason, dataJSON)
		}
		if ev.Actor.Kind != "user" || ev.Actor.ID != 7 {
			t.Fatalf("expected actor user:7 in event, got %+v", ev.Actor)
		}
	}

	// Single episode refused by Pick rules succeeds and records the override and actor.
	epRefused := r.release(nil, "Lab.Show.S01E01.720p.HDTV.x264-OLD", "refused", false, []int64{s1},
		`{"step":"hard","rule":"min_step","effect":"fail","detail":"720p HDTV is below the lowest step"}`, "")
	if st, b := r.callAs("sonarr", "POST", "release", grabBody(epRefused), person); st != http.StatusOK {
		t.Fatalf("episode grab over rules: %d %s", st, b)
	}
	var state string
	_ = r.st.Read().QueryRow("SELECT state FROM slots WHERE id = ?", s1).Scan(&state)
	if state != "chosen" {
		t.Fatalf("episode slot state = %s, want chosen", state)
	}
	checkChosenEvent(s1, "720p HDTV is below the lowest step")

	// Season pack refused by Pick rules chooses both matching slots and records the override.
	packRefused := r.release(nil, "Lab.Show.S01.720p.HDTV.x264-OLD", "refused", false, []int64{s2, s3},
		`{"step":"hard","rule":"min_step","effect":"fail","detail":"720p HDTV is below the lowest step"}`, "")
	if st, b := r.callAs("sonarr", "POST", "release", grabBody(packRefused), person); st != http.StatusOK {
		t.Fatalf("season pack grab over rules: %d %s", st, b)
	}
	for _, sid := range []int64{s2, s3} {
		_ = r.st.Read().QueryRow("SELECT state FROM slots WHERE id = ?", sid).Scan(&state)
		if state != "chosen" {
			t.Fatalf("pack slot %d state = %s, want chosen", sid, state)
		}
		checkChosenEvent(sid, "720p HDTV is below the lowest step")
	}

	// Movie refused by Pick rules succeeds and records the override.
	movieRefused := r.release(nil, "Lab.Movie.2020.720p.HDTV.x264-OLD", "refused", false, []int64{movieSlot},
		`{"step":"hard","rule":"min_step","effect":"fail","detail":"720p HDTV is below the lowest step"}`, "")
	if st, b := r.callAs("radarr", "POST", "release", grabBody(movieRefused), person); st != http.StatusOK {
		t.Fatalf("movie grab over rules: %d %s", st, b)
	}
	_ = r.st.Read().QueryRow("SELECT state FROM slots WHERE id = ?", movieSlot).Scan(&state)
	if state != "chosen" {
		t.Fatalf("movie slot state = %s, want chosen", state)
	}
	checkChosenEvent(movieSlot, "720p HDTV is below the lowest step")

	// Reset movie slot so guard tests start from wanted.
	r.exec("UPDATE slots SET state = 'wanted' WHERE id = ?", movieSlot)

	// Turned-down release is still refused.
	turnedDown := r.exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, size, published_at, seeders, peers,
		parsed, matched_slot_ids, verdict, found_by, state) VALUES (?, '{}', ?, '{}', ?, 'Lab.Movie.2020.1080p.WEB-DL-BAD', 'x', 'torrent', 1500000000, ?, 10, 1,
		'{}', ?, '{"passed":false,"turned_down_reason":"bad audio"}', 'hand_search', 'turned_down')`,
		pinStamp, pinStamp, r.src, pinDay(-1), fmt.Sprintf("[%d]", movieSlot))
	if st, b := r.callAs("radarr", "POST", "release", grabBody(turnedDown), person); st != http.StatusConflict {
		t.Fatalf("turned-down grab: %d %s, want 409", st, b)
	}

	// Release flagged as dangerous files is still refused.
	dangerous := r.exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, size, published_at, seeders, peers,
		parsed, matched_slot_ids, verdict, found_by, state) VALUES (?, '{}', ?, '{}', ?, 'Lab.Movie.2020.1080p.EXE-BAD', 'x', 'torrent', 1500000000, ?, 10, 1,
		'{}', ?, '{"passed":false,"dangerous_files":true}', 'hand_search', 'refused')`,
		pinStamp, pinStamp, r.src, pinDay(-1), fmt.Sprintf("[%d]", movieSlot))
	if st, b := r.callAs("radarr", "POST", "release", grabBody(dangerous), person); st != http.StatusConflict {
		t.Fatalf("dangerous grab: %d %s, want 409", st, b)
	}

	// Source over its pick limit is still refused.
	r.exec(`UPDATE sources SET limits = '{"grabs_per_window":1}' WHERE id = ?`, r.src)
	limited := r.release(nil, "Lab.Movie.2020.720p.HDTV.x264-LIM", "refused", false, []int64{movieSlot},
		`{"step":"hard","rule":"min_step","effect":"fail","detail":"720p HDTV is below the lowest step"}`, "")
	if st, b := r.callAs("radarr", "POST", "release", grabBody(limited), person); st != http.StatusConflict {
		t.Fatalf("limited source grab: %d %s, want 409", st, b)
	}
	_ = r.st.Read().QueryRow("SELECT state FROM slots WHERE id = ?", movieSlot).Scan(&state)
	if state != "wanted" {
		t.Fatalf("guarded grabs moved movie slot to %s", state)
	}
}

func TestPhoneGrabRequiresManageLibraryPermission(t *testing.T) {
	r := newPhoneRig(t)
	h := &Handlers{Deps: r.deps()}
	router := webserver.NewRouter()
	h.Routes(router)
	for _, pat := range []string{"POST /sonarr/", "POST /radarr/"} {
		rt, ok := router.Route(pat)
		if !ok || rt.Perm != webserver.PermManageLibrary {
			t.Fatalf("route %s: ok=%v perm=%q, want %q", pat, ok, rt.Perm, webserver.PermManageLibrary)
		}
	}
}
