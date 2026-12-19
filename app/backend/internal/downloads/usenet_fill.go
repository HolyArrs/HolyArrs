package downloads

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Filling a short Usenet queue from slow torrents, off by default. When the
// Usenet Downloader holds fewer items than the owner set, torrents that have
// barely moved for a while fail and their Slots are searched again, so the
// owner's Pick rules can choose a Usenet Release.

// Setting keys of the Usenet queue fill (group links). 0 in Below is off.
const (
	SettingFillBelow   = "usenet_fill_below"
	SettingFillKBps    = "usenet_fill_kbps"
	SettingFillMinutes = "usenet_fill_minutes"
	SettingFillPercent = "usenet_fill_max_percent"
	SettingFillPerHour = "usenet_fill_per_hour"
)

func (st settings) fillOn() bool {
	return st.fillBelow > 0 && st.fillMinutes > 0 && st.fillPerHour > 0
}

// usenetQueueLength counts the unfinished items of every Usenet Downloader
// that can be read. ok is false when none answered, so a dead Downloader never
// looks like an empty queue.
func (m *Manager) usenetQueueLength(ctx context.Context) (n int, ok bool) {
	list, err := database.Select[domain.Downloader](ctx, m.Store.Read(), "downloaders", "protocol = 'usenet' AND removed = 0 AND state != 'disabled' ORDER BY id")
	if err != nil {
		return 0, false
	}
	for _, dr := range list {
		e, err := m.engine(ctx, dr)
		if err != nil {
			continue
		}
		q, can := e.(QueueReader)
		if !can {
			continue
		}
		page, err := q.Queue(ctx)
		if err != nil {
			continue
		}
		ok = true
		for _, j := range page.Jobs {
			if j.State != StateFinished && j.State != StateFailed {
				n++
			}
		}
	}
	return n, ok
}

// fillUsenet fails the slowest-moving torrents, at most as many as the queue
// is short and the hourly limit allows.
func (m *Manager) fillUsenet(ctx context.Context) {
	st := m.settings(ctx)
	if !st.fillOn() {
		m.keepFillMarks(nil)
		return
	}
	have, ok := m.usenetQueueLength(ctx)
	if !ok || have >= st.fillBelow {
		m.keepFillMarks(nil)
		return
	}
	room := min(st.fillBelow-have, m.fillRoom(st.fillPerHour))
	list, err := deadCandidates(ctx, m.Store.Read())
	if err != nil {
		return
	}
	live := map[int64]bool{}
	for did, dls := range byDownloader(list) {
		if ctx.Err() != nil {
			return
		}
		var dr domain.Downloader
		if database.Get(ctx, m.Store.Read(), "downloaders", did, &dr) != nil {
			continue
		}
		e, err := m.engine(ctx, dr)
		if err != nil {
			continue
		}
		jobs, err := readByHash(ctx, e, dr, dls)
		if err != nil {
			continue
		}
		for _, d := range dls {
			j, found := jobs[strings.ToLower(d.ExternalID)]
			if !found || keptByTag(j) || (d.StateReason != nil && *d.StateReason == StuckReason) {
				continue
			}
			live[d.ID] = true
			if room <= 0 {
				continue
			}
			if reason := m.fillReason(st, d, j); reason != "" {
				m.failDead(ctx, dr, d, reason, st)
				m.fillMoved()
				room--
			}
		}
	}
	m.keepFillMarks(live)
}

// fillReason says why a torrent is moved to make room for Usenet, or "".
func (m *Manager) fillReason(st settings, d domain.Download, j Job) string {
	now := m.now()
	if j.State != StateDownloading || j.Progress >= 1 || j.Progress*100 > st.fillPercent {
		m.dropFillMark(d.ID)
		return ""
	}
	done := int64(j.Progress * float64(max(j.Size, 0)))
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fill == nil {
		m.fill = map[int64]crawlMark{}
	}
	mk, seen := m.fill[d.ID]
	if !seen || done < mk.done {
		m.fill[d.ID] = crawlMark{since: now, done: done}
		return ""
	}
	took := now.Sub(mk.since)
	if took < st.fillMinutes {
		return ""
	}
	if float64(done-mk.done)/took.Seconds() < st.fillKBps*1024 {
		delete(m.fill, d.ID)
		return fmt.Sprintf("slower than %s KB/s for %d minutes while the Usenet queue was short", trimFloat(st.fillKBps), int(took.Minutes()))
	}
	m.fill[d.ID] = crawlMark{since: now, done: done}
	return ""
}

// fillRoom is how many more torrents may move in the current hour.
func (m *Manager) fillRoom(perHour int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	cut := m.now().Add(-time.Hour)
	kept := m.fillMoves[:0]
	for _, at := range m.fillMoves {
		if at.After(cut) {
			kept = append(kept, at)
		}
	}
	m.fillMoves = kept
	return max(perHour-len(kept), 0)
}

func (m *Manager) fillMoved() {
	m.mu.Lock()
	m.fillMoves = append(m.fillMoves, m.now())
	m.mu.Unlock()
}

func (m *Manager) dropFillMark(id int64) {
	m.mu.Lock()
	delete(m.fill, id)
	m.mu.Unlock()
}

// keepFillMarks drops the marks of downloads not in live.
func (m *Manager) keepFillMarks(live map[int64]bool) {
	m.mu.Lock()
	for id := range m.fill {
		if !live[id] {
			delete(m.fill, id)
		}
	}
	m.mu.Unlock()
}
