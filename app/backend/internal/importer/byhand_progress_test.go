package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// byHandSaid keeps the messages about an import by hand.
type byHandSaid struct{ got []ByHandProgress }

func (s *byHandSaid) Publish(topic string, data any) uint64 {
	if topic == "manual_import" {
		s.got = append(s.got, data.(ByHandProgress))
	}
	return 0
}

// Each file is named before it is worked on, with the result of the one before
// it, also when that one was refused or failed.
func TestByHandTellsOfEachFile(t *testing.T) {
	w := showSetup(t, []int{2})
	loose := t.TempDir()
	one, gone, two := filepath.Join(loose, ep(1)), filepath.Join(loose, "gone", ep(3)), filepath.Join(loose, ep(2))
	outside := filepath.Join(t.TempDir(), ep(4))
	for _, p := range []string{one, two, outside} {
		write(t, p, 2048)
	}
	said := &byHandSaid{}
	im := &Importer{Store: w.s, SavePath: loose, Live: said, byHandRun: "tab-1"}
	items := []ByHandItem{{Path: one, SlotID: w.slots[1]}, {Path: outside, SlotID: w.slots[4]}, {Path: gone, SlotID: w.slots[3]}, {Path: two, SlotID: w.slots[2]}}
	res, err := im.ImportByHand(context.Background(), items, domain.System)
	if err != nil || len(res) != len(items) || res[0].Outcome != "placed" || res[1].Outcome != "refused" || res[2].Outcome == "placed" {
		t.Fatalf("import %+v %v", res, err)
	}
	if len(said.got) != len(items)+1 {
		t.Fatalf("%d messages for %d files: %+v", len(said.got), len(items), said.got)
	}
	for i, m := range said.got {
		next := ""
		if i < len(items) {
			next = items[i].Path
		}
		if m.Run != "tab-1" || m.Done != i || m.Path != next {
			t.Errorf("message %d: %+v", i, m)
		}
		if i == 0 {
			if m.Result != nil {
				t.Errorf("a result before any file: %+v", m.Result)
			}
		} else if m.Result == nil || *m.Result != res[i-1] {
			t.Errorf("message %d has %+v, the answer %+v", i, m.Result, res[i-1])
		}
	}
}

// Only a request that names its run is told of: a plugin or a script that sends
// none, or a name too long to be a page's, imports as before.
func TestByHandRunInTheRequest(t *testing.T) {
	for _, c := range []struct {
		name, run string
		told      int
	}{{"named", "tab-1", 2}, {"none", "", 0}, {"too long", strings.Repeat("x", maxByHandRun+1), 0}} {
		t.Run(c.name, func(t *testing.T) {
			w := showSetup(t, []int{2})
			loose := t.TempDir()
			src := filepath.Join(loose, ep(1))
			write(t, src, 2048)
			said := &byHandSaid{}
			h := &Handlers{Deps{Store: w.s, SavePath: loose, Live: said}}
			body, _ := json.Marshal(map[string]any{"run": c.run, "items": []ByHandItem{{Path: src, SlotID: w.slots[1]}}})
			rec := httptest.NewRecorder()
			h.importByHand(rec, httptest.NewRequest(http.MethodPost, "/api/v1/manual-import", bytes.NewReader(body)))
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"placed":1`) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if len(said.got) != c.told {
				t.Fatalf("messages %+v", said.got)
			}
		})
	}
}
