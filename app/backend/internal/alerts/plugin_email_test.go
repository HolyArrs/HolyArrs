package alerts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

type mailRig struct {
	t   *testing.T
	s   *database.Store
	v   *secrets.Vault
	snd *Sender
	h   *Handlers
	m   *http.ServeMux

	people []ReaderPerson
}

func newMailRig(t *testing.T) *mailRig {
	s, v := open(t)
	r := &mailRig{t: t, s: s, v: v, snd: &Sender{Store: s, Vault: v, Backoff: []time.Duration{}}, m: http.NewServeMux()}
	r.h = &Handlers{Store: s, Secrets: v, Sender: r.snd, OwnerID: func(context.Context) int64 { return 0 }}
	r.h.Routes(r.m)
	return r
}

// alert adds an email Alert. to is its staff; for one that sends for plugins
// it is their readers, and the staff is somebody who must never get those.
func (r *mailRig) alert(name string, port int, to string, moments ...string) domain.Alert {
	r.t.Helper()
	if slices.Contains(moments, MomentPluginEmail) {
		for _, x := range strings.Split(to, ", ") {
			r.reader(x)
		}
		to = "staff@example.test"
	}
	a, err := Add(context.Background(), r.s, r.v, Input{Name: name, Kind: "email", SMTPHost: "127.0.0.1", SMTPPort: port, SMTPSecurity: "none",
		SMTPFrom: "news@example.test", StaffTo: to, AllowLocal: &yes, Moments: moments}, domain.System)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

// reader adds an address and turns it on, as the owner does.
func (r *mailRig) reader(address string) {
	r.t.Helper()
	var v struct{ Readers []Reader }
	code, out := r.owner("PUT", "", `{"address":"`+address+`"}`)
	if err := json.Unmarshal([]byte(out), &v); code != 200 || err != nil {
		r.t.Fatalf("add %s: %d %s", address, code, out)
	}
	x := v.Readers[len(v.Readers)-1]
	if code, out := r.owner("PUT", "", fmt.Sprintf(`{"id":%d,"on":true}`, x.ID)); x.On || code != 200 {
		r.t.Fatalf("turn on %+v: %d %s", x, code, out)
	}
}

func (r *mailRig) owner(method, rest, body string) (int, string) {
	return r.call(webserver.Caller{UserID: 1}, method, "/api/v1/plugin-readers"+rest, body)
}

func (r *mailRig) as(who webserver.Caller, method, body string) (int, string) {
	return r.call(who, method, PluginEmailPath, body)
}

func (r *mailRig) call(who webserver.Caller, method, path, body string) (int, string) {
	q := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	r.m.ServeHTTP(w, q.WithContext(webserver.ContextWith(q.Context(), who)))
	return w.Code, strings.TrimSpace(w.Body.String())
}

func (r *mailRig) plugin(method, body string) (int, string) {
	return r.as(webserver.Caller{Via: "plugin", PluginID: "letter"}, method, body)
}

func (r *mailRig) ids() []string {
	r.t.Helper()
	code, out := r.plugin("GET", "")
	var v struct{ Recipients []string }
	if err := json.Unmarshal([]byte(out), &v); code != 200 || err != nil {
		r.t.Fatalf("ready: %d %s", code, out)
	}
	return v.Recipients
}

func letter(sendID, to string) string {
	b, _ := json.Marshal(map[string]any{"send_id": sendID, "to": to, "from_name": "Söfa, news", "subject": "New: été", "text": "Hello\n.dot",
		"html": "<p>Hello " + strings.Repeat("long ", 400) + "</p><img src=\"cid:p1\">", "pictures": []map[string]string{{"id": "p1", "type": "image/png", "data": tinyPNG}}})
	return string(b)
}

func TestPluginEmailIsOneCompleteMailEach(t *testing.T) {
	r := newMailRig(t)
	port, got := fakeSMTP(t)
	if code, out := r.plugin("GET", ""); code != 200 || !strings.Contains(out, `"why":"no_alert"`) {
		t.Fatalf("no Alert: %d %s", code, out)
	}
	r.alert("Staff", port, "staff@example.test", MomentWaiting)
	r.alert("News", port, "ana@example.test, Bo@example.test", MomentPluginEmail)
	ids := r.ids()
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatalf("recipients %v", ids)
	}
	if other, _, _ := r.snd.readers(context.Background(), "other"); other[0].id == ids[0] {
		t.Error("two plugins can compare their lists")
	}
	for _, id := range ids {
		if code, out := r.plugin("POST", letter("w1", id)); code != 200 || out != `{"result":"sent"}` {
			t.Fatalf("send: %d %s", code, out)
		}
	}
	g := got()
	if len(g) != 2 || g[0].to[0] != "ana@example.test" || g[1].to[0] != "Bo@example.test" || strings.Contains(g[0].data, "Bo@") {
		t.Fatalf("mails %+v", g)
	}
	for _, line := range strings.Split(g[0].data, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line of %d bytes", len(line))
		}
	}
	m, err := mail.ReadMessage(strings.NewReader(g[0].data))
	if err != nil {
		t.Fatal(err)
	}
	from, _ := m.Header.AddressList("From")
	subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if from[0].Name != "Söfa, news" || from[0].Address != "news@example.test" || subject != "New: été" || m.Header.Get("List-Unsubscribe") != "<mailto:news@example.test?subject=Unsubscribe>" || m.Header.Get("X-HolyArrs-Plugin") != "letter" {
		t.Errorf("header %v", m.Header)
	}
	_, p, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	all := multipart.NewReader(m.Body, p["boundary"])
	words, err := all.NextRawPart()
	if err != nil {
		t.Fatal(err)
	}
	_, p, _ = mime.ParseMediaType(words.Header.Get("Content-Type"))
	alt := multipart.NewReader(words, p["boundary"])
	for _, want := range []string{"Hello", "<p>Hello long "} {
		x, err := alt.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(quotedprintable.NewReader(x)); !strings.HasPrefix(string(b), want) {
			t.Errorf("part %q", b)
		}
	}
	if pic, err := all.NextRawPart(); err != nil || pic.Header.Get("Content-Id") != "<p1>" {
		t.Errorf("picture: %v", err)
	}
}

// The plugin is told which id is the owner's own, whatever its letters look
// like, and nothing when the owner isn't a recipient.
func TestPluginEmailMarksTheOwner(t *testing.T) {
	r := newMailRig(t)
	r.alert("News", 25, "ana@example.test, Bo@example.test", MomentPluginEmail)
	ids := r.ids()
	var owner int64
	mine := map[int64]string{7: "cy@example.test"}
	r.h.OwnerID = func(context.Context) int64 { return owner }
	r.h.OwnEmail = func(_ context.Context, id int64) (string, error) { return mine[id], nil }
	want := func(when, id string) {
		t.Helper()
		var v struct{ Owner *string }
		if code, out := r.plugin("GET", ""); code != 200 || json.Unmarshal([]byte(out), &v) != nil || v.Owner == nil || *v.Owner != id {
			t.Errorf("%s: %d %s, want %q", when, code, out, id)
		}
	}
	want("no owner yet", "")
	owner = 7
	want("the owner isn't a recipient", "")
	mine[7] = "BO@example.test"
	want("the owner is the second one", ids[1])
	mine[7] = ""
	want("the owner has no address", "")
}

func TestPluginEmailRefusesWhatItShould(t *testing.T) {
	r := newMailRig(t)
	port, got := fakeSMTP(t)
	r.alert("News", port, "ana@example.test", MomentPluginEmail)
	id := r.ids()[0]
	for _, who := range []webserver.Caller{{UserID: 1}, {Via: "plugin", PluginID: "letter", UserID: 1}} {
		if code, _ := r.as(who, "GET", ""); code != 403 {
			t.Errorf("%+v: %d", who, code)
		}
	}
	good := letter("w1", id)
	for old, bad := range map[string]string{
		`"send_id":"w1"`:       `"send_id":"a b"`,
		`"New: été"`:           `"New\r\nBcc: x@example.test"`,
		`"Söfa, news"`:         `"Boss <boss@example.test>"`,
		`"from_name":`:         `"from_name":"=?utf-8?q?boss=40example.test?=","was":`,
		`"subject":`:           `"subject":"=?utf-8?q?Hi?=","was":`,
		`"type":"image/png"`:   `"type":"image/jpeg"`,
		`"id":"p1"`:            `"id":"p\r\n1"`,
		`"text":"Hello\n.dot"`: `"text":""`,
	} {
		if !strings.Contains(good, old) {
			t.Fatalf("%s isn't in the letter", old)
		}
		if code, out := r.plugin("POST", strings.Replace(good, old, bad, 1)); code != 400 {
			t.Errorf("%s: %d %s", bad, code, out)
		}
	}
	if code, _ := r.plugin("POST", letter("w1", "ana@example.test")); code != 404 {
		t.Errorf("an address as the recipient: %d", code)
	}
	if code, _ := r.plugin("POST", `{"text":"`+strings.Repeat("a", pluginEmailBody)+`"}`); code != 413 {
		t.Errorf("too large: %d", code)
	}
	if len(got()) != 0 {
		t.Errorf("sent %+v", got())
	}
}

// The same send_id never reaches someone twice: asked again, asked twice at
// once, or after a stop between handing over and saving the result.
func TestPluginEmailNeverGoesTwice(t *testing.T) {
	r := newMailRig(t)
	port, got := fakeSMTP(t)
	r.alert("News", port, "ana@example.test", MomentPluginEmail)
	id := r.ids()[0]
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { r.plugin("POST", letter("w1", id)) })
	}
	wg.Wait()
	if code, out := r.plugin("POST", letter("w1", id)); code != 200 || out != `{"result":"sent"}` || len(got()) != 1 {
		t.Fatalf("again: %d %s, %d mails", code, out, len(got()))
	}
	if state, err := claimEmail(context.Background(), r.s, "letter", "w2", id, time.Now()); err != nil || state != "" {
		t.Fatalf("claim: %q %v", state, err)
	}
	// A new start: another Sender and other routes on the same database.
	r.snd = &Sender{Store: r.s, Vault: r.v, Backoff: []time.Duration{}}
	r.h, r.m = &Handlers{Store: r.s, Secrets: r.v, Sender: r.snd}, http.NewServeMux()
	r.h.Routes(r.m)
	for range 2 {
		if code, out := r.plugin("POST", letter("w2", id)); code != 200 || out != `{"result":"unclear"}` || len(got()) != 1 {
			t.Fatalf("after a stop: %d %s, %d mails", code, out, len(got()))
		}
	}
	for i := range pluginEmailsPerDay - 2 {
		if _, err := claimEmail(context.Background(), r.s, "letter", "x", string(rune('a'+i)), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if code, _ := r.plugin("POST", letter("w3", id)); code != 429 || len(got()) != 1 {
		t.Errorf("over the day's limit: %d", code)
	}
}

// brokenSMTP answers one command its own way ("" hangs up), after which it
// behaves.
func brokenSMTP(t *testing.T, at, answer string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.WriteString(c, "220 fake\r\n")
				in, body := bufio.NewScanner(c), false
				for in.Scan() {
					line, say := in.Text(), "250 ok"
					if strings.HasPrefix(line, "EHLO") {
						say = "250-fake\r\n250 AUTH PLAIN"
					}
					switch {
					case body && line != ".":
						continue
					case line == "DATA":
						body, say = true, "354 go on"
					default:
						body = false
					}
					if strings.HasPrefix(line, at) {
						if answer == "" {
							return
						}
						say = answer
					}
					_, _ = io.WriteString(c, say+"\r\n")
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// One reader's "later" doesn't rest the mail server for everybody else. No
// answer, or a server that closes, does.
func TestLaterForOneReaderRestsNobody(t *testing.T) {
	for _, c := range []struct {
		at, answer string
		rests      bool
	}{{"RCPT", "450 later", false}, {".", "451 later", false}, {"RCPT", "421 closing", true}, {"MAIL", "", true}} {
		t.Run(c.at+" "+c.answer, func(t *testing.T) {
			r := newMailRig(t)
			a := r.alert("News", brokenSMTP(t, c.at, c.answer), "ana@example.test", MomentPluginEmail)
			id := r.ids()[0]
			for i := range 4 {
				if _, out := r.plugin("POST", letter("w"+string(rune('1'+i)), id)); out != `{"result":"again"}` {
					t.Fatalf("try %d: %s", i+1, out)
				}
			}
			op, err := outbound.Begin(context.Background(), alertTarget(a))
			op.Finish(outbound.Canceled)
			if (err != nil) != c.rests {
				t.Errorf("rests: %v, want %v", err, c.rests)
			}
		})
	}
}

func TestPluginEmailSaysHowItWent(t *testing.T) {
	for _, c := range []struct{ at, answer, want, again string }{
		{"RCPT", "550 ana@example.test is unknown", `{"result":"refused","why":"address"}`, `{"result":"refused","why":"address"}`},
		{"RCPT", "450 later", `{"result":"again"}`, `{"result":"again"}`},
		{"MAIL", "", `{"result":"again"}`, `{"result":"again"}`},
		{".", "554 spam", `{"result":"refused","why":"message"}`, `{"result":"refused","why":"message"}`},
		{".", "", `{"result":"unclear"}`, `{"result":"unclear"}`},
		{"QUIT", "", `{"result":"sent"}`, `{"result":"sent"}`},
	} {
		t.Run(c.at+" "+c.answer, func(t *testing.T) {
			r := newMailRig(t)
			a := r.alert("News", brokenSMTP(t, c.at, c.answer), "ana@example.test", MomentPluginEmail)
			id := r.ids()[0]
			for i, want := range []string{c.want, c.again} {
				if _, out := r.plugin("POST", letter("w1", id)); out != want {
					t.Errorf("try %d: %s, want %s", i+1, out, want)
				}
			}
			var fresh domain.Alert
			_ = database.Get(context.Background(), r.s.Read(), "alerts", a.ID, &fresh)
			if strings.Contains(fresh.LastError, "ana@") || (c.at == "QUIT") != (fresh.LastError == "") {
				t.Errorf("last error %q", fresh.LastError)
			}
		})
	}
}

// A plugin's email greets the mail server as an Alert does, and a server that
// takes no greeting refuses the From address's domain.
func TestPluginEmailGreetsWithTheFromDomain(t *testing.T) {
	for _, c := range []struct {
		refuse        bool
		answer, hello string
		mails         int
	}{
		{false, `{"result":"sent"}`, "EHLO example.test", 1},
		{true, `{"result":"refused","why":"from"}`, "EHLO example.test|HELO example.test", 0},
	} {
		r, srv := newMailRig(t), (&relay{refuseAll: c.refuse}).start(t)
		r.alert("News", srv.port, "ana@example.test", MomentPluginEmail)
		_, out := r.plugin("POST", letter("w1", r.ids()[0]))
		if hellos, mails := srv.got(); out != c.answer || hellos != c.hello || mails != c.mails {
			t.Errorf("refuse %v: %s, greetings %q, %d mails", c.refuse, out, hellos, mails)
		}
	}
}

// A certificate nobody vouches for is no reason to ask again, also when the
// link is secure from the start.
func TestPluginEmailRefusesABadCertificate(t *testing.T) {
	r := newMailRig(t)
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	r.reader("ana@example.test")
	if _, err := Add(context.Background(), r.s, r.v, Input{Name: "TLS", Kind: "email", SMTPHost: "127.0.0.1", SMTPPort: srv.Listener.Addr().(*net.TCPAddr).Port,
		SMTPSecurity: "tls", SMTPFrom: "news@example.test", AllowLocal: &yes, Moments: []string{MomentPluginEmail}}, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, out := r.plugin("POST", letter("w1", r.ids()[0])); out != `{"result":"refused","why":"security"}` {
		t.Error(out)
	}
}

// A wrong password is wrong for every reader: after three tries the mail
// server rests, before the account is locked. Alert and History keep the
// reason, without a line for each email that wasn't tried.
func TestPluginEmailStopsSigningInWrongly(t *testing.T) {
	r := newMailRig(t)
	port := brokenSMTP(t, "AUTH", "535 wrong password")
	for i := range 6 {
		r.reader(fmt.Sprintf("r%d@example.test", i))
	}
	a, err := Add(context.Background(), r.s, r.v, Input{Name: "News", Kind: "email", SMTPHost: "127.0.0.1", SMTPPort: port, SMTPSecurity: "none", SMTPUser: "news",
		Password: "wrong", SMTPFrom: "news@example.test", AllowLocal: &yes, Moments: []string{MomentPluginEmail}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range r.ids() {
		want := `{"result":"refused","why":"sign_in"}`
		if i >= 3 {
			want = `{"result":"again"}`
		}
		if _, out := r.plugin("POST", letter("w1", id)); out != want {
			t.Errorf("reader %d: %s, want %s", i+1, out, want)
		}
	}
	var fresh domain.Alert
	_ = database.Get(context.Background(), r.s.Read(), "alerts", a.ID, &fresh)
	var lines int
	if err := r.s.ReadEvents().QueryRow("SELECT count(*) FROM events WHERE group_key = ?", fmt.Sprintf("alert:%d", a.ID)).Scan(&lines); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fresh.LastError, "sign") || lines != 3 {
		t.Errorf("last error %q, %d lines in History", fresh.LastError, lines)
	}
}

func TestPlainMailKeepsItsBytes(t *testing.T) {
	got := plainMail(domain.Alert{SMTPFrom: "h@example.test"}, Message{Subject: "Added: Été", Text: "One\r\n.two"}, []string{"a@example.test", "b@example.test"})
	date, id := between(got, "Date: ", "\r\n"), between(got, "Message-ID: <", "@holyarrs>")
	if _, err := time.Parse(time.RFC1123Z, date); err != nil || len(id) != 24 {
		t.Fatal(errors.Join(err, errors.New(got)))
	}
	want := "From: HolyArrs <h@example.test>\r\nTo: a@example.test, b@example.test\r\nSubject: =?utf-8?q?Added:_=C3=89t=C3=A9?=\r\nDate: " + date + "\r\nMessage-ID: <" + id +
		"@holyarrs>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\nOne\n.two\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func between(s, a, b string) string {
	_, s, _ = strings.Cut(s, a)
	s, _, _ = strings.Cut(s, b)
	return s
}
