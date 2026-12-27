package alerts

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// relaySMTP is a mail server that, like Google's relay, hangs up on a client
// that calls itself localhost. It keeps the greetings it was given.
func relaySMTP(t *testing.T, refuseEHLO bool) (int, func() []string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var hellos []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
				say("220 relay ready")
				data := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					verb, arg, _ := strings.Cut(line, " ")
					switch {
					case data:
						if line == "." {
							data = false
							say("250 queued")
						}
					case verb == "EHLO" || verb == "HELO":
						mu.Lock()
						hellos = append(hellos, line)
						mu.Unlock()
						if arg == "localhost" {
							return
						}
						if refuseEHLO && verb == "EHLO" {
							say("502 no EHLO here")
							continue
						}
						say("250 relay")
					case verb == "DATA":
						data = true
						say("354 go on")
					case verb == "QUIT":
						say("221 bye")
						return
					default:
						say("250 ok")
					}
				}
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, hellos...) }
}

func TestEmailGreetsWithTheFromDomain(t *testing.T) {
	s, v := open(t)
	for _, tc := range []struct {
		name, from string
		refuseEHLO bool
		want       string
	}{
		{"own domain", "holyarrs@example.test", false, "EHLO example.test"},
		{"subdomain in capitals", "HolyArrs@Mail.Example.TEST", false, "EHLO mail.example.test"},
		{"accented domain", "holyarrs@bücher.example", false, "EHLO xn--bcher-kva.example"},
		{"address literal", "holyarrs@[192.168.1.20]", false, "EHLO [192.168.1.20]"},
		{"old server with HELO only", "holyarrs@example.test", true, "EHLO example.test|HELO example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, hellos := relaySMTP(t, tc.refuseEHLO)
			a := domain.Alert{ID: int64(800000 + port), Kind: "email", SMTPHost: "127.0.0.1", SMTPPort: port, SMTPSecurity: "none",
				SMTPFrom: tc.from, StaffTo: "staff@example.test", AllowLocal: true}
			snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}}
			if err := snd.TestOne(context.Background(), a, Message{Moment: MomentTest, Subject: "Test", Text: "Hello"}); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(hellos(), "|"); got != tc.want {
				t.Fatalf("greeting %q, want %q", got, tc.want)
			}
		})
	}
}

// A From address with no usable domain keeps the name Go would have sent.
func TestHelloNameFallsBack(t *testing.T) {
	for from, want := range map[string]string{
		"holyarrs@localhost":      "localhost",
		"holyarrs@nas":            "nas",
		"holyarrs@my_nas.lan":     "localhost",
		"holyarrs":                "localhost",
		`"odd@name"@example.test`: "example.test",
		"holyarrs@":               "localhost",
	} {
		if got := helloName(from); got != want {
			t.Errorf("helloName(%q) = %q, want %q", from, got, want)
		}
	}
}
