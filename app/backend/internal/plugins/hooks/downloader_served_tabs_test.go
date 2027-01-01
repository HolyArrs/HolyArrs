package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
)

const tabsPasskey = "0a1b2c3d4e5f60718293a4b5c6d7e8f9"

// The Files, Peers and Trackers tabs of a served Downloader show what the
// plugin answers, as they do with the built-in code.
func TestPluginEngineServedTabs(t *testing.T) {
	answers := map[string]string{
		"files":    `[{"index":0,"name":"Show/a.mkv","size":100,"progress":0.5,"priority":1},{"index":1,"name":"Show/b.nfo","size":-4,"progress":7,"priority":0}]`,
		"peers":    `[{"address":"203.0.113.9:51413","client":"qBittorrent 5.0","progress":0.25,"speed":10,"up_speed":-3}]`,
		"trackers": `[{"url":"https://tracker.example.org","tier":1,"status":"working","seeds":4,"peers":-1,"next_check":60,"ref":"00112233aabbccdd"}]`,
	}
	var ids []string
	e := servedEngine(t, downloads.PluginConn{ID: 7, URL: "http://t:9091"}, func(j Job) Answer {
		var p struct {
			ID         string               `json:"id"`
			Downloader downloads.PluginConn `json:"downloader"`
		}
		_ = json.Unmarshal(j.Payload, &p)
		if p.Downloader.ID != 7 {
			return Answer{Error: "no downloader in the job"}
		}
		ids = append(ids, p.ID)
		return Answer{Data: json.RawMessage(answers[j.Op])}
	})
	var _ downloads.TorrentReader = e
	ctx := context.Background()

	files, err := e.TorrentFiles(ctx, servedID)
	wantFiles := []downloads.TorrentFile{{Index: 0, Name: "Show/a.mkv", Size: 100, Progress: 0.5, Priority: 1}, {Index: 1, Name: "Show/b.nfo", Progress: 1}}
	if err != nil || !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("files = %+v, %v", files, err)
	}
	peers, err := e.Peers(ctx, servedID)
	if err != nil || !reflect.DeepEqual(peers, []downloads.Peer{{Address: "203.0.113.9:51413", Client: "qBittorrent 5.0", Progress: 0.25, Speed: 10}}) {
		t.Errorf("peers = %+v, %v", peers, err)
	}
	trackers, err := e.Trackers(ctx, servedID)
	if err != nil || len(trackers) != 1 {
		t.Fatalf("trackers = %+v, %v", trackers, err)
	}
	got := trackers[0]
	if got.Ref == "" {
		t.Error("the tracker lost the name that tells it apart")
	}
	got.Ref = ""
	if want := (downloads.Tracker{URL: "https://tracker.example.org", Tier: 1, Status: "working", Seeds: 4, Peers: -1, NextCheck: 60}); got != want {
		t.Errorf("tracker = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(ids, []string{servedID, servedID, servedID}) {
		t.Errorf("asked for %v", ids)
	}

	// Nothing to show is an empty list, not a missing one.
	for op := range answers {
		answers[op] = `null`
	}
	files, err1 := e.TorrentFiles(ctx, servedID)
	peers, err2 := e.Peers(ctx, servedID)
	trackers, err3 := e.Trackers(ctx, servedID)
	if errors.Join(err1, err2, err3) != nil || files == nil || peers == nil || trackers == nil {
		t.Errorf("empty answers: %v %v %v, %v", files, peers, trackers, errors.Join(err1, err2, err3))
	}
}

// A passkey never leaves HolyArrs, whichever field a careless plugin puts it in.
func TestPluginEngineServedTrackersHidePasskeys(t *testing.T) {
	rows := []map[string]any{
		{"url": "https://tracker.example.org:443/" + tabsPasskey + "/announce", "status": "working"},
		{"url": "https://tracker.example.org:443/announce?passkey=" + tabsPasskey, "status": "working"},
		{"url": "https://me:" + tabsPasskey + "@tracker.example.org:443/announce"},
		{"url": tabsPasskey},
		{"url": tabsPasskey, "fixed": true},
		{"url": "udp://t.example.org:1337", "ref": "https://t.example.org/" + tabsPasskey},
		{"url": "udp://t.example.org:1337", "ref": tabsPasskey},
		{"url": "udp://t.example.org:1337", "status": tabsPasskey},
		{"url": "udp://t.example.org:1337", "status": "not_working", "message": "GET https://t.example.org/" + tabsPasskey + "/announce failed, passkey=" + tabsPasskey},
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	e := servedEngine(t, downloads.PluginConn{URL: "http://t:9091"}, func(Job) Answer { return Answer{Data: data} })
	got, err := e.Trackers(context.Background(), servedID)
	if err != nil || len(got) != len(rows) {
		t.Fatalf("trackers = %+v, %v", got, err)
	}
	for i, tr := range got {
		b, _ := json.Marshal(tr)
		if strings.Contains(string(b), tabsPasskey) {
			t.Errorf("row %d shows the passkey: %s", i, b)
		}
	}
	if got[0].URL != "https://tracker.example.org:443" {
		t.Errorf("address = %q", got[0].URL)
	}
	if got[0].Ref == "" || got[0].Ref == got[1].Ref {
		t.Errorf("two trackers of one site read as one: %q and %q", got[0].Ref, got[1].Ref)
	}
}

// A plugin without these jobs leaves its download without the tabs, and says
// nothing about the Downloader's health. Any other error keeps its own kind.
func TestPluginEngineServedTabsErrors(t *testing.T) {
	var answer string
	e := servedEngine(t, downloads.PluginConn{URL: "http://t:9091"}, func(Job) Answer { return Answer{Error: answer} })
	reads := map[string]func(*PluginEngine) error{
		"files":    func(e *PluginEngine) error { _, err := e.TorrentFiles(context.Background(), servedID); return err },
		"peers":    func(e *PluginEngine) error { _, err := e.Peers(context.Background(), servedID); return err },
		"trackers": func(e *PluginEngine) error { _, err := e.Trackers(context.Background(), servedID); return err },
	}
	for op, read := range reads {
		// The guard compares this one by value; wrapped, it would read as an answer from the Downloader.
		for _, answer = range []string{`"` + op + `" is not supported`, "Unsupported job"} {
			if err := read(e); err != downloads.ErrNotSupported {
				t.Errorf("%s, %q: %v", op, answer, err)
			}
		}
		answer = "download not found in the Downloader"
		if err := read(e); !errors.Is(err, downloads.ErrNotFound) {
			t.Errorf("%s, gone: %v", op, err)
		}
		answer = "the Downloader wants a sign-in"
		if err := read(e); !errors.Is(err, downloads.ErrAuth) {
			t.Errorf("%s, sign-in: %v", op, err)
		}
		// The plugin's own kind has no such jobs, so it is not asked.
		answer = "asked"
		if err := read(&PluginEngine{Broker: e.Broker, Plugin: "transmission"}); err != downloads.ErrNotSupported {
			t.Errorf("%s, own kind: %v", op, err)
		}
	}
}
