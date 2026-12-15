package sources

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func handoffSource(t *testing.T, srvURL, body string) string {
	t.Helper()
	var x SourceView
	_ = json.Unmarshal(do(t, "POST", srvURL+"/api/v1/sources", body, 201), &x)
	return strconv.FormatInt(x.ID, 10)
}

func handoffMake(t *testing.T, srvURL, id string) string {
	t.Helper()
	var out struct {
		Code      string `json:"code"`
		ExpiresIn int    `json:"expires_in"`
	}
	_ = json.Unmarshal(do(t, "POST", srvURL+"/api/v1/sources/"+id+"/handoff", "", 200), &out)
	if out.Code == "" || out.ExpiresIn != 600 {
		t.Fatalf("code %+v", out)
	}
	return out.Code
}

// The add-on sends the code and the cookie; the Source keeps the cookie as its
// key and the agent, and the code works once.
func TestHandoffSavesCookieOnce(t *testing.T) {
	t.Parallel()
	srv, v := sourceServer(t)
	id := handoffSource(t, srv.URL, `{"name":"IPT","format":"site","site":"iptorrents","site_user":"5","api_key":"x"}`)
	code := handoffMake(t, srv.URL, id)
	raw := string(do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+strings.ToLower(code)+`","cookie":"Cookie: uid=1; pass=fresh","agent":"Mozilla/5.0 Test"}`, 200))
	if !strings.Contains(raw, `"IPT"`) || strings.Contains(raw, "fresh") {
		t.Fatalf("answer %s", raw)
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	var all struct{ Sources []SourceView }
	_ = json.Unmarshal(do(t, "GET", srv.URL+"/api/v1/sources", "", 200), &all)
	list := all.Sources
	if len(list) != 1 || list[0].ID != n || list[0].SiteLogin != "cookie" || list[0].SiteAgent != "Mozilla/5.0 Test" {
		t.Fatalf("list %+v", list)
	}
	secretsSeen := false
	for ref := int64(1); ref < 10; ref++ {
		if s, err := v.Get(context.Background(), ref); err == nil && s == "uid=1; pass=fresh" {
			secretsSeen = true
		}
	}
	if !secretsSeen {
		t.Fatal("cookie not stored")
	}
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+code+`","cookie":"uid=1; pass=again"}`, 403)
}

// Wrong, empty, expired and other-Source codes are refused; a site without a
// cookie sign-in cannot make one.
func TestHandoffRefusals(t *testing.T) {
	t.Parallel()
	srv, _ := sourceServer(t)
	id := handoffSource(t, srv.URL, `{"name":"IPT","format":"site","site":"iptorrents","site_user":"5","api_key":"pk"}`)
	knaben := handoffSource(t, srv.URL, `{"name":"K","format":"site","site":"knaben"}`)
	do(t, "POST", srv.URL+"/api/v1/sources/"+knaben+"/handoff", "", 400)
	do(t, "POST", srv.URL+"/api/v1/sources/9999/handoff", "", 404)
	code := handoffMake(t, srv.URL, id)
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"","cookie":"a=b"}`, 403)
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"NOTACODE","cookie":"a=b"}`, 403)
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+code+`","cookie":"  "}`, 400)
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+code+`","cookie":"a=b","agent":"x\ny"}`, 400)
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+code+`","cookie":"`+strings.Repeat("a", 5000)+`"}`, 400)
	// A bad cookie did not use the code up.
	do(t, "POST", srv.URL+"/api/v1/sources/handoff", `{"code":"`+code+`","cookie":"a=b"}`, 200)
}

func TestHandoffCodeLife(t *testing.T) {
	t.Parallel()
	var c handoffCodes
	now := time.Now()
	who := domain.Actor{Kind: "user", ID: 7}
	a, _ := c.make(1, who, now)
	b, _ := c.make(1, who, now)
	if _, _, ok := c.take(a, now); ok {
		t.Fatal("the older code for the same Source still works")
	}
	if id, by, ok := c.take(b, now.Add(handoffLife-time.Second)); !ok || id != 1 || by != who {
		t.Fatal("fresh code refused or lost who made it")
	}
	if _, _, ok := c.take(b, now); ok {
		t.Fatal("a code worked twice")
	}
	d, _ := c.make(2, who, now)
	if _, _, ok := c.take(d, now.Add(handoffLife+time.Second)); ok {
		t.Fatal("expired code worked")
	}
	// Wrong codes never close the door on the right one.
	e, _ := c.make(3, who, now)
	for i := 0; i < 100; i++ {
		c.take("WRONG", now)
	}
	if id, _, ok := c.take(e, now); !ok || id != 3 {
		t.Fatal("wrong codes locked the right one out")
	}
}
