package downloads

import (
	"context"
	"os"
	"testing"
)

// TestClearFinishedReusesFetchedUsenetJob ensures ClearFinished does not call
// e.Get a second time when engineToRemoveWithJob already fetched the job for
// link checking.
func TestClearFinishedReusesFetchedUsenetJob(t *testing.T) {
	t.Parallel()
	w, m, id, c, libFile := linkedUsenet(t, false, false)
	// Remove the symlink so clearing proceeds after the link check runs.
	if err := os.Remove(libFile); err != nil {
		t.Fatal(err)
	}
	m.ClearFinished(context.Background(), id)
	if c.asked != 1 {
		t.Fatalf("expected 1 e.Get call (reused from link check), got %d", c.asked)
	}
	var got int
	if err := w.s.ReadEvents().QueryRow(`SELECT count(*) FROM events WHERE download_id = ? AND kind = 'download_removed'`, id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("expected 1 download_removed event, got %d", got)
	}
}

// TestLinksPlacedCacheInvalidation ensures linksPlaced caches its result while
// Store.HomeTag is unchanged and immediately reflects INSERT, UPDATE, and
// DELETE on imports.
func TestLinksPlacedCacheInvalidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, m, _, _, _, _ := linkedOnDisk(t)
	w.exec(t, `DELETE FROM imports`)

	if m.linksPlaced(ctx) {
		t.Fatalf("expected false with empty imports table")
	}
	// Second read hits cache.
	if m.linksPlaced(ctx) {
		t.Fatalf("expected cached false")
	}

	// INSERT a linked import: HomeTag moves, cache invalidates immediately.
	w.exec(t, `INSERT INTO imports (state, plan, result, from_path, kind, mode, created_at, created_by, updated_at, updated_by)
		VALUES ('done', '[]', '[{"outcome":"placed","linked":true}]', '/dl', 'movie', 'auto', '2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys')`)
	if !m.linksPlaced(ctx) {
		t.Fatalf("expected true after inserting linked import")
	}

	// UPDATE to non-linked: cache invalidates immediately.
	w.exec(t, `UPDATE imports SET result = '[{"outcome":"placed","linked":false}]'`)
	if m.linksPlaced(ctx) {
		t.Fatalf("expected false after updating import result to linked:false")
	}

	// UPDATE back to linked, then DELETE: both must invalidate immediately.
	w.exec(t, `UPDATE imports SET result = '[{"outcome":"placed","linked":true}]'`)
	if !m.linksPlaced(ctx) {
		t.Fatalf("expected true after updating import result to linked:true")
	}
	w.exec(t, `DELETE FROM imports`)
	if m.linksPlaced(ctx) {
		t.Fatalf("expected false after deleting imports")
	}
}
