package cards

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// list builds a card list from the built-in one with the given counter and
// one card renamed, so a swap can be seen.
func list(t *testing.T, counter uint64, name string) []byte {
	t.Helper()
	var x map[string]any
	if err := json.Unmarshal(bundle, &x); err != nil {
		t.Fatal(err)
	}
	x["counter"] = counter
	x["cards"].([]any)[0].(map[string]any)["name"] = name
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sign(t *testing.T, priv ed25519.PrivateKey, payload []byte) []byte {
	t.Helper()
	b, _ := json.Marshal(signed{Payload: payload, Signature: ed25519.Sign(priv, payload)})
	return b
}

func firstID(t *testing.T) string {
	var x struct {
		Cards []struct {
			ID string `json:"id"`
		} `json:"cards"`
	}
	_ = json.Unmarshal(bundle, &x)
	return x.Cards[0].ID
}

func TestUpdaterSwapsSavesAndRefuses(t *testing.T) {
	t.Cleanup(func() { current.Store(nil); currentCounter.Store(0) })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	defer srv.Close()
	dir := t.TempDir()
	u := &Updater{URL: srv.URL + "/cards.signed.json", Dir: dir, HTTP: srv.Client(), Keys: []ed25519.PublicKey{pub}}
	id := firstID(t)
	ctx := context.Background()
	base := inUse()

	body = sign(t, other, list(t, base+5, "Wrong key"))
	if err := u.Check(ctx); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("other key: %v", err)
	}
	if Current()[id].Name == "Wrong key" {
		t.Fatal("unsigned list used")
	}

	body = sign(t, priv, list(t, base+5, "Five"))
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if got := Current()[id].Name; got != "Five" {
		t.Fatalf("name %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, savedName)); err != nil {
		t.Fatal("not saved")
	}

	body = sign(t, priv, list(t, base+4, "Older"))
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if got := Current()[id].Name; got != "Five" {
		t.Fatalf("older list used: %q", got)
	}
}

func TestUpdaterRefusesRedirectAndHTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.RedirectHandler("https://example.org/x", http.StatusFound))
	defer srv.Close()
	u := &Updater{URL: srv.URL, HTTP: srv.Client(), Keys: []ed25519.PublicKey{make([]byte, 32)}}
	if err := u.Check(context.Background()); err == nil {
		t.Fatal("redirect to another host followed")
	}
	u.URL = "http://example.org/cards.signed.json"
	if err := u.Check(context.Background()); err == nil {
		t.Fatal("plain http accepted")
	}
}

func TestNoKeysMeansBuiltin(t *testing.T) {
	u := &Updater{URL: "https://example.invalid/"}
	if len(u.keys()) != 0 {
		t.Skip("pinned keys are set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	u.Run(ctx)
	if current.Load() != nil {
		t.Fatal("list swapped with no keys")
	}
}
