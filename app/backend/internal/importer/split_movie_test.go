package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestSplitMovieWhy(t *testing.T) {
	root := filepath.FromSlash("/dl/x")
	p := func(n string) string { return filepath.Join(root, filepath.FromSlash(n)) }
	const min = 60
	for _, c := range []struct {
		name  string
		files map[string]int // name -> seconds; the first is judged
		order []string
		want  bool
	}{
		{"CD01 and CD02", map[string]int{"CD01.avi": 49 * min, "CD02.avi": 49 * min}, []string{"CD01.avi", "CD02.avi"}, true},
		{"scene names", map[string]int{"M.1979.XviD.CD1-GRP.avi": 49 * min, "M.1979.XviD.CD2-GRP.avi": 49 * min}, []string{"M.1979.XviD.CD1-GRP.avi", "M.1979.XviD.CD2-GRP.avi"}, true},
		{"folders", map[string]int{"CD1/m.avi": 49 * min, "CD2/m.avi": 49 * min}, []string{"CD1/m.avi", "CD2/m.avi"}, true},
		{"part 2 movie on two discs", map[string]int{"M.Part.2.CD1.mkv": 49 * min, "M.Part.2.CD2.mkv": 49 * min}, []string{"M.Part.2.CD1.mkv", "M.Part.2.CD2.mkv"}, true},
		{"three parts", map[string]int{"m pt1.mkv": 33 * min, "m pt2.mkv": 33 * min, "m pt3.mkv": 33 * min}, []string{"m pt1.mkv", "m pt2.mkv", "m pt3.mkv"}, true},
		{"parts too short together", map[string]int{"CD1.avi": 20 * min, "CD2.avi": 20 * min}, []string{"CD1.avi", "CD2.avi"}, false},
		{"a part nobody can read", map[string]int{"CD1.avi": 49 * min, "CD2.avi": 0}, []string{"CD1.avi", "CD2.avi"}, false},
		{"one part only", map[string]int{"CD1.avi": 49 * min}, []string{"CD1.avi"}, false},
		{"the same part twice", map[string]int{"m.cd1.avi": 49 * min, "m.cd1.mkv": 49 * min}, []string{"m.cd1.avi", "m.cd1.mkv"}, false},
		{"other names", map[string]int{"alpha cd1.avi": 49 * min, "beta cd2.avi": 49 * min}, []string{"alpha cd1.avi", "beta cd2.avi"}, false},
		{"no part numbers", map[string]int{"a.avi": 49 * min, "b.avi": 49 * min}, []string{"a.avi", "b.avi"}, false},
	} {
		var cands []Candidate
		for _, n := range c.order {
			cands = append(cands, Candidate{Path: p(n)})
		}
		got := splitMovieWhy(root, p(c.order[0]), cands, c.files[c.order[0]], 98, func(path string) map[string]any {
			rel, _ := filepath.Rel(root, path)
			return map[string]any{"runtime_seconds": c.files[filepath.ToSlash(rel)]}
		})
		if (got != "") != c.want {
			t.Errorf("%s: %q, want split %v", c.name, got, c.want)
		}
	}
}

// mp4Lasting is a small video file whose header says it plays secs.
func mp4Lasting(secs int) []byte {
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1)
	binary.BigEndian.PutUint32(mvhd[16:20], uint32(secs))
	moov := append(audioMP4Box("mvhd", mvhd), bytes.Join([][]byte{audioMP4Track("vide", "hvc1", "und"), audioMP4Track("soun", "mp4a", "en")}, nil)...)
	return append(audioMP4Box("ftyp", []byte("isom\x00\x00\x00\x00isom")), audioMP4Box("moov", moov)...)
}

func TestMovieInTwoFilesIsHeldAndSaysSo(t *testing.T) {
	for _, c := range []struct {
		name, want string
		secs       []int
	}{
		{"two halves", "the movie is in 2 files that play 98 min together", []int{49 * 60, 49 * 60}},
		{"two halves of a shorter film", "it plays 30 min but the title runs 98 min", []int{30 * 60, 30 * 60}},
		{"one short file", "it plays 49 min but the title runs 98 min", []int{49 * 60}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := setup(t)
			var seen []string
			for i, secs := range c.secs {
				n := []string{"Dune Part Two (2024)/CD01.mp4", "Dune Part Two (2024)/CD02.mp4"}[i]
				data := mp4Lasting(secs)
				if err := os.MkdirAll(filepath.Join(w.dl, "Dune Part Two (2024)"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(w.dl, n), data, 0o600); err != nil {
					t.Fatal(err)
				}
				seen = append(seen, n)
			}
			if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
				if _, err := tx.Exec("UPDATE items SET runtime = 98"); err != nil {
					return err
				}
				js := []string{}
				for _, n := range seen {
					fi, err := os.Stat(filepath.Join(w.dl, n))
					if err != nil {
						return err
					}
					js = append(js, `{"name":"`+n+`","size":`+strconv.FormatInt(fi.Size(), 10)+`,"progress":1,"priority":1}`)
				}
				_, err := tx.Exec("UPDATE downloads SET files_seen = ? WHERE id = ?", "["+strings.Join(js, ",")+"]", w.dlID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			setFake(t, w.s, "refuse_tiny_releases", "true")
			imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			slot := slotOf(t, w)
			if slot.State != mediafiles.SlotNeedsADecision || slot.FileID != nil || slot.LastReason == nil || !strings.Contains(*slot.LastReason, c.want) {
				t.Fatalf("slot %+v, import %+v", slot, imp.Plan)
			}
			if entries, _ := os.ReadDir(w.lib); len(entries) != 0 {
				t.Fatal("something reached the Library")
			}
		})
	}
}
