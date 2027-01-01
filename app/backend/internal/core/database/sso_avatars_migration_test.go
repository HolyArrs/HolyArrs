package database

import (
	"context"
	"database/sql"
	"testing"
)

// 0339 tells pictures from single sign-on apart. The ones that are there were
// all uploaded, so single sign-on leaves them alone.
func TestSSOAvatarsMigration(t *testing.T) {
	dir := t.TempDir()
	old, err := Open(dir, Options{MainMigrations: upTo(t, 338)})
	if err != nil {
		t.Fatal(err)
	}
	err = old.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users(id, created_at, created_by, updated_at, updated_by, name, role, password_hash) VALUES
			(1, 't', '{}', 't', '{}', 'maria', 'member', 'HASH')`)
		if err == nil {
			_, err = tx.Exec(`INSERT INTO user_avatars (user_id, jpeg, etag, updated_at) VALUES (1, x'01', 'tag', 't')`)
		}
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
	var etag string
	var fromSSO, cleared int
	if err := s.Read().QueryRow("SELECT etag, from_sso, avatar_cleared FROM user_avatars JOIN users ON users.id = user_id").Scan(&etag, &fromSSO, &cleared); err != nil || etag != "tag" || fromSSO != 0 || cleared != 0 {
		t.Errorf("%q, from single sign-on %d, taken out %d: %v", etag, fromSSO, cleared, err)
	}
}
