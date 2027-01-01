package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/alerts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// Somebody the owner turned on takes their email out of My account: a plugin
// can't send them anything, also not with the id it had, and signing in again
// doesn't bring the old address back. One they type later counts.
func TestPluginEmailAfterMyEmailIsCleared(t *testing.T) {
	r := newAskRig(t)
	r.owner.call("POST", "/api/v1/alerts", `{"name":"News","kind":"email","allow_local_network":true,"smtp_host":"127.0.0.1","smtp_port":1,"smtp_security":"none","smtp_from":"news@example.test","moments":["`+alerts.MomentPluginEmail+`"]}`, 201)
	mine := func(email string) { r.ana.call("PUT", "/api/v1/my/alerts", `{"email":"`+email+`"}`, 200) }
	mine("ana@example.test")
	r.owner.call("PUT", "/api/v1/plugin-readers", `{"user_id":`+itoa(r.ana.id)+`,"on":true}`, 200)

	tok := accounts.IssuePluginToken("news", []string{"alerts.email"})
	t.Cleanup(func() { accounts.RevokePluginToken("news") })
	plugin := func(method, body string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, r.srv.URL+alerts.PluginEmailPath, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	ids := func() string {
		t.Helper()
		var v struct{ Recipients []string }
		code, b := plugin("GET", "")
		if err := json.Unmarshal(b, &v); err != nil || code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		return strings.Join(v.Recipients, " ")
	}
	id := ids()
	if len(id) != 16 {
		t.Fatalf("with an address there is one recipient, got %q", id)
	}
	gone := func(when string) {
		t.Helper()
		code, b := plugin("POST", `{"send_id":"w1","to":"`+id+`","from_name":"News","subject":"New","text":"Hello"}`)
		if got := ids(); got != "" || code != 404 {
			t.Errorf("%s: recipients %q, sending says %d %s", when, got, code, b)
		}
		if b := r.owner.call("GET", "/api/v1/plugin-readers", "", 200); strings.Contains(string(b), "ana@example.test") {
			t.Errorf("%s: the old address is in the owner's list: %s", when, b)
		}
	}
	mine("")
	gone("taken out")
	if err := requests.FillEmail(context.Background(), r.st, r.ana.id, "ana@example.test"); err != nil {
		t.Fatal(err)
	}
	gone("signed in again")
	mine("new@example.test")
	if b := r.owner.call("GET", "/api/v1/plugin-readers", "", 200); ids() != id || !strings.Contains(string(b), "new@example.test") {
		t.Errorf("a new address: recipients %q, want %q, list %s", ids(), id, b)
	}
}
