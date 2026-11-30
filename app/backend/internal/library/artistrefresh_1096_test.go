package library

import (
	"context"
	"database/sql"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// TestRefreshArtistNotFoundIsNotFetched (#1096): a lookup that comes back
// "not found" fetched nothing, so an artist never fetched stays that way
// and is planned again by the next scheduled run.
func TestRefreshArtistNotFoundIsNotFetched(t *testing.T) {
	svc, s, fm, _ := musicService(t)
	ctx := context.Background()
	id := addLabArtist(t, svc, AlbumsAll)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET refreshed_at = NULL WHERE id = ?", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	fm.mu.Lock()
	fm.artists = nil
	fm.mu.Unlock()
	res, err := svc.RefreshArtist(ctx, id, domain.System, nil)
	if err != nil || !res.Dropped {
		t.Fatalf("refresh: %v dropped %v", err, res.Dropped)
	}
	var ti struct{ DroppedAt, RefreshedAt *string }
	if err := s.Read().QueryRow("SELECT dropped_at, refreshed_at FROM titles WHERE id = ?", id).Scan(&ti.DroppedAt, &ti.RefreshedAt); err != nil {
		t.Fatal(err)
	}
	if ti.DroppedAt == nil {
		t.Fatal("artist not flagged as dropped")
	}
	if ti.RefreshedAt != nil {
		t.Fatalf("refreshed_at set to %s after a failed lookup", *ti.RefreshedAt)
	}
}
