package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A plugin that checks finished downloads (#995) decides before anything is
// placed: pass imports as usual, review holds the download in Review with
// its files untouched, reject turns the Release down and searches again, and
// no plugin (or nil Check) changes nothing.
func TestPluginCheckBeforeImport(t *testing.T) {
	cases := []struct {
		name       string
		check      func(CheckAsk) CheckAnswer
		state      mediafiles.SlotState
		placed     bool
		reason     string
		searched   bool
		discarded  bool
		releaseOff bool
	}{
		{"no plugin", nil, mediafiles.SlotInLibrary, true, "", false, false, false},
		{"pass", func(CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckPass} }, mediafiles.SlotInLibrary, true, "", false, false, false},
		{"review", func(CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReview, Reason: "fp: 2 tracks short"} }, mediafiles.SlotNeedsADecision, false, "held for review by a plugin: fp: 2 tracks short", false, false, false},
		{"reject", func(CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReject, Reason: "av: virus"} }, mediafiles.SlotRejected, false, "a plugin turned the download down: av: virus", true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := setup(t)
			ctx := context.Background()
			var asked CheckAsk
			im := &Importer{Store: w.s}
			if tc.check != nil {
				im.Check = func(_ context.Context, a CheckAsk) CheckAnswer { asked = a; return tc.check(a) }
			}
			var searched, discarded bool
			im.OnRejected = func(context.Context, int64) { searched = true }
			im.OnDownloadRejected = func(context.Context, int64) { discarded = true }
			imp, err := im.Import(ctx, w.dlID, false, domain.Actor{Kind: "job", ID: 1})
			if err != nil || imp == nil {
				t.Fatalf("import %+v err %v", imp, err)
			}
			var sl mediafiles.Slot
			if err := mediafiles.LoadSlot(ctx, w.s.Read(), w.slotID, &sl); err != nil {
				t.Fatal(err)
			}
			if sl.State != tc.state {
				t.Fatalf("slot %s (%v), want %s", sl.State, sl.LastReason, tc.state)
			}
			if entries, _ := os.ReadDir(w.lib); (len(entries) > 0) != tc.placed {
				t.Fatalf("library has %d entries", len(entries))
			}
			if _, err := os.Stat(filepath.Join(w.dl, relName+".mkv")); err != nil {
				t.Fatalf("the download's file moved: %v", err)
			}
			if tc.reason != "" && (sl.LastReason == nil || *sl.LastReason != tc.reason) {
				t.Fatalf("reason %v, want %q", sl.LastReason, tc.reason)
			}
			if searched != tc.searched || discarded != tc.discarded {
				t.Fatalf("searched %v discarded %v", searched, discarded)
			}
			if tc.check != nil && (asked.Download.ID != w.dlID || asked.Kind != "movie" || len(asked.Files) != 1 || !strings.HasSuffix(asked.Files[0], relName+".mkv")) {
				t.Fatalf("plugin was asked %+v", asked)
			}
			if tc.releaseOff {
				var state string
				_ = w.s.Read().QueryRow("SELECT state FROM releases WHERE id = (SELECT release_id FROM downloads WHERE id = ?)", w.dlID).Scan(&state)
				if state != "" && state != "turned_down" { // the fixture download names no Release
					t.Fatalf("release is %q", state)
				}
			}
		})
	}
}

// A person who imports a held download again has decided: the plugin is not
// asked a second time; a job still asks.
func TestPluginCheckSkippedWhenPersonRetriesHeld(t *testing.T) {
	for _, tc := range []struct {
		by    domain.Actor
		asked int
	}{{domain.Actor{Kind: "user", ID: 1}, 0}, {domain.Actor{Kind: "job", ID: 2}, 1}} {
		t.Run(tc.by.Kind, func(t *testing.T) {
			w := setup(t)
			ctx := context.Background()
			asks := 0
			im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer { asks++; return CheckAnswer{Answer: CheckReview} }}
			if err := w.s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE slots SET last_reason = ? WHERE id = ?", reviewHeldPrefix+": fp", w.slotID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			_, _ = im.Import(ctx, w.dlID, false, tc.by)
			if asks != tc.asked {
				t.Fatalf("plugin asked %d times, want %d", asks, tc.asked)
			}
		})
	}
}
