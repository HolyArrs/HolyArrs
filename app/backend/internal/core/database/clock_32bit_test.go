//go:build linux && (arm || 386)

package database

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestSQLiteHasTheTime covers #3086: SQLite must know the time on 32-bit Linux,
// also where the kernel refuses the 64-bit clock with "invalid argument".
func TestSQLiteHasTheTime(t *testing.T) {
	db, err := sql.Open("sqlite", FileURI(filepath.Join(t.TempDir(), "clock.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var unix sql.NullInt64
	var stamp sql.NullString
	err = db.QueryRow(`SELECT CAST(strftime('%s','now') AS INTEGER), CURRENT_TIMESTAMP`).Scan(&unix, &stamp)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Now().Unix() - unix.Int64; !unix.Valid || d < -5 || d > 5 {
		t.Fatalf("strftime now = %v, want about %d", unix, time.Now().Unix())
	}
	if _, err := time.Parse("2006-01-02 15:04:05", stamp.String); err != nil {
		t.Fatalf("CURRENT_TIMESTAMP = %v: %v", stamp, err)
	}
}

// TestFirstStartOn32Bit runs every migration, the step that failed on the NAS.
func TestFirstStartOn32Bit(t *testing.T) {
	s, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}
