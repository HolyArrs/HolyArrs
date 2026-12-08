package plugins_test

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postChunkedEmpty sends a POST with an empty chunked body, the way some
// proxies (a Kubernetes ingress, for one) pass on the Plugins page's bodiless
// install, so the handler sees ContentLength -1 instead of 0.
func postChunkedEmpty(t *testing.T, srv *httptest.Server, path string) (int, string) {
	t.Helper()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	req := "POST " + path + " HTTP/1.1\r\nHost: holyarrs\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n0\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, strings.TrimSpace(string(b))
}

// An install whose empty body arrives chunked installs with no folders, as
// one with Content-Length: 0 does, for both a signed and a developer plugin.
func TestInstallEmptyChunkedBody(t *testing.T) {
	ls, pub := newListServer(t)
	e, run := newEngine(t, ls, pub)
	m := mux(e)
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)

	if code, body := postChunkedEmpty(t, srv, "/api/v1/plugins/tailscale/install"); code != http.StatusOK {
		t.Fatalf("install with an empty chunked body = %d %s, want 200", code, body)
	}
	if len(run.Starts) != 1 || run.Starts[0].ID != "tailscale" {
		t.Fatalf("starts after install: %+v", run.Starts)
	}

	putOn(t, m, "/api/v1/plugins/dev-mode", true, http.StatusOK)
	devFolder(t, e, "my-plugin", "0.1.0", []byte("dev program v1"))
	if code, body := postChunkedEmpty(t, srv, "/api/v1/plugins/my-plugin/dev-install"); code != http.StatusOK {
		t.Fatalf("dev-install with an empty chunked body = %d %s, want 200", code, body)
	}
}
