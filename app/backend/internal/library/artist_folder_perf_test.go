package library

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestFindForArtistQueryPlan(t *testing.T) {
	_, s, _, _ := musicService(t)
	ctx := context.Background()
	explain := func(q string, args ...any) string {
		t.Helper()
		rows, err := s.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+q, args...)
		if err != nil {
			t.Fatalf("EXPLAIN %s: %v", q, err)
		}
		defer rows.Close()
		var b strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			b.WriteString(detail + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}

	removedPlan := explain(removedArtistIDsSQL, labArtist, labArtist)
	if !strings.Contains(removedPlan, "SEARCH titles USING INDEX titles_kind") {
		t.Fatalf("removedArtistIDsSQL plan unexpected:\n%s", removedPlan)
	}
	namesPlan := explain(folderVersionNamesSQL, 1)
	if strings.Contains(namesPlan, "titles") {
		t.Fatalf("folderVersionNamesSQL should not join titles:\n%s", namesPlan)
	}
	ownersPlan := explain(folderVersionOwnersSQL, 1)
	if strings.Contains(ownersPlan, "titles") {
		t.Fatalf("folderVersionOwnersSQL should not join titles:\n%s", ownersPlan)
	}
}

func TestFindForArtistOwnershipEdgeCases(t *testing.T) {
	_, s, _, lf := musicService(t)
	ctx := context.Background()
	const ts = "2026-10-13T12:00:00Z"

	seedTitleVersion := func(tid int64, state, srcJSON, folder string, isMain, shared int) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := tx.Exec(`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state)
				VALUES (?, ?, '{}', ?, '{}', 'artist', ?, ?, ?, 'musicbrainz', 'import', ?)`,
				tid, ts, ts, "Artist "+fmt.Sprint(tid), "artist "+fmt.Sprint(tid), srcJSON, state); err != nil {
				return err
			}
			var rules int64
			if err := tx.QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&rules); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, shared_folder)
				VALUES (?, '{}', ?, '{}', ?, 'Main', ?, ?, ?, ?, ?)`,
				ts, ts, tid, rules, lf.ID, folder, isMain, shared)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	makeDirs(t, lf.Path, "ActiveDir", "OldOwnDir", "WasDir", "SharedWithOther", "SharedFlag", "NonMain", "Parent/Child", "Bjork")

	seedTitleVersion(101, "active", `{"musicbrainz":"`+labArtist+`"}`, "ActiveDir", 1, 0)
	seedTitleVersion(102, "removed", `{"musicbrainz":"`+labArtist+`"}`, "OldOwnDir", 1, 0)
	seedTitleVersion(103, "removed", `{"musicbrainz":"other-id","musicbrainz_was":"`+labArtist+`"}`, "WasDir", 1, 0)
	seedTitleVersion(104, "removed", `{"musicbrainz":"`+labArtist+`"}`, "SharedWithOther", 1, 0)
	seedTitleVersion(105, "active", `{"musicbrainz":"someone-else"}`, "SharedWithOther", 1, 0)
	seedTitleVersion(106, "removed", `{"musicbrainz":"`+labArtist+`"}`, "SharedFlag", 1, 1)
	seedTitleVersion(107, "removed", `{"musicbrainz":"`+labArtist+`"}`, "NonMain", 0, 0)
	seedTitleVersion(108, "active", `{"musicbrainz":"nested-owner"}`, "Parent/Child", 1, 0)

	// Target artist with no matching removed copy: similar() picks Bjork.
	lNoMatch := listForArtist(ctx, lf.Path, "Björk", "Björk", [2]string{"no-such-mbid", "no-such-mbid"}, false)
	got, err := lNoMatch.FindForArtist(ctx, s.Read(), lf.ID, &mediafiles.Title{Name: "Björk"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "Bjork" {
		t.Fatalf("similar match: got %q, want %q", got, "Bjork")
	}

	// Removed artist matched via musicbrainz / musicbrainz_was reuses its own unshared main folder.
	lMatch := ArtistFolderList{
		FolderList: FolderList{base: "TargetArtist", names: []string{"OldOwnDir", "ActiveDir", "SharedWithOther", "SharedFlag", "NonMain", "Parent"}},
		name:       "OldOwnDir",
		mbids:      [2]string{labArtist, labArtist},
		targets:    newArtistTargets("OldOwnDir", "TargetArtist"),
	}
	got, err = lMatch.FindForArtist(ctx, s.Read(), lf.ID, &mediafiles.Title{Name: "OldOwnDir"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "OldOwnDir" {
		t.Fatalf("removed own match: got %q, want %q", got, "OldOwnDir")
	}

	// Only a single similar directory matches; Parent is excluded because Parent/Child is owned.
	lParent := ArtistFolderList{
		FolderList: FolderList{base: "ParentX", names: []string{"Parent"}},
		name:       "Parent",
		mbids:      [2]string{labArtist, labArtist},
		targets:    newArtistTargets("Parent", "ParentX"),
	}
	got, err = lParent.FindForArtist(ctx, s.Read(), lf.ID, &mediafiles.Title{Name: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "ParentX" {
		t.Fatalf("nested parent should be blocked: got %q, want %q", got, "ParentX")
	}

	// Similar target parity checks.
	for _, tc := range []struct {
		name, base, dir string
		want            bool
	}{
		{"The at end", "The Beatles", "The Beatles", true},
		{"accents", "Björk", "Björk", true},
		{"Hindi vowels", "मीरा", "मीरा", false},
		{"short mark", "Mø", "Mø", false},
	} {
		l := ArtistFolderList{FolderList: FolderList{base: tc.base}, name: tc.name, targets: newArtistTargets(tc.name, tc.base)}
		other := map[string]string{
			"The Beatles": "Beatles, The",
			"Björk":       "Bjork",
			"मीरा":        "मोरी",
			"Mø":          "Mo",
		}[tc.dir]
		if got := l.similar(other); got != tc.want {
			t.Errorf("%s: similar(%q)=%v, want %v", tc.name, other, got, tc.want)
		}
	}
}

func BenchmarkFindForArtist(b *testing.B) {
	ctx := context.Background()
	st, err := database.Open(b.TempDir()+"/test.db", database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	const ts = "2026-10-13T12:00:00Z"
	var rules int64
	if err := st.Read().QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&rules); err != nil {
		b.Fatal(err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO library_folders (id, created_at, created_by, updated_at, updated_by, path, kind, label)
			VALUES (1, ?, '{}', ?, '{}', '/music', 'music', 'Music')`, ts, ts); err != nil {
			return err
		}
		for i := 1; i <= 2000; i++ {
			if _, err := tx.Exec(`INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, why_added, state)
				VALUES (?, ?, '{}', ?, '{}', 'artist', ?, ?, ?, 'musicbrainz', 'import', 'active')`,
				i, ts, ts, fmt.Sprintf("Artist %d", i), fmt.Sprintf("artist %d", i), fmt.Sprintf(`{"musicbrainz":"id-%d"}`, i)); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, shared_folder)
				VALUES (?, '{}', ?, '{}', ?, 'Main', ?, 1, ?, 1, 0)`,
				ts, ts, i, rules, fmt.Sprintf("Artist %d", i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	oldSQL := `SELECT v.folder_name, t.kind = 'artist' AND t.state = 'removed' AND v.is_main = 1 AND v.shared_folder = 0
		AND (COALESCE(json_extract(t.source_ids, '$.musicbrainz'), '') IN (?2, ?3) OR ` + wasHas("?2") + ` OR ` + wasHas("?3") + `)
		FROM versions v JOIN titles t ON t.id = v.title_id WHERE v.library_folder_id = ?1`
	l := ArtistFolderList{
		FolderList: FolderList{base: "No Match"},
		name:       "No Match",
		mbids:      [2]string{"no-such-mbid", "no-such-mbid"},
		targets:    newArtistTargets("No Match", "No Match"),
	}
	title := &mediafiles.Title{Name: "No Match"}
	b.Run("old_join_2000_versions", func(b *testing.B) {
		for range b.N {
			rows, err := st.Read().QueryContext(ctx, oldSQL, 1, l.mbids[0], l.mbids[1])
			if err != nil {
				b.Fatal(err)
			}
			for rows.Next() {
				var name string
				var own bool
				if err := rows.Scan(&name, &own); err != nil {
					b.Fatal(err)
				}
			}
			_ = rows.Close()
		}
	})
	b.Run("new_indexed_2000_versions", func(b *testing.B) {
		for range b.N {
			if _, err := l.FindForArtist(ctx, st.Read(), 1, title); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkArtistSimilar(b *testing.B) {
	dirs := make([]string, 2000)
	for i := range dirs {
		dirs[i] = fmt.Sprintf("Some Artist Name %d (Deluxe)", i)
	}
	l := ArtistFolderList{
		FolderList: FolderList{base: "The Beatles", names: dirs},
		name:       "The Beatles",
		targets:    newArtistTargets("The Beatles", "The Beatles"),
	}
	b.ResetTimer()
	for range b.N {
		for _, d := range dirs {
			_ = l.similar(d)
		}
	}
}
