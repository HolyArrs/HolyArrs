package downloads

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// The faster rule for dead or crawling torrents, off by default: a torrent
// stuck on metadata for some minutes, or slower than some KB/s over some
// hours, fails and its Slots are searched again, before the stall rule would
// act.

// Setting keys of the dead or crawling torrent rule (group links). 0 is off.
const (
	SettingDeadMetadata = "dead_metadata_minutes"
	SettingCrawlKBps    = "crawl_kbps"
	SettingCrawlHours   = "crawl_hours"
)

const metadataTimeout = "stuck on metadata for "

// crawlMark is where a torrent stood when its speed window started.
type crawlMark struct {
	since time.Time
	done  int64
}

func (st settings) deadOn() bool  { return st.deadMetadata > 0 || st.crawlOn() }
func (st settings) crawlOn() bool { return st.crawlKBps > 0 && st.crawlHours > 0 }

// deadRule fails every torrent the rule catches. The torrents are read from
// their Downloader by hash, never from a background list.
func (m *Manager) deadRule(ctx context.Context) {
	st := m.settings(ctx)
	if !st.deadOn() {
		m.keepCrawlMarks(nil)
		return
	}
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
			j, ok := jobs[strings.ToLower(d.ExternalID)]
			if !ok {
				continue
			}
			if keptByTag(j) {
				continue
			}
			live[d.ID] = true
			if d.StateReason != nil && *d.StateReason == StuckReason {
				// The whole Downloader stopped: its connection, not this torrent.
				continue
			}
			if reason := m.deadReason(st, d, j); reason != "" {
				m.failDead(ctx, dr, d, reason, st)
			}
		}
	}
	m.keepCrawlMarks(live)
}

// deadReason says why the rule fails d, or "" when it does not.
func (m *Manager) deadReason(st settings, d domain.Download, j Job) string {
	now := m.now()
	if stuckOnMetadata(j) {
		m.dropCrawlMark(d.ID)
		// From the last start or resume, as the stall timer: paused time never counts.
		since := lastMoved(d)
		if st.deadMetadata > 0 && now.Sub(since) >= st.deadMetadata {
			return metadataTimeout + hours(now.Sub(since))
		}
		return ""
	}
	if !st.crawlOn() || j.State != StateDownloading || j.Progress >= 1 || j.Size <= 0 {
		// Waiting or paused time never counts.
		m.dropCrawlMark(d.ID)
		return ""
	}
	done := int64(j.Progress * float64(j.Size))
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.crawl == nil {
		m.crawl = map[int64]crawlMark{}
	}
	mk, ok := m.crawl[d.ID]
	if !ok || done < mk.done {
		m.crawl[d.ID] = crawlMark{now, done}
		return ""
	}
	took := now.Sub(mk.since)
	if took < st.crawlHours {
		return ""
	}
	if float64(done-mk.done)/took.Seconds() < st.crawlKBps*1024 {
		delete(m.crawl, d.ID)
		return fmt.Sprintf("slower than %s KB/s for %s", trimFloat(st.crawlKBps), hours(took))
	}
	m.crawl[d.ID] = crawlMark{now, done}
	return ""
}

// stuckOnMetadata reports a torrent that does not know its files yet.
func stuckOnMetadata(j Job) bool {
	switch j.Detail {
	case "metaDL", "forcedMetaDL", "metadata":
		return true
	}
	return j.State == StateDownloading && j.Size <= 0 && j.Progress == 0 && len(j.Files) == 0
}

// pauseSupersededMagnet keeps a retained magnet from waking up later and
// downloading a second copy. Only the Slot's previous Download can qualify,
// and only after its replacement is safely recorded.
func (m *Manager) pauseSupersededMagnet(ctx context.Context, dr domain.Downloader, previous *int64, next domain.Download) {
	if previous == nil || *previous == next.ID {
		return
	}
	if dr.Adapter != "qbittorrent" || readOnlyFor(dr) || dr.Removed || dr.State == "disabled" || next.Category == "" || next.ExternalID == "" ||
		next.ReleaseID == nil || len(next.SlotIDs) != 1 || next.PackFiles != nil {
		return
	}
	if st := m.settings(ctx); st.removeFailed || !st.removeStalled || st.deadMetadata <= 0 {
		return
	}
	db := m.Store.Read()
	var old domain.Download
	if database.Get(ctx, db, "downloads", *previous, &old) != nil || old.State != "failed" ||
		old.StateReason == nil || !strings.HasPrefix(*old.StateReason, metadataTimeout) ||
		old.DownloaderID != dr.ID || old.Category != next.Category || old.ExternalID == "" || strings.EqualFold(old.ExternalID, next.ExternalID) ||
		old.ReleaseID == nil || *old.ReleaseID == *next.ReleaseID || len(old.SlotIDs) != 1 || old.SlotIDs[0] != next.SlotIDs[0] ||
		old.Progress != 0 || len(old.FilesSeen) != 0 || old.PackFiles != nil || old.CleanedAt != nil {
		return
	}
	if !mayPauseRelease(ctx, db, *old.ReleaseID) {
		return
	}
	// Metadata, a tag or a manual change in the client may have arrived
	// while the search ran. Leave the torrent alone on any uncertainty.
	attempted := false
	err := m.ControlEngine(ctx, dr, func(e Engine) error {
		c, controls := e.(Controller)
		inspector, inspects := e.(TorrentInspector)
		if !controls || !inspects {
			return nil
		}
		p, err := inspector.Properties(ctx, old.ExternalID)
		if err != nil || p.Private == nil || *p.Private || p.Downloaded != 0 || p.Uploaded != 0 || p.Size != 0 || p.DoneAt != nil {
			return err
		}
		j, err := e.Get(ctx, old.ExternalID)
		if err != nil || !strings.EqualFold(j.ID, old.ExternalID) || strings.EqualFold(j.AltID, next.ExternalID) ||
			j.Detail != "metaDL" || j.State != StateDownloading || j.Category != old.Category || len(j.Tags) != 0 ||
			j.Progress != 0 || j.Size > 0 || len(j.Files) != 0 || j.DoneAt != 0 || j.AddedAt > old.UpdatedAt.Unix() {
			return err
		}
		if l := j.Limits; l != nil && (l.Ratio != -2 || l.SeedingMinutes != -2 || l.InactiveMinutes != -2) {
			return nil
		}
		if followed, err := mediafiles.FollowedDownloads(ctx, db); err != nil || followed[old.ID] {
			return nil
		}
		attempted = true
		return c.PauseItem(ctx, old.ExternalID)
	})
	if !attempted {
		return
	}
	if err != nil {
		m.event(ctx, &old, "download_changed", "Could not pause the old magnet in "+dr.Name+": "+firstLine(err.Error()))
	} else {
		m.event(ctx, &old, "download_changed", "Paused the magnet still waiting for metadata after sending its replacement to "+dr.Name)
	}
}

// qBittorrent cannot know the private flag for certain until metadata
// arrives. Respect the Source's rules and skip known private sites as well.
func mayPauseRelease(ctx context.Context, db database.Querier, id int64) bool {
	var rel domain.Release
	var src domain.Source
	if database.Get(ctx, db, "releases", id, &rel) != nil || rel.State != "turned_down" || releaseIsPack(rel) || rel.Parsed["freeleech"] == true ||
		database.Get(ctx, db, "sources", rel.SourceID, &src) != nil || src.Limits.SeedGoal != nil || src.Limits.FreeleechOnly {
		return false
	}
	if src.Format == "site" {
		site, ok := sources.SiteByID(src.Extra["site"])
		return ok && !site.Private
	}
	return src.Format == "torznab"
}

func (m *Manager) dropCrawlMark(id int64) {
	m.mu.Lock()
	delete(m.crawl, id)
	m.mu.Unlock()
}

// keepCrawlMarks drops the marks of downloads not in live.
func (m *Manager) keepCrawlMarks(live map[int64]bool) {
	m.mu.Lock()
	for id := range m.crawl {
		if !live[id] {
			delete(m.crawl, id)
		}
	}
	m.mu.Unlock()
}
