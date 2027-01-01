package accounts

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// ssoPictureWait is how long a sign-in waits for the person's picture.
const ssoPictureWait = 3 * time.Second

// ssoPicture is the picture address in a provider's answer; "" when there is
// none HolyArrs would read, such as a picture written into the claim itself.
// Providers send it along with the name, so userinfo is not asked for a picture
// alone.
func ssoPicture(issuer *url.URL, claims map[string]any) string {
	raw, _ := claims["picture"].(string)
	raw = strings.TrimSpace(raw)
	if u, err := url.Parse(raw); err != nil || len(raw) > 2000 || !ssoPictureAllowed(issuer, u) {
		return ""
	}
	return raw
}

// ssoPictureAllowed takes https anywhere, and plain http only from a provider
// that is itself reached that way.
func ssoPictureAllowed(issuer, u *url.URL) bool {
	return u.Host != "" && u.User == nil &&
		(u.Scheme == "https" || u.Scheme == issuer.Scheme && oidcOriginHost(u) == oidcOriginHost(issuer))
}

// newSSOPictureClient reads pictures. At some providers people type the
// address themselves, so only the provider's own host may be on the local
// network; every other one has to be public, after a redirect too.
func newSSOPictureClient(opt OIDCOptions, issuer *url.URL) *http.Client {
	own := outbound.PolicyDialer(func(ip net.IP) bool { return oidcAddressAllowed(opt, ip) })
	public := outbound.PolicyDialer(outbound.PublicOnly)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.ToLower(host)+":"+port == oidcOriginHost(issuer) {
			return own.DialContext(ctx, network, addr)
		}
		return public.DialContext(ctx, network, addr)
	}
	return &http.Client{
		Timeout:   ssoPictureWait,
		Transport: t,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 3 || !ssoPictureAllowed(issuer, r.URL) {
				return errOIDCRedirect
			}
			return nil
		},
	}
}

// readPicture reads a picture. The provider's token is not sent.
func (r *oidcRuntime) readPicture(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("not a picture address")
	}
	resp, err := r.pictures.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // the address can say who the person is
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("the picture's address answered " + resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, avatarMaxUpload+1))
	if err == nil && len(raw) > avatarMaxUpload {
		err = errors.New("the picture is over 5 MB")
	}
	return raw, err
}

// keepSSOPicture stores the picture the provider names, unless the person
// uploaded their own or took the provider's out. A failure stops nobody and
// leaves the picture that is there.
func (a *Auth) keepSSOPicture(ctx context.Context, o *oidcRuntime, userID int64, address string) {
	if address == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, ssoPictureWait)
	defer cancel()
	if err := a.saveSSOPicture(ctx, o, userID, address); err != nil {
		log.Printf("auth: could not keep the picture from single sign-on for user %d: %v", userID, err)
	}
}

func (a *Auth) saveSSOPicture(ctx context.Context, o *oidcRuntime, userID int64, address string) error {
	if ok, err := takesSSOAvatar(ctx, a.s.Read(), userID); err != nil || !ok {
		return err
	}
	raw, err := o.readPicture(ctx, address)
	if err != nil {
		return err
	}
	jpg, err := makeAvatar(raw)
	if err != nil {
		return err
	}
	etag := avatarHash(jpg)
	if had, err := avatarTag(ctx, a.s.Read(), userID); err == nil && had.String == etag {
		return nil
	}
	return a.s.WriteCore(ctx, func(tx *sql.Tx) error {
		// Asked again: they may have picked one of their own meanwhile.
		if ok, err := takesSSOAvatar(ctx, tx, userID); err != nil || !ok {
			return err
		}
		return putSSOAvatar(ctx, tx, userID, jpg, etag, database.FormatTime(a.now()))
	})
}
