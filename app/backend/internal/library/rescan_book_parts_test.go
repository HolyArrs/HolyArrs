package library

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

// playlist is an audiobook's parts as they are kept: number, name and what is
// not on disk.
const playlist = `SELECT json_extract(f.media_info, '$.part') || '=' || replace(f.relative_path, v.folder_name || '/', '') || iif(f.state = 'missing', ' missing', '') || iif(s.file_id = f.id, ' first', '')
	FROM files f JOIN versions v ON v.id = f.version_id JOIN slots s ON s.version_id = v.id WHERE f.role = 'main' AND v.book_format = 'audiobook' ORDER BY json_extract(f.media_info, '$.part'), f.relative_path`

// write puts one mp3 of The Salt Lantern into its folder, left alone for an
// hour. Its length tells it from the others.
func (r *bookRig) write(name string, track, seconds int) {
	r.t.Helper()
	b := bookfiles.SaltLanternAudio
	b.Album, b.Title, b.Track, b.Seconds = b.Title, "", track, seconds
	if err := bookfiles.Write(r.root, []bookfiles.File{{Path: saltDir + "/" + name, Data: bookfiles.Make(path.Ext(name), b)}}); err != nil {
		r.t.Fatal(err)
	}
	r.touch(saltDir+"/"+name, time.Hour)
}

func (r *bookRig) touch(rel string, ago time.Duration) {
	r.t.Helper()
	at := r.clock.Add(-ago)
	if err := os.Chtimes(filepath.Join(r.root, rel), at, at); err != nil {
		r.t.Fatal(err)
	}
}

// heard is a Library whose only book is what write put there.
func heard(t *testing.T, write func(r *bookRig)) *bookRig {
	t.Helper()
	r := books(t)
	r.shelf["bk-lantern"] = saltLantern()
	write(r)
	if got := r.adopt(AdoptChoice{Folder: saltDir, ID: "holyarrs:bk-lantern"}); got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	return r
}

// A file that makes the order of the parts a guess is left for a person, and
// the known order stays.
func TestRescanKeepsKnownOrder(t *testing.T) {
	names := []string{"The Tide", "Opening", "Keeper", "Ashes", "End"}
	r := heard(t, func(r *bookRig) {
		for i, n := range names {
			r.write(n+".mp3", i+1, 5+i)
		}
	})
	const want = "1=The Tide.mp3 first | 2=Opening.mp3 | 3=Keeper.mp3 | 4=Ashes.mp3 | 5=End.mp3"
	r.want("the parts by their tags", want, playlist)
	r.write("Bonus.mp3", 0, 12)
	r.rescan(RescanResult{})
	r.want("with a file of no number", want, playlist)
	r.write("Keeper.mp3", 3, 20)
	r.rescan(RescanResult{})
	r.want("after a part changed too", want, playlist)
	r.want("the changed part is read", "20", "SELECT round(json_extract(media_info, '$.length_ms') / 1000.0) FROM files WHERE relative_path LIKE '%Keeper.mp3'")
}

// A part that was away and is back has its own place, whatever was read
// meanwhile.
func TestRescanPartComesBack(t *testing.T) {
	r := heard(t, func(r *bookRig) {
		for i := range 12 {
			r.write(fmt.Sprintf("Part %d.mp3", i+1), 0, 5+i)
		}
	})
	want := r.list(playlist)
	away := filepath.Join(t.TempDir(), "away.mp3")
	nine := filepath.Join(r.root, saltDir, "Part 9.mp3")
	if err := os.Rename(nine, away); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Missing: 1})
	r.write("Part 11.mp3", 0, 30)
	r.rescan(RescanResult{})
	r.want("no part moves up", "9=Part 9.mp3 missing | 10=Part 10.mp3 | 11=Part 11.mp3 | 12=Part 12.mp3",
		"SELECT * FROM ("+playlist+") LIMIT -1 OFFSET 8")
	r.write("Part 0.mp3", 0, 31) // all numbers change while part 9 is away
	r.rescan(RescanResult{Found: 1})
	if err := os.Rename(away, nine); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Back: 1})
	r.want("all there", "1=Part 0.mp3 first | 2=Part 1.mp3 | 3=Part 2.mp3 | 4=Part 3.mp3 | 5=Part 4.mp3 | 6=Part 5.mp3 | 7=Part 6.mp3 | 8=Part 7.mp3 | 9=Part 8.mp3 | "+
		"10=Part 9.mp3 | 11=Part 10.mp3 | 12=Part 11.mp3 | 13=Part 12.mp3", playlist)
	if want == "" {
		t.Error("nothing was brought in")
	}
}

// Parts renamed so that their names count play in that order. A name that only
// makes the order a guess changes nothing.
func TestRescanRenamedIntoOrder(t *testing.T) {
	r := heard(t, func(r *bookRig) {
		for i, n := range []string{"alpha", "beta", "gamma"} {
			r.write(n+".mp3", 0, 5+i)
		}
	})
	r.rename(saltDir+"/beta.mp3", saltDir+"/delta.mp3")
	r.rescan(RescanResult{})
	r.want("one other name", "1=alpha.mp3 first | 2=delta.mp3 | 3=gamma.mp3", playlist)
	for from, to := range map[string]string{"alpha": "02", "delta": "03", "gamma": "01"} {
		r.rename(saltDir+"/"+from+".mp3", saltDir+"/"+to+".mp3")
	}
	r.rescan(RescanResult{})
	r.want("numbered", "1=01.mp3 first | 2=02.mp3 | 3=03.mp3", playlist)
	r.want("the same files", "7 | 5 | 6", "SELECT cast(round(json_extract(media_info, '$.length_ms') / 1000.0) AS INTEGER) FROM files ORDER BY relative_path")
}

// A last part that is gone stays known as missing when another part changes,
// until a new file takes its place.
func TestRescanLastPartMissing(t *testing.T) {
	r := heard(t, func(r *bookRig) {
		for i := range 5 {
			r.write(fmt.Sprintf("%02d.mp3", i+1), 0, 5+i)
		}
	})
	r.remove(saltDir + "/05.mp3")
	r.rescan(RescanResult{Missing: 1})
	r.write("02.mp3", 0, 20)
	r.rescan(RescanResult{})
	r.want("after another part changed", "1=01.mp3 first | 2=02.mp3 | 3=03.mp3 | 4=04.mp3 | 5=05.mp3 missing", playlist)
	r.write("05 - The End.mp3", 0, 21)
	r.rescan(RescanResult{Found: 1})
	r.want("replaced", "1=01.mp3 first | 2=02.mp3 | 3=03.mp3 | 4=04.mp3 | 5=05 - The End.mp3", playlist)
}

// A part that stays missing while others are read again keeps its place between
// them, and what was unsure before is not said any more.
func TestRescanPlaceOfMissingPart(t *testing.T) {
	for _, c := range []struct {
		name         string
		start        []string
		gone, fresh  string
		want, doubts string
	}{
		{"new before it", []string{"01", "02", "04", "05"}, "04", "03",
			"1=01.mp3 first | 2=02.mp3 | 3=03.mp3 | 4=04.mp3 missing | 5=05.mp3", "track 4 is not there"},
		{"new after it", []string{"01", "02", "03", "06"}, "03", "05",
			"1=01.mp3 first | 2=02.mp3 | 3=03.mp3 missing | 4=05.mp3 | 5=06.mp3", "track 3, 4 is not there"},
		{"new after the last", []string{"01", "02", "03"}, "03", "05",
			"1=01.mp3 first | 2=02.mp3 | 3=03.mp3 missing | 4=05.mp3", "track 3, 4 is not there"},
		{"the first gone", []string{"01", "02", "04", "05"}, "01", "03",
			"1=01.mp3 missing | 2=02.mp3 first | 3=03.mp3 | 4=04.mp3 | 5=05.mp3", "track 1 is not there"},
		{"in two discs", []string{"CD1/01", "CD1/02", "CD1/03", "CD2/01", "CD2/02", "CD2/03"}, "CD2/02", "CD1/04",
			"1=CD1/01.mp3 first | 2=CD1/02.mp3 | 3=CD1/03.mp3 | 4=CD1/04.mp3 | 5=CD2/01.mp3 | 6=CD2/02.mp3 missing | 7=CD2/03.mp3", "disc 2, track 2 is not there"},
	} {
		t.Run(c.name, func(t *testing.T) {
			put := func(r *bookRig, name string, seconds int) {
				n, err := strconv.Atoi(name[len(name)-2:])
				if err != nil {
					t.Fatal(err)
				}
				r.write(name+".mp3", n, seconds)
			}
			r := heard(t, func(r *bookRig) {
				for i, n := range c.start {
					put(r, n, 5+i)
				}
			})
			r.remove(saltDir + "/" + c.gone + ".mp3")
			r.rescan(RescanResult{Missing: 1})
			put(r, c.fresh, 30)
			r.rescan(RescanResult{Found: 1})
			r.want("the parts", c.want, playlist)
			r.want("the doubts", c.doubts, "SELECT coalesce(group_concat(json_extract(d.value, '$.detail'), ' | '), '') FROM files f, json_each(f.media_info, '$.doubts') d")
			r.rescan(RescanResult{})
			r.want("and stay", c.want, playlist)
		})
	}
}

// A book that was copied to another folder and deleted in the old one, with the
// same names or others, is taken in from there by the copy it had.
func TestAdoptMovedByCopying(t *testing.T) {
	for _, name := range []string{"The Drowned Observatory - %d.mp3", "%02d.mp3"} {
		r := stocked(t)
		const to = "Elsewhere/The Drowned Observatory"
		for i := range 80 {
			r.rename(fmt.Sprintf("%s/The Drowned Observatory - %d.mp3", drownDir, i+1), to+"/"+fmt.Sprintf(name, i+1))
		}
		r.rename(drownDir+"/book.cue", to+"/book.cue")
		r.remove(drownDir)
		r.settle(r.clock.Add(-2 * time.Hour))
		r.rescan(RescanResult{Missing: 80})
		r.wantPlan("the scan", to+": matched The Drowned Observatory, 80 mp3 ed-o\n"+saltDir+": in_library The Salt Lantern")
		if got := r.adopt(AdoptChoice{Folder: to, ID: "holyarrs:bk-observatory"}); got[0].Error != "" {
			t.Fatalf("%+v", got)
		}
		r.want("one copy, in the new place", "holyarrs:ed-o "+to+" "+to+"/"+fmt.Sprintf(name, 1)+" +79",
			`SELECT e.source_id || ' ' || v.folder_name || ' ' || f.relative_path || ' +' || (SELECT count(*) FROM files c WHERE c.parent_file_id = f.id AND c.role = 'main')
			FROM versions v JOIN titles t ON t.id = v.title_id JOIN slots s ON s.version_id = v.id JOIN files f ON f.id = s.file_id JOIN book_editions e ON e.id = v.book_edition_id WHERE t.name = 'The Drowned Observatory'`)
		r.want("no old file is left", "0", missing)
		r.rescan(RescanResult{})
	}
}
