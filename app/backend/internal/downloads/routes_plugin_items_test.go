package downloads

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// keyedPlugin is a plugin download client whose keys are not info hashes. It
// has only what a plugin engine has: no bulk calls.
type keyedPlugin struct {
	mu      sync.Mutex
	did     []string
	refuses string // the key whose remove fails
}

func (p *keyedPlugin) note(s string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did = append(p.did, s)
	return nil
}
func (p *keyedPlugin) Health(context.Context) (Health, error)          { return Health{}, nil }
func (p *keyedPlugin) Add(context.Context, AddRequest) (string, error) { return "", nil }
func (p *keyedPlugin) List(context.Context, string) ([]Job, error)     { return nil, nil }
func (p *keyedPlugin) Get(context.Context, string) (Job, error)        { return Job{}, ErrNotFound }
func (p *keyedPlugin) Remove(_ context.Context, id string, _ bool) error {
	if id == p.refuses {
		return errors.New("slskd said no")
	}
	return p.note("remove " + id)
}

// A plugin download client's items are known by the plugin's own keys
// (slskd uses UUIDs): removing one and removing a selection take them (#2203).
func TestPluginItemsActByTheirOwnKeys(t *testing.T) {
	const one, two = "e1893a2a-4ccd-475f-8995-6b3bd37f825a", "Peer/Album 01:abc"
	for _, c := range []struct{ name, adapter, protocol string }{
		{"plugin torrent", "plugin-torrent", "torrent"},
		{"plugin usenet", "plugin-usenet", "usenet"},
		{"plugin type", "plugin", "soulseek"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, m := setup(t)
			w.exec(t, "UPDATE downloaders SET writable = 1, adapter = '"+c.adapter+"', protocol = '"+c.protocol+"', url = 'plugin://slskd'")
			p := &keyedPlugin{}
			m.PluginEngine = func(string) Engine { return p }
			var did string
			if err := w.s.Read().QueryRow("SELECT CAST(id AS TEXT) FROM downloaders").Scan(&did); err != nil {
				t.Fatal(err)
			}
			a := &Web{Store: w.s, Downloads: m}
			mux := http.NewServeMux()
			a.clientManageRoutes(mux)
			mux.HandleFunc("POST /api/v1/downloaders/{id}/items/{hash}/remove", a.removeItem)
			post := func(path, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", "/api/v1/downloaders/"+did+path, strings.NewReader(body))
				r = r.WithContext(webserver.ContextWith(r.Context(), webserver.Caller{UserID: 1, Role: webserver.RoleOwner, Via: "session"}))
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, r)
				return rec
			}
			want := func(rec *httptest.ResponseRecorder, code int, did ...string) {
				t.Helper()
				if rec.Code != code || !slices.Equal(p.did, did) {
					t.Fatalf("%d %s, plugin did %q", rec.Code, rec.Body.String(), p.did)
				}
				p.did = nil
			}
			want(post("/items/"+one+"/remove", `{}`), 200, "remove "+one)
			if c.protocol != "torrent" {
				return
			}
			keys := `["` + one + `","` + two + `"]`
			want(post("/bulk", `{"action":"remove","hashes":`+keys+`}`), 200, "remove "+one, "remove "+two)
			// What a plugin has no bulk call for is refused, not half done.
			want(post("/bulk", `{"action":"pause","hashes":`+keys+`}`), 409)
			// One refusal says so and the rest still go.
			p.refuses = one
			want(post("/bulk", `{"action":"remove","hashes":`+keys+`}`), 502, "remove "+two)
			want(post("/bulk", `{"action":"remove","hashes":[""]}`), 400)
			want(post("/bulk", `{"action":"remove","hashes":["a\nb"]}`), 400)
			// Read only here: nothing reaches the plugin.
			p.refuses = ""
			w.exec(t, "UPDATE downloaders SET writable = 0")
			n, _ := strconv.ParseInt(did, 10, 64)
			m.Forget(n)
			want(post("/bulk", `{"action":"remove","hashes":`+keys+`}`), 409)
		})
	}
}

// Every other Downloader still takes info hashes only.
func TestBulkStillWantsInfoHashes(t *testing.T) {
	w, m := setup(t)
	a := &Web{Store: w.s, Downloads: m}
	rec := httptest.NewRecorder()
	var dr domain.Downloader
	if err := w.s.Read().QueryRow("SELECT id FROM downloaders").Scan(&dr.ID); err != nil {
		t.Fatal(err)
	}
	if a.bulkHashesOK(rec, httptest.NewRequest("POST", "/", nil), dr.ID, []string{"e1893a2a-4ccd-475f-8995-6b3bd37f825a"}) || rec.Code != 400 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// Keys that differ only in case are two items to a plugin, so only the one
// HolyArrs sent counts as its own.
func TestPluginKeyOwnershipIsCaseExact(t *testing.T) {
	w, m := setup(t)
	a := &Web{Store: w.s, Downloads: m}
	ctx := context.Background()
	var did int64
	if err := w.s.Read().QueryRow("SELECT id FROM downloaders").Scan(&did); err != nil {
		t.Fatal(err)
	}
	id, err := m.Grab(ctx, w.slotID, w.relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, "UPDATE downloads SET external_id = 'AbC' WHERE id = ?", id)
	if a.outsideHash(ctx, did, "abc") {
		t.Fatal("an info hash matches in any case")
	}
	w.exec(t, "UPDATE downloaders SET adapter = 'plugin-torrent', url = 'plugin://slskd'")
	if a.outsideHash(ctx, did, "AbC") || !a.outsideHash(ctx, did, "abc") {
		t.Fatal("a plugin key matches only as written")
	}
}

// A download HolyArrs sent to a plugin is removed by the plugin's key too.
func TestRemoveOwnPluginDownload(t *testing.T) {
	const key = "e1893a2a-4ccd-475f-8995-6b3bd37f825a"
	w, m := setup(t)
	p := &keyedPlugin{}
	m.PluginEngine = func(string) Engine { return p }
	id, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, "UPDATE downloads SET external_id = '"+key+"' WHERE id = ?", id)
	d := w.download(t, id)
	w.exec(t, "UPDATE downloaders SET writable = 1, adapter = 'plugin-torrent', url = 'plugin://slskd'")
	m.Forget(d.DownloaderID)
	if rec := postRemove(t, w, m, id, `{}`); rec.Code != 200 || !slices.Contains(p.did, "remove "+key) {
		t.Fatalf("%d %s, plugin did %q", rec.Code, rec.Body.String(), p.did)
	}
}
