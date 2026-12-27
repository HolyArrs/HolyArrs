package sources

import (
	"context"
	"log"
	"slices"
	"sync"
)

// groupQueue holds the followed group Releases waiting for room.
type groupQueue struct {
	mu      sync.Mutex
	waiting []int64
}

// sendGroupAuto sends a followed group's new Releases, and the ones an earlier
// run could not send because their Source had given its picks. The list of
// waiting ones lives only while HolyArrs runs; the group's page still has them.
func (s *Searcher) sendGroupAuto(ctx context.Context, fresh []int64) {
	s.groups.mu.Lock()
	defer s.groups.mu.Unlock()
	ids := append(s.groups.waiting, fresh...)
	s.groups.waiting = nil
	for _, id := range slices.Compact(ids) {
		var sent bool
		if s.Store.Read().QueryRowContext(ctx, "SELECT sent_at IS NOT NULL FROM group_releases WHERE id = ?", id).Scan(&sent) != nil || sent {
			continue
		}
		if _, err := s.SendGroupRelease(ctx, id, 0); err != nil {
			if sourceFull(err) != nil {
				s.groups.waiting = append(s.groups.waiting, id)
			}
			log.Printf("sources: warning: could not send followed group release %d: %v", id, err)
		}
	}
}
