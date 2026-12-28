package migrate

import (
	"context"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
	"github.com/HolyArrs/holyarrs/app/backend/internal/migrate/secretsfile"
)

// A qBittorrent read with its API key (5.2 and later) keeps that key and no
// user name, since a user name makes HolyArrs send the key as a password; the
// next app that knows its user name does not add one.
func TestImportedQbittorrentKeepsAPIKey(t *testing.T) {
	l := newMoveLab(t)
	ctx := context.Background()
	v, err := secrets.Open(ctx, l.st, make([]byte, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	l.mv.Secrets = v
	if err := secretsfile.SaveMoveCredential(ctx, l.st, v, string(QBittorrent), secretsfile.MoveCredential{Address: "http://10.0.0.5:8090", APIKey: "qbt-test-key", AllowLocalNetwork: true}, domain.System); err != nil {
		t.Fatal(err)
	}
	r := &run{m: l.mv, ctx: ctx, by: domain.Actor{Kind: "user", ID: 1}, owner: 1, people: map[string]int64{}, rep: &Report{Counts: map[string]int{}}}
	r.move = newTestMove(t, l)
	it := Item{Key: "downloader:qbit", Name: "qBittorrent", Downloader: &DownloaderPlan{Adapter: "qbittorrent", URL: "http://10.0.0.5:8090", Username: "admin"}}
	if got, why := r.one(GroupDownloaders, it); got != ResCreated || !strings.Contains(why, "keeps the key you typed") {
		t.Fatal(got, why)
	}
	check := func(when string) {
		t.Helper()
		var ref *int64
		var user, state string
		if err := l.st.Read().QueryRow("SELECT secret_ref, username, state FROM downloaders WHERE name = 'qBittorrent'").Scan(&ref, &user, &state); err != nil || ref == nil {
			t.Fatal(when, ref, err)
		}
		if got, _ := v.Get(ctx, *ref); got != "qbt-test-key" || user != "" || state != "disabled" {
			t.Fatalf("%s: user %q state %s, right key %v", when, user, state, got == "qbt-test-key")
		}
	}
	check("import")
	again := it
	again.Key = "downloader:qbit-from-radarr"
	if got, why := r.one(GroupDownloaders, again); got != ResAlready || strings.Contains(why, "user name") {
		t.Fatal(got, why)
	}
	check("second app")
}
