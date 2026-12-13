package accounts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// sharePlex is fakePlex plus the sharing calls of plex.tv, answering the
// owner and the invited person by their tokens.
type sharePlex struct {
	*fakePlex
	mu       sync.Mutex
	shared   []string // library ids and invited id of each share
	accepted int
	removed  []string
	has      bool // the person already sees the server
	refuse   bool
}

const ownerTok = "owner-tok"

func newSharePlex(t *testing.T) *sharePlex {
	p := &sharePlex{fakePlex: newFakePlex(t)}
	base := p.fakePlex.srv.Config.Handler
	m := http.NewServeMux()
	m.Handle("/", base)
	m.HandleFunc("GET /api/v2/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") == ownerTok {
			_, _ = w.Write([]byte(`{"id":1,"username":"boss"}`))
			return
		}
		base.ServeHTTP(w, r)
	})
	m.HandleFunc("GET /api/v2/resources", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.has {
			_, _ = w.Write([]byte(`[{"clientIdentifier":"mine-1","provides":"server"}]`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	owner := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Plex-Token") != ownerTok {
				http.Error(w, "no", 401)
				return
			}
			h(w, r)
		}
	}
	m.HandleFunc("GET /api/servers/mine-1", owner(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<MediaContainer><Server machineIdentifier="mine-1"><Section id="501" key="1" title="Movies"/><Section id="502" key="2" title="Shows"/></Server></MediaContainer>`))
	}))
	m.HandleFunc("POST /api/servers/mine-1/shared_servers", owner(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.refuse {
			http.Error(w, "no", 422)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Shared struct {
				IDs     []int `json:"library_section_ids"`
				Invited int   `json:"invited_id"`
			} `json:"shared_server"`
		}
		_ = json.Unmarshal(b, &body)
		out, _ := json.Marshal(body.Shared)
		p.shared = append(p.shared, string(out))
		w.WriteHeader(http.StatusCreated)
	}))
	m.HandleFunc("GET /api/servers/mine-1/shared_servers", owner(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<MediaContainer><SharedServer id="77" userID="4242"/><SharedServer id="78" userID="9"/></MediaContainer>`))
	}))
	m.HandleFunc("DELETE /api/servers/mine-1/shared_servers/{id}", owner(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.removed = append(p.removed, r.PathValue("id"))
	}))
	m.HandleFunc("PUT /api/invites/requests/1", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if r.Header.Get("X-Plex-Token") == plexTok {
			p.accepted++
		}
	})
	srv := httptest.NewServer(webserver.RecordRouteHits(m))
	t.Cleanup(srv.Close)
	p.fakePlex.srv = srv
	return p
}

// sharing sets up an owner with a linked Plex account, one Plex server and
// sign-in with Plex on.
func sharing(t *testing.T) (*sharePlex, *fixture, person) {
	t.Helper()
	p := newSharePlex(t)
	f := gated(t, Options{PlexURL: p.srv.URL, PlexAppURL: "https://app.example.test"})
	own := ownerOf(t, f)
	f.a.SetMediaLinks(MediaLinks{
		Plex: func(context.Context) ([]LinkServer, error) {
			return []LinkServer{{ID: 3, Name: "Attic", Kind: "plex", URL: "http://attic.invalid"}}, nil
		},
		PlexMachine: func(context.Context, int64) (string, error) { return "mine-1", nil },
	})
	if err := f.a.vault.SetSetting(context.Background(), settingsGroup, signInPrefix+keyPlexOwner, ownerTok, database.Actor{}); err != nil {
		t.Fatal(err)
	}
	if resp, out := own.do(t, f, "PUT", "/api/v1/auth/settings", `{"plex":{"on":true,"server_id":"mine-1","join":"nobody"}}`); resp.StatusCode != 200 {
		t.Fatalf("plex on: %d %s", resp.StatusCode, out)
	}
	return p, f, own
}

// An invite on a Plex server shares the picked libraries with the person who
// joins with Plex and accepts it for them; a password join is refused, and
// removing them with ?media=off ends the share.
func TestInviteSharesPlexLibraries(t *testing.T) {
	p, f, own := sharing(t)
	if resp, out := own.do(t, f, "GET", "/api/v1/users/invite-media", ""); resp.StatusCode != 200 || !strings.Contains(out, `"id":"502"`) || strings.Contains(out, "attic.invalid") {
		t.Fatalf("choices: %d %s", resp.StatusCode, out)
	}
	for _, body := range []string{`{"media_server":3,"media_libraries":["1"]}`, `{"media_server":3,"media_copy_from":"x"}`} {
		if resp, out := own.do(t, f, "POST", "/api/v1/users/invites", body); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", body, resp.StatusCode, out)
		}
	}
	tok := invite(t, f, own, `{"media_server":3,"media_libraries":["502"]}`)
	if resp, out := call(t, client(t), "POST", f.srv.URL+"/api/v1/auth/invites/"+tok, `{"name":"ana","password":"`+pw+`"}`, nil); resp.StatusCode != 400 {
		t.Fatalf("password join: %d %s", resp.StatusCode, out)
	}
	if code, out := invitePlex(t, f, p.fakePlex, client(t), tok); code != 200 {
		t.Fatalf("join: %d %s", code, out)
	}
	if len(p.shared) != 1 || p.shared[0] != `{"library_section_ids":[502],"invited_id":4242}` || p.accepted != 1 {
		t.Fatalf("shared %v accepted %d", p.shared, p.accepted)
	}
	id := userID(t, f, "kidplex")
	path := "/api/v1/users/" + itoa(id)
	if _, out := own.do(t, f, "GET", path+"/invite-accounts", ""); !strings.Contains(out, `"Attic"`) {
		t.Fatalf("accounts: %s", out)
	}
	if resp, out := own.do(t, f, "DELETE", path+"?media=off", ""); resp.StatusCode != 200 || !strings.Contains(out, `"media_failed":[]`) || !strings.Contains(out, `"media_off":1`) {
		t.Fatalf("delete: %d %s", resp.StatusCode, out)
	}
	if len(p.removed) != 1 || p.removed[0] != "77" {
		t.Fatalf("removed %v", p.removed)
	}
}

// A refused share leaves the invite unused; someone who has the server
// already keeps their share as it is, and it is never taken away.
func TestInvitePlexShareRefusedOrThere(t *testing.T) {
	p, f, own := sharing(t)
	tok := invite(t, f, own, `{"media_server":3}`)
	p.refuse = true
	if code, out := invitePlex(t, f, p.fakePlex, client(t), tok); code != 502 {
		t.Fatalf("refused: %d %s", code, out)
	}
	if !inviteOpenNow(t, f, tok) {
		t.Fatal("the invite was used up")
	}
	p.refuse, p.has = false, true
	if code, out := invitePlex(t, f, p.fakePlex, client(t), tok); code != 200 {
		t.Fatalf("has it: %d %s", code, out)
	}
	if len(p.shared) != 0 {
		t.Fatalf("shared %v", p.shared)
	}
	if _, out := own.do(t, f, "GET", "/api/v1/users/invites", ""); !strings.Contains(out, `"media_accounts":0`) {
		t.Fatalf("list: %s", out)
	}
}

// Taking a link back with ?media=off turns off what it made, and only the
// owner may ask for that.
func TestInviteRevokeTurnsAccountsOff(t *testing.T) {
	f := gated(t, Options{})
	mk := &fakeMaker{}
	mk.wire(f)
	var off []string
	f.a.media.TurnOff = func(_ context.Context, _ int64, id string) error { off = append(off, id); return nil }
	own := ownerOf(t, f)
	boss := join(t, f, invite(t, f, own, `{"role":"admin"}`), "boss")
	join(t, f, invite(t, f, own, `{"media_server":7,"max_uses":3}`), "ana")
	_, out := own.do(t, f, "GET", "/api/v1/users/invites", "")
	var l struct {
		Invites []InviteView `json:"invites"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatal(err)
	}
	var made InviteView
	for _, i := range l.Invites {
		if i.MediaAccounts == 1 {
			made = i
		}
	}
	if made.ID == "" {
		t.Fatalf("list: %s", out)
	}
	if resp, _ := boss.do(t, f, "DELETE", "/api/v1/users/invites/"+made.ID+"?media=off", ""); resp.StatusCode != 403 {
		t.Fatalf("admin: %d", resp.StatusCode)
	}
	if resp, _ := boss.do(t, f, "DELETE", "/api/v1/users/"+itoa(userID(t, f, "ana"))+"?media=off", ""); resp.StatusCode != 403 {
		t.Fatalf("admin delete: %d", resp.StatusCode)
	}
	if resp, out := own.do(t, f, "DELETE", "/api/v1/users/invites/"+made.ID+"?media=off", ""); resp.StatusCode != 200 || !strings.Contains(out, `"media_off":1`) {
		t.Fatalf("revoke: %d %s", resp.StatusCode, out)
	}
	if len(off) != 1 || off[0] != "ext-ana" {
		t.Fatalf("off %v", off)
	}
}
