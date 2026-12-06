package plugins

import "testing"

// TestSiteAllowedIsTheProxyRule: a card may link exactly where the proxy
// lets the plugin go, port included.
func TestSiteAllowedIsTheProxyRule(t *testing.T) {
	hosts := []string{"*.Media.example.com", "api.example.org"}
	owner := []string{"fs.home.arpa:8191", "fs.home.arpa:9000", "nas.lan", "box.lan:8080"}
	op := ownerPorts(owner)
	h := &ProxyHandle{hosts: []string{"*.media.example.com", "api.example.org"}, owner: op}
	proxy := func(host string, port int) bool {
		if isIPLiteral(host) {
			return false
		}
		n := normalizeHost(host)
		if n == "" {
			return false
		}
		if isOwner, ok := h.ownerPort(n, port); isOwner {
			return ok
		}
		return matchHost(h.hosts, n) && (port == 80 || port == 443)
	}
	for _, c := range []struct {
		host string
		port int
		want bool
	}{
		{"derp.media.example.com", 443, true},
		{"a.b.media.example.com", 80, true},
		{"DERP.MEDIA.EXAMPLE.COM", 443, true},
		{"media.example.com", 443, false},
		{"evil-media.example.com", 443, false},
		{"api.example.org", 443, true},
		{"api.example.org", 8443, false},
		{"fs.home.arpa", 8191, true},
		{"fs.home.arpa", 9000, true}, // a second port for the same name
		{"fs.home.arpa", 443, true},
		{"fs.home.arpa", 8443, false},
		{"nas.lan", 80, true},
		{"nas.lan", 8443, false},
		{"box.lan", 8080, true},
		{"box.lan", 8081, false},
		{"127.0.0.1", 80, false},
		{"192.168.1.5", 443, false},
		{"::1", 443, false},
		{"0x7f.1", 80, false},
		{"", 443, false},
		{"ｍedia.example.com", 443, false},
	} {
		got := siteAllowed(hosts, op, c.host, c.port)
		if got != c.want {
			t.Errorf("siteAllowed(%q, %d) = %v, want %v", c.host, c.port, got, c.want)
		}
		if p := proxy(c.host, c.port); p != got {
			t.Errorf("%q:%d: card says %v, proxy says %v", c.host, c.port, got, p)
		}
	}
	if siteAllowed(nil, ownerPorts(nil), "api.example.org", 443) {
		t.Error("a plugin with no websites got one")
	}
}
