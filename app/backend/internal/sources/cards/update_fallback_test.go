package cards

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The default list address is indexers.json; cards.signed.json is the
// fallback when it can't be used.

func TestUpdaterFallback(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	id := firstID(t)
	for _, tc := range []struct {
		name    string
		newBody func(n uint64) []byte // nil: new address answers 503
		want    string
		oldHits int
	}{
		{"new works", func(n uint64) []byte { return sign(t, priv, list(t, n, "New")) }, "New", 0},
		{"new down", nil, "Old", 1},
		{"new bad signature", func(n uint64) []byte { return sign(t, other, list(t, n, "Bad")) }, "Old", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { current.Store(nil); currentCounter.Store(0) })
			n := inUse() + 1
			oldHits := 0
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/indexers.json":
					if tc.newBody == nil {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					w.Write(tc.newBody(n))
				case "/cards.signed.json":
					oldHits++
					w.Write(sign(t, priv, list(t, n, "Old")))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := &Updater{URL: srv.URL + "/indexers.json", Fallback: srv.URL + "/cards.signed.json",
				Dir: t.TempDir(), HTTP: srv.Client(), Keys: []ed25519.PublicKey{pub}}
			if err := u.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := Current()[id].Name; got != tc.want {
				t.Fatalf("name %q, want %q", got, tc.want)
			}
			if oldHits != tc.oldHits {
				t.Fatalf("old address hits %d, want %d", oldHits, tc.oldHits)
			}
		})
	}
}
