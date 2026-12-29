package downloads

import "testing"

func TestLockPieceOrderCleansUpAfterUnlock(t *testing.T) {
	unlock := lockPieceOrder("deadbeef")
	pieceOrderMu.Lock()
	during := len(pieceOrderLocks)
	pieceOrderMu.Unlock()
	if during != 1 {
		unlock()
		t.Fatalf("expected 1 lock entry while held, got %d", during)
	}
	unlock()
	pieceOrderMu.Lock()
	after := len(pieceOrderLocks)
	pieceOrderMu.Unlock()
	if after != 0 {
		t.Fatalf("expected 0 lock entries after unlock, got %d", after)
	}
}
