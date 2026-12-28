package mediaservers

import (
	"database/sql"
	"maps"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A title that changed folder is told in both places, so it does not stay
// twice in a media server until that server's own scan.
func TestBothPlacesAreToldWhenATitleChangesFolder(t *testing.T) {
	for _, c := range []struct{ kind, event string }{
		{"movie", domain.EventTitleMoved}, {"show", domain.EventTitleMoved}, {"artist", domain.EventTitleMoved},
		{"movie", domain.EventRenamed},
	} {
		t.Run(c.kind+" "+c.event, func(t *testing.T) {
			w := newWorld(t)
			setKind(t, w, c.kind)
			l := &Linker{Store: w.s, Vault: w.v, Delay: 1 << 40}
			old := filepath.Join(t.TempDir(), "Arrival")
			l.Queue(t.Context(), old, Modified) // a change just before no longer counts
			l.see(t.Context(), domain.Event{Kind: c.event, TitleID: &w.title, Data: map[string]any{"old_folder": old}})
			if want := map[string]string{old: Deleted, w.folder(): Modified}; !maps.Equal(l.pending, want) {
				t.Fatalf("told %v, want %v", l.pending, want)
			}
			if l.kinds[old] != c.kind || l.kinds[w.folder()] != c.kind {
				t.Fatalf("kinds %v", l.kinds)
			}
		})
	}
}

// A flat Library folder is still there, with other movies in it: what was
// gathered for one of those stays.
func TestLeavingAFlatFolderKeepsWhatWasGatheredForIt(t *testing.T) {
	w := newWorld(t)
	flat := filepath.Join(t.TempDir(), "flat")
	if err := w.s.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, path, kind, label, flat)
			VALUES ('t', '{}', 't', '{}', ?, 'movie', 'Flat', 1)`, flat)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	l := &Linker{Store: w.s, Vault: w.v, Delay: 1 << 40}
	l.Queue(t.Context(), flat, Created)
	l.see(t.Context(), domain.Event{Kind: domain.EventTitleMoved, TitleID: &w.title, Data: map[string]any{"old_folder": flat}})
	if want := map[string]string{flat: Modified, w.folder(): Modified}; !maps.Equal(l.pending, want) {
		t.Fatalf("told %v, want %v", l.pending, want)
	}
}

func setKind(t *testing.T, w *world, kind string) {
	t.Helper()
	if err := w.s.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET kind = ? WHERE id = ?", kind, w.title)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
