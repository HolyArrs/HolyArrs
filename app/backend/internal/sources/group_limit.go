package sources

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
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
		// Read again each time: sent by hand, or the group or Source turned off meanwhile.
		var sourceID int64
		var wanted bool
		var src domain.Source
		if s.Store.Read().QueryRowContext(ctx, `SELECT g.source_id, g.sent_at IS NULL AND f.auto_download
			FROM group_releases g JOIN followed_groups f ON f.id = g.group_id WHERE g.id = ?`, id).Scan(&sourceID, &wanted) != nil || !wanted ||
			database.Get(ctx, s.Store.Read(), "sources", sourceID, &src) != nil || src.State == "disabled" {
			continue
		}
		if over, _ := s.overGrabLimit(ctx, src, time.Now().UTC(), 0); over {
			s.groups.waiting = append(s.groups.waiting, id)
			continue
		}
		if _, err := s.SendGroupRelease(ctx, id, 0); err != nil {
			log.Printf("sources: warning: could not send followed group release %d: %v", id, err)
		}
	}
}
