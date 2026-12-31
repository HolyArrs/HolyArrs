package sources

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A whole-show "Get missing" leaves out an episode some Version has, and a
// season pack holding it follows the "every episode must gain" setting.
func TestSeasonSearchMissingEverywhere(t *testing.T) {
	const pack = "Copper.Valley.S01.1080p.WEB-DL.H.264-QUILL"
	for _, c := range []struct {
		name                       string
		other, everywhere, packAny bool
		taken                      bool
	}{
		{name: "this Version has it", everywhere: true},
		{name: "only the other has it", other: true, everywhere: true},
		{name: "partial packs allowed", other: true, everywhere: true, packAny: true, taken: true},
		{name: "a search of the Version", other: true, taken: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts := &tvServer{answer: func(url.Values) []string { return []string{pack} }}
			f := seedShow(t, ts.start(t), nil)
			_, uhd := addUHD(t, f)
			if c.packAny {
				setSetting(t, f.fixture, SettingPackUpgrade, "any")
			}
			holder := f.slots["S01E01"]
			if c.other {
				holder = uhd["S01E01"]
			}
			giveFile(t, f, holder)
			p := map[string]any{"version_id": f.verID, "by_hand": true, "kept_only": true}
			if c.everywhere {
				p["missing_everywhere"] = true
			}
			j := runKind(t, f.fixture, &Searcher{Store: f.s, PackReady: ready(true)}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, p)
			if j.State != "done" {
				t.Fatalf("job %s %+v", j.State, j.Error)
			}
			if !c.taken {
				rels, err := database.Select[domain.Release](context.Background(), f.s.Read(), "releases", "name = ? AND job_id = ?", pack, j.ID)
				if err != nil || len(rels) != 1 {
					t.Fatalf("pack of the season search: %v %d", err, len(rels))
				}
				rel := rels[0]
				if rel.State != "refused" || !hasCode(rel, "match.pack_share") {
					t.Fatalf("pack is %s %v", rel.State, reasonCodes(rel))
				}
				want := []int64{f.slots["S01E02"], f.slots["S01E03"]}
				if got := queuedSlots(t, f); !slices.Equal(got, want) {
					t.Fatalf("queued %v, want %v (%+v)", got, want, j.Result)
				}
				var narrowed int
				if err := f.s.Read().QueryRow("SELECT count(json_extract(params, '$.missing_everywhere')) FROM jobs WHERE kind = ?", jobs.KindSearchSlot).Scan(&narrowed); err != nil || narrowed != 2 {
					t.Fatalf("narrowed episode searches: %d %v", narrowed, err)
				}
				return
			}
			slots := PickSlots(relByName(t, f.fixture, pack))
			if got := slices.Contains(slots, f.slots["S01E01"]); got == c.everywhere || !slices.Contains(slots, f.slots["S01E02"]) {
				t.Fatalf("pack fills %v", slots)
			}
		})
	}
}

// giveFile puts a present file in a Slot, In library.
func giveFile(t *testing.T, f showFix, slot int64) {
	t.Helper()
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		var vid int64
		if err := tx.QueryRow("SELECT version_id FROM slots WHERE id = ?", slot).Scan(&vid); err != nil {
			return err
		}
		fl := &mediafiles.File{SlotIDs: []int64{slot}, VersionID: vid, RelativePath: "S01E01.mkv", Size: 1, AddedAt: time.Now(),
			Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
		if _, err := database.Insert(tx, "files", fl, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET state = 'in_library', good_enough = 1, file_id = ? WHERE id = ?", fl.ID, slot)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
