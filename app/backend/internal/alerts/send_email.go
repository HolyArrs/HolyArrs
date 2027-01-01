package alerts

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// mailStep is how far a mail got with the mail server.
type mailStep int

const (
	stepConnect mailStep = iota
	stepSecure
	stepSignIn
	stepFrom
	stepTo
	stepMessage
	stepHanded // all of it was handed over; the answer is missing or a no
	stepTaken  // the mail server took it
)

// deliver hands one mail to a's mail server and says how far it got. The
// mail is written only once the server is ready for it.
func (s *Sender) deliver(ctx context.Context, a domain.Alert, to []string, limit time.Duration, write func() string) (mailStep, error) {
	step := stepConnect
	if a.SMTPHost == "" || a.SMTPPort < 1 || a.SMTPPort > 65535 || !CheckAddress(a.SMTPFrom) {
		return step, ErrSMTP
	}
	pass, err := s.secret(ctx, a.PasswordSecretID)
	if err != nil {
		return step, err
	}
	addr := net.JoinHostPort(a.SMTPHost, strconv.Itoa(a.SMTPPort))
	d := dialer(a)
	var conn net.Conn
	tc := &tls.Config{ServerName: a.SMTPHost, MinVersion: tls.VersionTLS12}
	if a.SMTPSecurity == "tls" {
		conn, err = d.DialContext(ctx, "tcp", addr)
		if err == nil {
			tconn := tls.Client(conn, tc)
			if err = tconn.HandshakeContext(ctx); err != nil {
				conn.Close()
			}
			conn = tconn
		}
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		if errors.Is(err, outbound.ErrMetadataRefused) {
			return step, fail("the address is a cloud metadata address, which HolyArrs never connects to", err)
		}
		if errors.Is(err, outbound.ErrAddressRefused) {
			return step, fail("mail server is on the local network, which this Alert may not reach", err)
		}
		return step, again("mail server did not answer", err)
	}
	deadline := time.Now().Add(limit)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()
	c, err := smtp.NewClient(conn, a.SMTPHost)
	if err != nil {
		conn.Close()
		return step, again("mail server did not greet", err)
	}
	defer c.Close()
	step = stepFrom // the greeting is the From address's domain
	if err := c.Hello(helloName(a.SMTPFrom)); err != nil {
		return step, fail("mail server refused the greeting", err)
	}
	step = stepSecure
	if a.SMTPSecurity == "starttls" {
		if err := c.StartTLS(tc); err != nil {
			return step, fail("mail server refused a secure link", err)
		}
	}
	step = stepSignIn
	if a.SMTPUser != "" {
		if err := c.Auth(smtp.PlainAuth("", a.SMTPUser, pass, a.SMTPHost)); err != nil {
			return step, fail("mail server refused the sign-in", err)
		}
	}
	step = stepFrom
	if err := c.Mail(a.SMTPFrom); err != nil {
		return step, fail("mail server refused the From address", err)
	}
	step = stepTo
	for _, x := range to {
		if err := c.Rcpt(x); err != nil {
			return step, fail("mail server refused a recipient", err)
		}
	}
	step = stepMessage
	w, err := c.Data()
	if err != nil {
		return step, fail("mail server refused the message", err)
	}
	if _, err := io.WriteString(w, write()); err != nil {
		return step, fail("mail server refused the message", err)
	}
	step = stepHanded
	if err := w.Close(); err != nil {
		return step, fail("mail server refused the message", err)
	}
	step = stepTaken
	if err := c.Quit(); err != nil {
		return step, fail("mail server did not say goodbye", err)
	}
	return step, nil
}

// plainMail is a's text mail about m.
func plainMail(a domain.Alert, m Message, to []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: HolyArrs <%s>\r\n", a.SMTPFrom)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(to, ", "))
	// An episode name can hold anything (subjectHeader).
	fmt.Fprintf(&b, "Subject: %s\r\n", subjectHeader(m.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@holyarrs>\r\n", newMessageID())
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	// The DATA writer doubles leading dots and ends lines with CRLF.
	b.WriteString(strings.ReplaceAll(m.Text, "\r", "") + "\n")
	return b.String()
}

func newMessageID() string {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}
