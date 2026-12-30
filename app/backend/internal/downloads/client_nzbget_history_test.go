package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/doctor"
)

func TestNZBGetHistoryOver8MiB(t *testing.T) {
	pad := strings.Repeat("x", 9000)
	const count = 1000 // > 9 MiB JSON array
	marker := "nzbget-large-history-marker"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch in.Method {
		case "listgroups":
			_, _ = w.Write([]byte(`{"version":"1.1","id":1,"result":[]}`))
		case "history":
			_, _ = w.Write([]byte(`{"version":"1.1","id":1,"result":[`))
			for i := 1; i <= count; i++ {
				if i > 1 {
					_, _ = w.Write([]byte(","))
				}
				params := `[]`
				if i == count {
					params = fmt.Sprintf(`[{"Name":"%s","Value":"%s"}]`, nzbgetMarker, marker)
				}
				fmt.Fprintf(w, `{"NZBID":%d,"NZBName":"item-%d","Category":"movies","DestDir":"/dl/%s","Status":"SUCCESS/ALL","Parameters":%s}`, i, i, pad, params)
			}
			_, _ = w.Write([]byte(`]}`))
		default:
			_, _ = w.Write([]byte(`{"version":"1.1","id":1,"result":null}`))
		}
	}))
	defer srv.Close()

	n := NewNZBGet(srv.URL, "", "", nil)
	page, err := n.History(context.Background(), 0)
	if err != nil {
		t.Fatalf("History over 8 MiB failed: %v", err)
	}
	if len(page.Jobs) != count {
		t.Fatalf("History returned %d jobs, want %d", len(page.Jobs), count)
	}

	listed, err := n.List(context.Background(), "movies")
	if err != nil {
		t.Fatalf("List over 8 MiB failed: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != marker {
		t.Fatalf("List returned %+v, want marker %q", listed, marker)
	}
}

func TestNZBGetNoAuthOmitsAuthorizationHeader(t *testing.T) {
	var sawAuth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			sawAuth.Store(true)
		}
		_, _ = w.Write([]byte(`{"version":"1.1","id":1,"result":"26.3"}`))
	}))
	defer srv.Close()

	n := NewNZBGet(srv.URL, "", "", nil)
	if _, err := n.Health(context.Background()); err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if sawAuth.Load() {
		t.Fatal("sent Authorization header when both username and password are empty")
	}
}

func TestNZBGetBodyReadErrorIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer does not support hijack")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"version\":\"1.1\",\"result\":[")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer srv.Close()

	n := NewNZBGet(srv.URL, "", "", nil)
	_, err := n.History(context.Background(), 0)
	if !errors.Is(err, errDownloaderUnavailable) {
		t.Fatalf("truncated body error = %v, want errDownloaderUnavailable", err)
	}

	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body>not nzbget</body></html>"))
	}))
	defer htmlSrv.Close()

	_, err = NewNZBGet(htmlSrv.URL, "", "", nil).History(context.Background(), 0)
	var reply nzbgetReply
	if !errors.As(err, &reply) || reply.method != "history" || reply.msg != "the address did not answer like NZBGet" {
		t.Fatalf("html 200 error = %v, want nzbgetReply{history, the address did not answer like NZBGet}", err)
	}
}

func TestDownloaderFailedSkipsSecondLookWhenHTTPAnswered(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nzbget reply", nzbgetReply{"history", "the address did not answer like NZBGet"}, true},
		{"http error", adapterHTTPError{status: http.StatusInternalServerError}, true},
		{"auth error", ErrAuth, true},
		{"unavailable", errDownloaderUnavailable, false},
		{"wrapped unknown", errors.New("boom"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := downloaderAnswered(tc.err); got != tc.want {
				t.Fatalf("downloaderAnswered(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
	// Verify secondLook itself is never called for nzbgetReply (no raw TLS probe to HTTP port).
	if !downloaderAnswered(nzbgetReply{"history", "bad"}) {
		t.Fatal("expected nzbgetReply to count as answered")
	}
	if doctor.Of(nzbgetReply{"history", "bad"}) != doctor.Unknown {
		t.Fatal("sanity: nzbgetReply should classify as doctor.Unknown without downloaderAnswered guard")
	}
}
