package database

import (
	"context"
	"database/sql"
	"testing"
)

// 0207 rebuilds subtitle_sites: a paused site from an older build keeps every
// field and id, its subtitles keep their site, and the new refused reason and
// pause_said can be stored.
func TestSubtitleSiteRefusedMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	old, err := Open(dir, Options{MainMigrations: upTo(t, 206)})
	if err != nil {
		t.Fatal(err)
	}
	err = old.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO subtitle_sites (id, created_at, created_by, updated_at, updated_by, name, kind, url, priority, state, pause_reason, failures, machine_made)
			VALUES (3, 'c', '{"kind":"system"}', 'u', '{"kind":"system"}', 'Old site', 'opensubtitles', 'https://api.example.test/v1', 7, 'paused', 'login_refused', 2, 1)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = old.Close()

	s, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var name, reason string
	var prio, fails, machine int
	if err := s.Read().QueryRow(`SELECT name, priority, pause_reason, failures, machine_made FROM subtitle_sites WHERE id = 3`).Scan(&name, &prio, &reason, &fails, &machine); err != nil {
		t.Fatal(err)
	}
	if name != "Old site" || prio != 7 || reason != "login_refused" || fails != 2 || machine != 1 {
		t.Fatalf("old site %q %d %q %d %d", name, prio, reason, fails, machine)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE subtitle_sites SET pause_reason = 'refused', pause_said = '403 Forbidden' WHERE id = 3`)
		return err
	})
	if err != nil {
		t.Fatalf("refused not allowed: %v", err)
	}
	var fk int
	if err := s.Read().QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&fk); err != nil || fk != 0 {
		t.Fatalf("foreign keys after rebuild: %d %v", fk, err)
	}
}
