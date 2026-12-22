package backups

import (
	"context"
	"testing"
)

// The first turn of the loop finishes what an update left to do; later turns
// do not make those backups again.
func TestRunFinishesTheUpdateBackupsOnce(t *testing.T) {
	m, _, _, _ := setup(t)
	ctx := context.Background()
	if err := m.AfterStart(ctx); err != nil {
		t.Fatal(err)
	}
	m.Version = "1.2.4"
	for range 2 {
		if err := m.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if kept(t, m, KindUpdate) != 1 || !m.Passed() {
		t.Fatalf("update backups %d, passed %v", kept(t, m, KindUpdate), m.Passed())
	}
}
