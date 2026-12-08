package outbound

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
)

// Only ranges proxies hand out as fake addresses are taken; a range that
// holds this machine or a home network never is.
func TestFakeIPRanges(t *testing.T) {
	t.Setenv(EnvFakeIPRanges, " 100.64.0.0/10, fdfe:dcba:9876::/64 198.18.0.1/16;fc00::/18,240.0.0.0/4,"+
		"127.0.0.0/8,10.0.0.0/8,192.168.0.0/16,172.16.0.0/12,169.254.0.0/16,0.0.0.0/0,::/0,100.0.0.0/8,fe80::/10,::1/128,::ffff:127.0.0.1/128,28.0.0.0/8,nonsense,100.64.0.1")
	nets, bad := fakeIPRanges()
	var got []string
	for _, n := range nets {
		got = append(got, n.String())
	}
	if want := []string{"100.64.0.0/10", "fdfe:dcba:9876::/64", "198.18.0.0/16", "fc00::/18", "240.0.0.0/4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("taken %v, want %v", got, want)
	}
	if len(bad) != 14 {
		t.Errorf("refused %d entries: %v", len(bad), bad)
	}
}

// A custom range opens for built-in hosts on 443 only, with the setting on,
// and never for a cloud metadata address inside it. The app proxy path is
// used: it asks only the policy, not the direct dialer's metadata check.
func TestBuiltinDialerCustomFakeRange(t *testing.T) {
	to := proxyStandIn(t)
	old := lookup
	defer func() { lookup = old }()
	var answer string
	lookup = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP(answer)}, nil }
	dial := func(addr string) error {
		c, err := BuiltinDialer(PublicOnly)(context.Background(), "tcp", addr)
		if err == nil {
			c.Close()
		}
		return err
	}
	refused := func(ip, addr string) {
		t.Helper()
		answer = ip
		if err := dial(addr); !errors.Is(err, ErrAddressRefused) {
			t.Errorf("%s at %s: got %v, want refused", addr, ip, err)
		}
	}

	t.Setenv(EnvFakeIPRanges, "100.64.0.0/10,fd00::/8")
	t.Setenv(EnvAllowFakeIP, "")
	refused("100.64.0.5", "image.tmdb.org:443")

	t.Setenv(EnvAllowFakeIP, "1")
	for ip, want := range map[string]string{"100.64.0.5": "100.64.0.5:443", "fd12::5": "[fd12::5]:443", "198.18.0.5": "198.18.0.5:443"} {
		answer = ip
		if err := dial("image.tmdb.org:443"); err != nil {
			t.Errorf("%s: %v", ip, err)
		} else if got := <-to; got != want {
			t.Errorf("%s went to %s", ip, got)
		}
	}
	refused("100.64.0.5", "evil.example:443")
	refused("100.64.0.5", "image.tmdb.org:80")
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "100.100.100.200", "fd00:ec2::254"} {
		refused(ip, "image.tmdb.org:443")
	}
}

// TRaSH Guides, Trakt and trailers go out through Go's shared transport,
// whose policy takes fake addresses without any setting. The docs say so.
func TestSharedTransportTakesFakeAddresses(t *testing.T) {
	for _, ip := range []string{"198.18.0.5", "100.64.0.5", "fd12::5"} {
		if !NotMetadata(net.ParseIP(ip)) {
			t.Errorf("%s refused", ip)
		}
	}
}
