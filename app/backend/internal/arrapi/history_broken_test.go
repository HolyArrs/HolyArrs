package arrapi

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// placedGrab is a grab whose files came in: one download of the Slots, and
// one file per group of them.
type placedGrab struct {
	event, release int64
	files          []int64
}

func (r *phoneRig) placed(title int64, name, mode string, groups ...[]int64) placedGrab {
	r.t.Helper()
	all := slices.Concat(groups...)
	g := placedGrab{release: r.release(nil, name, "chosen", true, all, "", "")}
	dl := r.exec(`INSERT INTO downloaders (created_at, created_by, updated_at, updated_by, name, adapter, protocol, url)
		VALUES (?, '{}', ?, '{}', ?, 'sabnzbd', 'usenet', 'http://sab:8080')`, pinStamp, pinStamp, name)
	down := r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, release_id, slot_ids, external_id, progress, state, started_by)
		VALUES (?, '{}', ?, '{}', ?, ?, ?, ?, 1, 'cleaned', '{}')`, pinStamp, pinStamp, dl, g.release, jsonIDsOf(all), name)
	if err := r.st.Write(context.Background(), func(tx *sql.Tx) error {
		imp := &mediafiles.Import{DownloadID: &down, FromPath: "/dl", Kind: "episodes", Mode: mode, State: "done", Plan: []mediafiles.PlanStep{}, Result: []mediafiles.PlaceResult{}}
		if mode == "auto" {
			if _, err := database.Insert(tx, "imports", imp, domain.System); err != nil {
				return err
			}
		}
		for i, slots := range groups {
			var ver int64
			if err := tx.QueryRow("SELECT version_id FROM slots WHERE id = ?", slots[0]).Scan(&ver); err != nil {
				return err
			}
			rel := fmt.Sprintf("%s/%d.mkv", name, i)
			var root string
			if err := tx.QueryRow("SELECT l.path FROM versions v JOIN library_folders l ON l.id = v.library_folder_id WHERE v.id = ?", ver).Scan(&root); err != nil {
				return err
			}
			fi, err := onDisk(filepath.Join(root, rel), "old")
			if err != nil {
				return err
			}
			f := &mediafiles.File{SlotIDs: slots, VersionID: ver, RelativePath: rel, Size: fi.Size(), Languages: []string{},
				MediaInfo: map[string]any{"inspection_size": fi.Size(), "inspection_modified": strconv.FormatInt(fi.ModTime().UnixNano(), 10)},
				Origin:    "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
			if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
				return err
			}
			g.files = append(g.files, f.ID)
			src := fmt.Sprintf("/dl/%d.mkv", i)
			imp.Plan = append(imp.Plan, mediafiles.PlanStep{SourceFile: src, TargetSlotIDs: slots, Method: "hardlink", Why: []string{}})
			imp.Result = append(imp.Result, mediafiles.PlaceResult{SourceFile: src, Outcome: "placed"})
			for _, s := range slots {
				if _, err := tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library', good_enough = 1 WHERE id = ?", f.ID, s); err != nil {
					return err
				}
			}
		}
		if mode == "auto" {
			return database.Update(tx, "imports", imp, domain.System)
		}
		_, err := database.Insert(tx, "imports", imp, domain.System)
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	e := &domain.Event{Actor: domain.System, Kind: "download_sent", TitleID: &title, SlotID: &all[0], DownloadID: &down, Summary: "sent", Data: map[string]any{"release_id": g.release}}
	if err := r.st.AddEvent(context.Background(), e); err != nil {
		r.t.Fatal(err)
	}
	g.event = e.ID
	return g
}

// onDisk writes a file as it is at some time of its own.
func onDisk(path, body string) (os.FileInfo, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return nil, err
	}
	return os.Stat(path)
}

func jsonIDsOf(ids []int64) string {
	out := "["
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprint(id)
	}
	return out + "]"
}

// marked lists the files reported damaged, searched the Slots queued for a search.
func (r *phoneRig) marked() []int64 {
	return r.ids("SELECT id FROM files WHERE json_extract(media_info, '$." + mediafiles.DamagedKey + "') = 1 ORDER BY id")
}

func (r *phoneRig) searched() []int64 {
	return r.ids("SELECT json_extract(subject, '$.id') FROM jobs WHERE kind = '" + jobs.KindSearchSlot + "' ORDER BY 1")
}

func (r *phoneRig) ids(q string) []int64 {
	r.t.Helper()
	rows, err := r.st.Read().Query(q)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func (r *phoneRig) releaseState(id int64) (state string) {
	_ = r.st.Read().QueryRow("SELECT state FROM releases WHERE id = ?", id).Scan(&state)
	return state
}

// The damaged file of a grab is known when one file holds all it was for, or
// when the call names it. Only that file is marked, and only its Slots searched.
func TestFailingAnImportedGrabMarksItsFile(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mode     string
		groups   func(s []int64) [][]int64
		before   func(r *phoneRig, s []int64, g placedGrab)
		body     func(g placedGrab) string
		code     int
		marked   []int // index of the files marked
		searched []int // index of the Slots searched
	}{
		{"one episode", "auto", one, nil, nil, 200, []int{0}, []int{0}},
		{"one episode, no body", "auto", one, nil, func(placedGrab) string { return "" }, 200, []int{0}, []int{0}},
		{"imported by hand", "by_hand", one, nil, nil, 200, []int{0}, []int{0}},
		{"two episodes in one file", "auto", double, nil, nil, 200, []int{0}, []int{0, 1}},
		{"a pack", "auto", pack, nil, nil, 200, nil, []int{0, 1, 2}},
		{"a pack, its file named", "auto", pack, nil, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[1]) }, 200, []int{1}, []int{1}},
		{"a pack, a file of another grab named", "auto", pack, nil, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[2]+1) }, 409, nil, nil},
		{"a pack, the named file replaced since", "auto", pack, replacedSince, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 409, nil, nil},
		{"a pack, the named file protected", "auto", pack, protectFirst, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 409, nil, nil},
		{"a pack, the named file look-only", "auto", pack, lookOnly, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 409, nil, nil},
		{"the id of the other app is not read", "auto", pack, nil, func(g placedGrab) string { return fmt.Sprintf(`{"movieFileId":%d}`, g.files[1]) }, 200, nil, []int{0, 1, 2}},
		{"an id that is no number", "auto", pack, nil, func(placedGrab) string { return `{"episodeFileId":"x"}` }, 400, nil, nil},
		{"an id of 0", "auto", one, nil, func(placedGrab) string { return `{"episodeFileId":0}` }, 200, []int{0}, []int{0}},
		{"a form body", "auto", one, nil, func(placedGrab) string { return "id=5" }, 200, []int{0}, []int{0}},
		{"an array body", "auto", one, nil, func(placedGrab) string { return "[]" }, 200, []int{0}, []int{0}},
		{"a plain text body", "auto", pack, nil, func(placedGrab) string { return "failed" }, 200, nil, []int{0, 1, 2}},
		{"an object cut short", "auto", pack, nil, func(placedGrab) string { return `{"episodeFileId":` }, 200, nil, []int{0, 1, 2}},
		{"the id of the other app is no number", "auto", one, nil, func(placedGrab) string { return `{"movieFileId":"x"}` }, 200, []int{0}, []int{0}},
		{"a pack grabbed for one episode", "auto", onePack, nil, nil, 200, nil, []int{0}},
		{"a pack grabbed for one episode, its file named", "auto", onePack, nil, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 200, []int{0}, []int{0}},
		{"a release of more episodes than came in", "auto", one, moreMatched, nil, 200, nil, []int{0, 1, 2}},
		{"another file on disk, not rescanned yet", "auto", one, swapped, nil, 200, nil, []int{0}},
		{"another file on disk as big, not rescanned yet", "auto", one, touched, nil, 200, nil, []int{0}},
		{"another file on disk, named", "auto", pack, swapped, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 409, nil, nil},
		{"another file on disk, rescanned", "auto", one, rescanned, nil, 200, nil, []int{0}},
		{"not there on disk", "auto", one, unreadable, nil, 200, nil, []int{0}},
		{"a pack, the named file missing", "auto", pack, missing, func(g placedGrab) string { return fmt.Sprintf(`{"episodeFileId":%d}`, g.files[0]) }, 200, nil, []int{0}},
		{"replaced since", "auto", one, replacedSince, nil, 200, nil, []int{0}},
		{"protected", "auto", one, protectFirst, nil, 200, nil, []int{0}},
		{"look-only", "auto", one, lookOnly, nil, 200, nil, []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPhoneRig(t)
			title, items := r.show("Lab Show", "1", true, 4, func(int) string { return "" })
			var s []int64
			for _, it := range items {
				s = append(s, r.slotOf(it))
			}
			groups := tc.groups(s)
			name := map[int]string{1: "Lab.Show.S01E01.1080p.WEB-GRP", 3: "Lab.Show.S01.1080p.WEB-GRP"}[len(groups)]
			if len(groups[0]) == 2 {
				name = "Lab.Show.S01E01E02.1080p.WEB-GRP"
			}
			if strings.Contains(tc.name, "pack grabbed for one") {
				name = "Lab.Show.S01.1080p.WEB-GRP"
			}
			g := r.placed(title, name, tc.mode, groups...)
			r.placed(title, "Lab.Show.S01E04.1080p.WEB-GRP", "auto", s[3:4])
			if tc.before != nil {
				tc.before(r, s, g)
			}
			body := "{}"
			if tc.body != nil {
				body = tc.body(g)
			}
			code, b := r.call("sonarr", "POST", "history/failed/"+itoa(g.event), body)
			if code != tc.code {
				t.Fatalf("%d %s", code, b)
			}
			var marked, searched []int64
			for _, i := range tc.marked {
				marked = append(marked, g.files[i])
			}
			for _, i := range tc.searched {
				searched = append(searched, s[i])
			}
			if got := r.marked(); !slices.Equal(got, marked) {
				t.Errorf("marked %v, want %v", got, marked)
			}
			if got := r.searched(); !slices.Equal(got, searched) {
				t.Errorf("searched %v, want %v", got, searched)
			}
			want := "turned_down"
			if tc.code != 200 {
				want = "chosen"
			}
			if got := r.releaseState(g.release); got != want {
				t.Errorf("release %s, want %s", got, want)
			}
		})
	}
}

func one(s []int64) [][]int64     { return [][]int64{s[:1]} }
func double(s []int64) [][]int64  { return [][]int64{s[:2]} }
func onePack(s []int64) [][]int64 { return one(s) }
func pack(s []int64) [][]int64    { return [][]int64{s[:1], s[1:2], s[2:3]} }

// replacedSince gives the first Slot a file that came after the import.
func replacedSince(r *phoneRig, s []int64, g placedGrab) {
	later := r.exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, size, added_at, languages, media_info, origin, placed_by, role, state)
		SELECT '2999-01-01T00:00:00.000000000Z', '{}', updated_at, '{}', slot_ids, version_id, 'later.mkv', 1, added_at, '[]', '{}', 'imported', 'hardlink', 'main', 'present' FROM files WHERE id = ?`, g.files[0])
	r.exec("UPDATE files SET state = 'replaced' WHERE id = ?", g.files[0])
	r.exec("UPDATE slots SET file_id = ? WHERE id = ?", later, s[0])
}

// pathOf is where the grab's first file is on disk.
func (r *phoneRig) pathOf(g placedGrab) string {
	r.t.Helper()
	var root, rel string
	if err := r.st.Read().QueryRow(`SELECT l.path, f.relative_path FROM files f JOIN versions v ON v.id = f.version_id
		JOIN library_folders l ON l.id = v.library_folder_id WHERE f.id = ?`, g.files[0]).Scan(&root, &rel); err != nil {
		r.t.Fatal(err)
	}
	return filepath.Join(root, rel)
}

// swapped puts a person's own copy where the grab's file was.
func swapped(r *phoneRig, _ []int64, g placedGrab) {
	if _, err := onDisk(r.pathOf(g), "my own copy"); err != nil {
		r.t.Fatal(err)
	}
}

// touched does so with a copy of the very same size.
func touched(r *phoneRig, _ []int64, g placedGrab) {
	p := r.pathOf(g)
	if _, err := onDisk(p, "own"); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Chtimes(p, pinClock, pinClock); err != nil {
		r.t.Fatal(err)
	}
}

// rescanned is that copy after a rescan took in its facts.
func rescanned(r *phoneRig, s []int64, g placedGrab) {
	swapped(r, s, g)
	fi, err := os.Stat(r.pathOf(g))
	if err != nil {
		r.t.Fatal(err)
	}
	r.exec("UPDATE files SET media_info = json_set(media_info, '$.inspection_size', ?, '$.inspection_modified', ?, '$."+mediafiles.ReplacedKey+"', json('true')) WHERE id = ?",
		fi.Size(), strconv.FormatInt(fi.ModTime().UnixNano(), 10), g.files[0])
}

func unreadable(r *phoneRig, _ []int64, g placedGrab) {
	if err := os.Remove(r.pathOf(g)); err != nil {
		r.t.Fatal(err)
	}
}

// missing is a file a rescan found gone.
func missing(r *phoneRig, s []int64, g placedGrab) {
	unreadable(r, s, g)
	r.exec("UPDATE files SET state = 'missing' WHERE id = ?", g.files[0])
}

// moreMatched makes the release one of three episodes, of which one came in.
func moreMatched(r *phoneRig, s []int64, g placedGrab) {
	r.exec("UPDATE releases SET matched_slot_ids = ? WHERE id = ?", jsonIDsOf(s[:3]), g.release)
}

func protectFirst(r *phoneRig, _ []int64, g placedGrab) {
	r.exec("UPDATE files SET protected = 1 WHERE id = ?", g.files[0])
}

func lookOnly(r *phoneRig, _ []int64, _ placedGrab) {
	r.exec("UPDATE library_folders SET look_only = 1")
}

// Calls while the replacement downloads change nothing about that download.
func TestFailingAGrabAgainWhileItsReplacementDownloads(t *testing.T) {
	r := newPhoneRig(t)
	title, items := r.show("Lab Show", "1", true, 1, func(int) string { return "" })
	slot := r.slotOf(items[0])
	g := r.placed(title, "Lab.Show.S01E01.1080p.WEB-GRP", "auto", []int64{slot})
	fail := func() {
		t.Helper()
		if code, b := r.call("sonarr", "POST", "history/failed/"+itoa(g.event), "{}"); code != 200 {
			t.Fatalf("%d %s", code, b)
		}
	}
	fail()
	next := r.release(nil, "Lab.Show.S01E01.1080p.WEB-NEXT", "chosen", true, []int64{slot}, "", "")
	down := r.exec(`INSERT INTO downloads (created_at, created_by, updated_at, updated_by, downloader_id, release_id, slot_ids, external_id, progress, state, started_by)
		SELECT created_at, '{}', updated_at, '{}', downloader_id, ?, slot_ids, 'next', 0.5, 'downloading', '{}' FROM downloads`, next)
	r.exec("UPDATE slots SET state = 'downloading', active_download_id = ?, chosen_release_id = ? WHERE id = ?", down, next, slot)
	r.exec("UPDATE jobs SET state = 'done'")
	fail()
	fail()
	var state string
	var active int64
	if err := r.st.Read().QueryRow("SELECT state, active_download_id FROM slots WHERE id = ?", slot).Scan(&state, &active); err != nil {
		t.Fatal(err)
	}
	if state != "downloading" || active != down || r.releaseState(next) != "chosen" || r.releaseState(g.release) != "turned_down" {
		t.Errorf("slot %s of download %d, next release %s", state, active, r.releaseState(next))
	}
	if got := r.searched(); !slices.Equal(got, []int64{slot, slot}) { // the first one, and one for both later calls
		t.Errorf("searched %v", got)
	}
}

// A movie in two Versions: only the Version the grab was for is searched, by
// its own id too, and asking twice queues one search.
func TestFailingAMovieGrabLeavesTheOtherVersion(t *testing.T) {
	for _, named := range []bool{false, true} {
		r := newPhoneRig(t)
		title := r.movie("Lab Movie", "123", 1)
		slot := r.ids("SELECT id FROM slots")[0]
		ver := r.exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main)
			SELECT created_at, '{}', updated_at, '{}', title_id, '4K', pick_rules_id, library_folder_id, '4K', 0 FROM versions`)
		r.exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state) SELECT created_at, '{}', updated_at, '{}', item_id, ?, 'wanted' FROM slots`, ver)
		g := r.placed(title, "Lab.Movie.2001.1080p.WEB-GRP", "auto", []int64{slot})
		body := "{}"
		if named {
			body = fmt.Sprintf(`{"movieFileId":%d}`, g.files[0])
		}
		for range 2 {
			if code, b := r.call("radarr", "POST", "history/failed/"+itoa(g.event), body); code != 200 {
				t.Fatalf("%d %s", code, b)
			}
		}
		if got := r.marked(); !slices.Equal(got, g.files) {
			t.Errorf("marked %v, want %v", got, g.files)
		}
		if got := r.searched(); !slices.Equal(got, []int64{slot}) {
			t.Errorf("searched %v, want %d", got, slot)
		}
	}
}
