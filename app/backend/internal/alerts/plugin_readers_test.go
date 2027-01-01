package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// person adds somebody with an account; email is what they have in My account.
func (r *mailRig) person(name, email string, ageLimit bool) int64 {
	r.t.Helper()
	var id int64
	err := r.s.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO users (name, password_hash, role, state, perms, created_at, created_by, updated_at, updated_by)
			VALUES (?, '', 'member', 'active', '[]', '', 'test', '', 'test')`, name)
		if err == nil {
			id, err = res.LastInsertId()
		}
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.people = append(r.people, ReaderPerson{ID: id, Name: name, Email: email, AgeLimit: ageLimit})
	r.snd.People = func(context.Context) ([]ReaderPerson, error) { return r.people, nil }
	return id
}

func (r *mailRig) list() []Reader {
	r.t.Helper()
	var v struct{ Readers []Reader }
	if code, out := r.owner("GET", "", ""); code != 200 || json.Unmarshal([]byte(out), &v) != nil {
		r.t.Fatalf("list: %d %s", code, out)
	}
	return v.Readers
}

// who is the addresses a plugin's email would go to.
func (r *mailRig) who() string {
	r.t.Helper()
	rs, _, err := r.snd.readers(context.Background(), "letter")
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, x := range rs {
		out = append(out, x.addr)
	}
	return strings.Join(out, " ")
}

func (r *mailRig) mine(userID int64, on bool) *bool {
	r.t.Helper()
	ctx := context.Background()
	if err := r.s.Write(ctx, func(tx *sql.Tx) error { return SaveMyPluginEmail(tx, userID, on, time.Now()) }); err != nil {
		r.t.Fatal(err)
	}
	got, err := MyPluginEmail(ctx, r.s.Read(), userID)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// Everybody starts off, and only the owner turns somebody on.
func TestReadersStartOff(t *testing.T) {
	r := newMailRig(t)
	r.alert("News", 25, "cy@example.test", MomentPluginEmail)
	ana, bo := r.person("Ana", "ana@example.test", true), r.person("Bo", "", false)
	if got := r.who(); got != "cy@example.test" {
		t.Fatalf("before the owner chose: %s", got)
	}
	if on := r.mine(ana, true); on != nil || r.who() != "cy@example.test" {
		t.Errorf("a person turned themselves on: %v, %s", on, r.who())
	}
	for _, c := range []struct {
		body string
		code int
	}{
		{fmt.Sprintf(`{"user_id":%d,"on":true}`, ana), 200},
		{fmt.Sprintf(`{"user_id":%d,"on":true}`, bo), 400},                             // no address yet
		{fmt.Sprintf(`{"user_id":%d,"on":true,"address":"bo@example.test"}`, bo), 400}, // that's theirs to add
		{`{"address":"no"}`, 400},
		{`{"address":"ana@example.test"}`, 409},
		{`{"user_id":99,"on":true}`, 404},
		{`{"id":99,"on":true}`, 404},
		{`{"id":1,"address":"x@example.test"}`, 400},
		{`{"on":true}`, 400},
	} {
		if code, out := r.owner("PUT", "", c.body); code != c.code {
			t.Errorf("%s: %d %s, want %d", c.body, code, out, c.code)
		}
	}
	l := r.list()
	if len(l) != 3 || r.who() != "ana@example.test cy@example.test" || !l[0].On || !l[0].AgeLimit || l[1].On || l[1].Address != "" || l[2].UserID != 0 {
		t.Errorf("%s, list %+v", r.who(), l)
	}
}

// A changed address keeps the switch and the id plugins know. Without one
// nothing is sent, and the owner can still turn them off.
func TestReadersAddress(t *testing.T) {
	r := newMailRig(t)
	r.alert("News", 25, "cy@example.test", MomentPluginEmail)
	bo := r.person("Bo", "bo@example.test", false)
	turn := func(on bool, want int) {
		t.Helper()
		if code, out := r.owner("PUT", "", fmt.Sprintf(`{"user_id":%d,"on":%v}`, bo, on)); code != want {
			t.Fatalf("on %v: %d %s, want %d", on, code, out, want)
		}
	}
	turn(true, 200)
	id := r.ids()[0]
	r.people[0].Email = ""
	if got := r.who(); got != "cy@example.test" || !r.list()[0].On {
		t.Errorf("without an address: %s, list %+v", got, r.list()[0])
	}
	r.people[0].Email = "new@example.test"
	if got := r.who(); got != "new@example.test cy@example.test" || r.ids()[0] != id {
		t.Errorf("after a change: %s, list %+v", got, r.list()[0])
	}
	r.people[0].Email = ""
	turn(false, 200)
	turn(true, 400)
	r.people[0].Email = "new@example.test"
	turn(true, 200)
	// The same address twice gets one email.
	r.people[0].Email = "CY@example.test"
	if got := r.who(); got != "CY@example.test" {
		t.Errorf("one address in two places: %s", got)
	}
}

// The email in My account can be anybody's: leaving stops nobody else's.
func TestReadersLeaveOnlyThemselves(t *testing.T) {
	r := newMailRig(t)
	r.alert("News", 25, "friend@example.test", MomentPluginEmail)
	bo, ana := r.person("Bo", "friend@example.test", false), r.person("Ana", "ana@example.test", false)
	if code, out := r.owner("PUT", "", fmt.Sprintf(`{"user_id":%d,"on":true}`, ana)); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	if on := r.mine(bo, false); on != nil {
		t.Errorf("somebody who was never on has a switch: %v", *on)
	}
	r.people[1].Email = "friend@example.test"
	r.mine(ana, false)
	if l := r.list(); r.who() != "friend@example.test" || !l[2].On || l[2].LeftAt != nil {
		t.Errorf("%q, list %+v", r.who(), l)
	}
}

// The first Alert that is on and has the tick sends. Without one, nothing.
func TestReadersNeedATickedAlert(t *testing.T) {
	r := newMailRig(t)
	from := func() string {
		rs, ready, err := r.snd.readers(context.Background(), "letter")
		if err != nil {
			t.Fatal(err)
		}
		if !ready || len(rs) != 1 {
			return fmt.Sprint(ready, len(rs))
		}
		return rs[0].alert.Name
	}
	off := func(a domain.Alert) {
		if err := r.s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE alerts SET enabled = 0 WHERE id = ?", a.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	r.reader("cy@example.test")
	r.alert("Other", 25, "staff@example.test")
	if got := from(); got != "false 0" {
		t.Errorf("no Alert has the tick: %s", got)
	}
	add := func(name string) domain.Alert {
		a, err := Add(context.Background(), r.s, r.v, Input{Name: name, Kind: "email", SMTPHost: "127.0.0.1", SMTPPort: 25, SMTPSecurity: "none",
			SMTPFrom: "news@example.test", AllowLocal: &yes, Moments: []string{MomentPluginEmail}}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	one, two := add("One"), add("Two")
	if got := from(); got != "One" {
		t.Errorf("two Alerts: %s sends", got)
	}
	off(one)
	if got := from(); got != "Two" {
		t.Errorf("the first one is off: %s sends", got)
	}
	off(two)
	if got := from(); got != "false 0" {
		t.Errorf("both are off: %s", got)
	}
}

// Somebody the owner turned on can leave and come back; the owner sees that
// they left. Once the owner turned them off, they can't come back.
func TestReadersLeave(t *testing.T) {
	r := newMailRig(t)
	r.alert("News", 25, "cy@example.test", MomentPluginEmail)
	ana := r.person("Ana", "", false)
	turn := func(on bool) {
		if code, out := r.owner("PUT", "", fmt.Sprintf(`{"user_id":%d,"on":%v}`, ana, on)); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
	}
	r.people[0].Email = "ana@example.test"
	turn(true)
	if on := r.mine(ana, false); on == nil || *on || r.who() != "cy@example.test" {
		t.Fatalf("left, but %v, %s", on, r.who())
	}
	if l := r.list(); l[0].LeftAt == nil || l[1].LeftAt != nil {
		t.Errorf("the list doesn't say who left: %+v", l)
	}
	if on := r.mine(ana, true); on == nil || !*on || r.who() != "ana@example.test cy@example.test" || r.list()[0].LeftAt != nil {
		t.Errorf("came back, but %v, %s", on, r.who())
	}
	// The owner's off counts, also from a page that still shows them on.
	r.mine(ana, false)
	turn(false)
	if on := r.mine(ana, true); on != nil || r.who() != "cy@example.test" || r.list()[0].LeftAt != nil {
		t.Errorf("the owner turned them off, but %v, %s", on, r.who())
	}
	id := r.list()[1].ID
	if code, _ := r.owner("DELETE", fmt.Sprintf("/%d", id), ""); code != 200 || len(r.list()) != 1 {
		t.Errorf("remove: %d", code)
	}
	r.reader("new@example.test")
	if l := r.list(); l[1].ID <= id {
		t.Errorf("a removed reader's id was handed out again: %d", l[1].ID)
	}
	if code, _ := r.owner("DELETE", fmt.Sprintf("/%d", r.list()[0].ID), ""); code != 404 {
		t.Errorf("a person can be removed from the list: %d", code)
	}
}
