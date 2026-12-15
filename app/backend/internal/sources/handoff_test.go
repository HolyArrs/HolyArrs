package sources

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestHandoffCodeLifeAndMisses(t *testing.T) {
	t.Parallel()
	var c handoffCodes
	now := time.Now()
	a, _ := c.make(1, now)
	b, _ := c.make(1, now)
	if _, ok := c.take(a, now); ok {
		t.Fatal("the older code for the same Source still works")
	}
	if id, ok := c.take(b, now.Add(handoffLife-time.Second)); !ok || id != 1 {
		t.Fatal("fresh code refused")
	}
	d, _ := c.make(2, now)
	if _, ok := c.take(d, now.Add(handoffLife+time.Second)); ok {
		t.Fatal("expired code worked")
	}
	var c2 handoffCodes
	e, _ := c2.make(3, now)
	for i := 0; i < handoffMisses; i++ {
		c2.take("WRONG", now)
	}
	if _, ok := c2.take(e, now); ok {
		t.Fatal("codes work after too many misses")
	}
	if id, ok := c2.take(e, now.Add(handoffMissFor+time.Second)); !ok || id != 3 {
		t.Fatal("codes stay shut after the minute")
	}
}
