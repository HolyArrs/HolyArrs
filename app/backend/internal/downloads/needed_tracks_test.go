package downloads

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// trackRig makes the world's Slot disc 1 track 1 of an album, adds disc 1 track 2
// and disc 2 track 1, and sends grabs to a plugin Downloader. It returns the three Slots.
func trackRig(t *testing.T) (*world, *Manager, *pluginClient, []int64) {
	t.Helper()
	w, m := setup(t)
	w.exec(t, "UPDATE downloaders SET adapter = 'plugin-torrent', url = 'plugin://dl'")
	w.exec(t, "UPDATE sources SET url = 'plugin://idx', allow_local_network = 0")
	w.exec(t, "UPDATE releases SET link_ref = 'plugin://idx/get?id=1', info_hash = NULL")
	w.exec(t, "UPDATE titles SET kind = 'artist'")
	w.exec(t, `UPDATE items SET kind = 'track', name = 'Dawn', numbers = '{"disc":1,"track":1}'`)
	client := &pluginClient{}
	m.PluginEngine = func(string) Engine { return client }
	m.SourceTransport = func(context.Context, domain.Source) (http.RoundTripper, error) {
		return rtFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader([]byte("transfer"))), Request: r}, nil
		}), nil
	}
	slots := []int64{w.slotID}
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		var first mediafiles.Slot
		var it mediafiles.Item
		if err := database.Get(context.Background(), tx, "slots", w.slotID, &first); err != nil {
			return err
		}
		if err := database.Get(context.Background(), tx, "items", first.ItemID, &it); err != nil {
			return err
		}
		album := &mediafiles.Part{TitleID: it.TitleID, Kind: "album", Name: "First Light", SourceIDs: map[string]string{}, Pressings: []mediafiles.Pressing{}, SecondaryTypes: []string{}}
		if _, err := database.Insert(tx, "parts", album, domain.System); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE items SET part_id = ? WHERE id = ?", album.ID, it.ID); err != nil {
			return err
		}
		for _, x := range []struct {
			disc, number int
			name         string
		}{{1, 2, "Glass River"}, {2, 1, "Night Train"}} {
			n := &mediafiles.Item{TitleID: it.TitleID, PartID: &album.ID, Kind: "track", Name: &x.name, Numbers: mediafiles.Numbers{Disc: &x.disc, Track: &x.number}}
			if _, err := database.Insert(tx, "items", n, domain.System); err != nil {
				return err
			}
			s := &mediafiles.Slot{ItemID: n.ID, VersionID: first.VersionID, State: mediafiles.SlotChosen, ChosenReleaseID: &w.relID}
			if _, err := database.Insert(tx, "slots", s, domain.System); err != nil {
				return err
			}
			slots = append(slots, s.ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return w, m, client, slots
}

func TestGrabRechecksOnlyRequestedTracks(t *testing.T) {
	w, m, client, slots := trackRig(t)
	w.exec(t, "UPDATE releases SET verdict = json_set(verdict, '$.pick_slot_ids', json(?))", jsonIDs(slots))
	w.exec(t, "UPDATE slots SET chosen_release_id = NULL WHERE id = ?", slots[2])
	client.onAdd = func(r AddRequest) {
		if len(r.Tracks) != 2 || r.Tracks[1].Title != "Glass River" {
			t.Fatalf("tracks %+v", r.Tracks)
		}
		w.exec(t, "UPDATE slots SET chosen_release_id = NULL WHERE id = ?", slots[1])
		w.exec(t, "UPDATE slots SET chosen_release_id = ? WHERE id = ?", w.relID, slots[2])
	}
	id, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if d := w.download(t, id); !slices.Equal(d.SlotIDs, slots[:1]) || d.PartialTracks {
		t.Fatalf("download covers %v, partial %v, want only %v without confirmation", d.SlotIDs, d.PartialTracks, slots[0])
	}
}

func TestGrabRejectsChangedTrack(t *testing.T) {
	w, m, client, _ := trackRig(t)
	client.onAdd = func(AddRequest) {
		w.exec(t, "UPDATE slots SET chosen_release_id = NULL WHERE id = ?", w.slotID)
	}
	if _, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System); err == nil || w.countDownloads(t) != 0 {
		t.Fatalf("changed Slot accepted, err %v", err)
	}
}

func TestGrabPartialTracksOnRetry(t *testing.T) {
	w, m, client, slots := trackRig(t)
	ctx := context.Background()
	client.onAdd = func(r AddRequest) {
		if r.PartialTracks == nil {
			t.Fatal("no way to confirm the subset")
		}
		*r.PartialTracks = true
	}
	id, err := m.Grab(ctx, w.slotID, w.relID, domain.System)
	if err != nil || !w.download(t, id).PartialTracks {
		t.Fatalf("partial download not recorded, err %v", err)
	}
	// A retry that finds the first download cannot add tracks to the plugin's queue.
	w.exec(t, "UPDATE releases SET verdict = json_set(verdict, '$.pick_slot_ids', json(?))", jsonIDs(slots))
	w.exec(t, "UPDATE slots SET state = 'chosen', active_download_id = NULL, chosen_release_id = ?", w.relID)
	if got, err := m.Grab(ctx, w.slotID, w.relID, domain.System); err != nil || got != id || len(client.adds) != 1 || !slices.Equal(w.download(t, id).SlotIDs, slots[:1]) {
		t.Fatalf("retry changed the download, got %d, err %v", got, err)
	}
	// A fresh add that returns the same ID must replace the old confirmation.
	w.exec(t, "UPDATE downloads SET state = 'failed'")
	w.exec(t, "UPDATE slots SET state = 'chosen', active_download_id = NULL, chosen_release_id = ?", w.relID)
	client.onAdd = func(r AddRequest) {
		if len(r.Tracks) != len(slots) || r.PartialTracks != nil {
			t.Fatal("a full album cannot confirm a subset")
		}
	}
	if got, err := m.Grab(ctx, w.slotID, w.relID, domain.System); err != nil || got != id || len(client.adds) != 2 || w.download(t, id).PartialTracks {
		t.Fatalf("fresh send kept the old confirmation, got %d, err %v", got, err)
	}
}

func TestGrabTellsPluginNeededTracks(t *testing.T) {
	dawn, river, train := Track{1, 1, "Dawn"}, Track{1, 2, "Glass River"}, Track{2, 1, "Night Train"}
	for _, c := range []struct {
		name  string
		pack  bool // every Slot is on the Release's pick list
		sql   string
		want  []Track
		slots int // how many Slots the Download fills
	}{
		{"one missing track", false, "", []Track{dawn}, 1},
		{"whole album", true, "", []Track{dawn, river, train}, 3},
		{"a track chosen since for another Release", true, "UPDATE slots SET chosen_release_id = NULL WHERE id = (SELECT max(id) FROM slots)", []Track{dawn, river}, 2},
		{"a track already in the Library", true, "UPDATE slots SET state = 'in_library' WHERE id = (SELECT max(id) FROM slots)", []Track{dawn, river}, 2},
		{"a track deleted since", true, "DELETE FROM slots WHERE id = (SELECT max(id) FROM slots)", []Track{dawn, river}, 2},
		{"no disc number", false, `UPDATE items SET numbers = '{"track":1}'`, []Track{dawn}, 1},
		{"a track with no name", true, "UPDATE items SET name = NULL WHERE id = (SELECT max(id) FROM items)", nil, 3},
		{"a track with no number", true, "UPDATE items SET numbers = '{}' WHERE id = (SELECT max(id) FROM items)", nil, 3},
		{"movie", false, "UPDATE items SET kind = 'movie'", nil, 1},
		{"show", true, "UPDATE items SET kind = 'episode'", nil, 3},
		{"another kind of Downloader", true, "UPDATE downloaders SET adapter = 'qbittorrent'", nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, m, client, slots := trackRig(t)
			if c.pack {
				w.exec(t, "UPDATE releases SET verdict = json_set(verdict, '$.pick_slot_ids', json(?))", jsonIDs(slots))
			}
			if c.sql != "" {
				w.exec(t, c.sql)
			}
			id, err := m.Grab(context.Background(), w.slotID, w.relID, domain.System)
			if c.slots == 0 {
				if len(client.adds) != 0 {
					t.Fatalf("the plugin got %+v", client.adds)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(client.adds) != 1 || !slices.Equal(client.adds[0].Tracks, c.want) {
				t.Fatalf("adds %+v, want tracks %+v", client.adds, c.want)
			}
			// The Download must fill the same Slots the plugin was told about.
			if d := w.download(t, id); len(d.SlotIDs) != c.slots {
				t.Fatalf("Download fills %v, want %d Slots", d.SlotIDs, c.slots)
			}
		})
	}
}
