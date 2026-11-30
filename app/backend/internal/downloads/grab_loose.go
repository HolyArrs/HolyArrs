package downloads

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A loose send is a Release that belongs to no Library title: a game the
// Games module found. It goes to a Downloader with the same link checks as a
// grab, but no Download row, Slot or attempt record is written: the caller
// keeps its own record and follows the job with LooseJob.

// ErrLooseProtocol is a loose send of a Release that is neither torrent nor
// usenet.
var ErrLooseProtocol = errors.New("only torrent and usenet Releases can be sent for games")

// SendLoose sends rel to the first Downloader for its protocol that takes it,
// in priority order (paused and resting ones left out), under category. skip
// holds ids the caller already follows, so a usenet lookup by name never
// takes one of them. It answers the Downloader used and the id that
// Downloader knows the job by.
func (m *Manager) SendLoose(ctx context.Context, rel domain.Release, category string, skip map[string]bool) (domain.Downloader, string, error) {
	if rel.Protocol != "torrent" && rel.Protocol != "usenet" {
		return domain.Downloader{}, "", ErrLooseProtocol
	}
	all, err := m.Downloaders(ctx)
	if err != nil {
		return domain.Downloader{}, "", err
	}
	all = slices.DeleteFunc(all, func(d domain.Downloader) bool { return d.Protocol != rel.Protocol || PluginAdapter(d.Adapter) })
	if len(all) == 0 {
		return domain.Downloader{}, "", &NoDownloaderError{Protocol: rel.Protocol}
	}
	dls, skipped := m.order(all, m.now())
	if len(dls) == 0 {
		return domain.Downloader{}, "", fmt.Errorf("no %s Downloader can take it now: %s", rel.Protocol, strings.Join(skipped, "; "))
	}
	hash := ""
	if rel.InfoHash != nil && releasename.ValidInfoHash(strings.ToLower(*rel.InfoHash)) {
		hash = strings.ToLower(*rel.InfoHash)
	}
	var fails []error
	for _, d := range dls {
		if category != "" {
			d.Category = category
		}
		ext, err := m.sendLoose(ctx, d, rel, hash, skip)
		if err == nil {
			m.Kick(d.ID)
			return d, ext, nil
		}
		fails = append(fails, err)
		var rr releaseRefused
		if errors.As(err, &rr) {
			break // the Release itself is refused; another Downloader would refuse it too
		}
	}
	return domain.Downloader{}, "", grabFailed(fails)
}

// sendLoose is send without the Slot: it fetches the Release file where the
// Downloader needs it, through the Source's proxy and network rules, and adds
// it.
func (m *Manager) sendLoose(ctx context.Context, d domain.Downloader, rel domain.Release, hash string, own map[string]bool) (string, error) {
	e, err := m.engine(ctx, d)
	if err != nil {
		return "", fmt.Errorf("%s: %w", d.Name, err)
	}
	// Every id HolyArrs's own Downloads hold is left alone, as are the caller's.
	skip, err := sendSkip(ctx, m.Store.Read(), d.ID, 0, 0, false)
	if err != nil {
		return "", err
	}
	for k := range own {
		skip[k] = true
	}
	if hash != "" {
		if skip[hash] {
			return "", errors.New("the torrent belongs to another download")
		}
		if j, err := e.Get(ctx, hash); err == nil && j.ID != "" {
			if skip[j.ID] || hiddenItem(d, j) {
				return "", errors.New("the torrent is already in " + d.Name + " for something else")
			}
			return j.ID, nil
		}
	}
	link := rel.LinkRef
	if m.Link != nil {
		if link, err = m.Link(ctx, rel); err != nil {
			return "", err
		}
	}
	var src domain.Source
	if err := database.Get(ctx, m.Store.Read(), "sources", rel.SourceID, &src); err != nil {
		return "", errors.New("the Release's Source could not be read")
	}
	allowLocal := src.AllowLocal
	var hdr http.Header
	if m.SourceHeader != nil {
		h, err := m.SourceHeader(ctx, src)
		if err != nil {
			return "", err
		}
		hdr = sourceHeaderFor(src.URL, link, h)
	}
	if d.Adapter == "transmission" || d.Adapter == "deluge" || d.Adapter == "rtorrent" || d.Adapter == "aria2" || d.Adapter == "nzbget" {
		if !strings.HasPrefix(link, "magnet:") && src.ProxyURL != "" {
			return "", errors.New("this Downloader cannot yet fetch Release files through a Source proxy")
		}
	}
	if link, err = grabLinkAllowed(d.Adapter, link, allowLocal); err != nil {
		return "", releaseRefused{err.Error()}
	}
	// As in send: qBittorrent and SABnzbd get the file, not a link they would
	// fetch from inside the home network, unless the Source may reach it.
	var file []byte
	noHash := d.Adapter == "qbittorrent" && hash == "" && linkHash(link) == ""
	if (d.Adapter == "qbittorrent" || d.Adapter == "sabnzbd") && (!allowLocal || noHash || hdr != nil) && !strings.HasPrefix(link, "magnet:") {
		var rt http.RoundTripper
		if src.ProxyURL != "" {
			if m.SourceTransport == nil {
				return "", errors.New("this Downloader cannot yet fetch Release files through a Source proxy")
			}
			if rt, err = m.SourceTransport(ctx, src); err != nil {
				return "", err
			}
		}
		limit := addFetchMax
		if d.Adapter == "sabnzbd" {
			limit = sabMaxNZB
		}
		var magnet string
		if file, magnet, err = fetchGrabLinkHeader(ctx, link, limit, rt, sourceLocalHost(src.URL, allowLocal), hdr); err == nil && magnet != "" {
			link, _, err = safeMagnet(magnet, allowLocal)
		}
		if err != nil {
			return "", err
		}
	}
	torrentAdapter := d.Adapter == "transmission" || d.Adapter == "deluge" || d.Adapter == "rtorrent" || d.Adapter == "aria2" || d.Adapter == "qbittorrent" && src.ProxyURL == ""
	if torrentAdapter && file == nil && !strings.HasPrefix(link, "magnet:") {
		link, file = prefetchTorrentHeader(ctx, link, allowLocal, sourceLocalHost(src.URL, allowLocal), hdr)
		if hdr != nil && file == nil && !strings.HasPrefix(link, "magnet:") {
			return "", errors.New("the Release file could not be read from its Source")
		}
		if hash == "" {
			hash = linkHash(link)
		}
	}
	if d.Adapter == "qbittorrent" && file != nil {
		file = bytes.TrimRight(file, " \t\r\n")
		if !allowLocal {
			if file, err = safeTorrent(file); err != nil {
				return "", errors.New("the Release file is not a torrent")
			}
		}
		h, err := torrentFileHash(file)
		if err != nil {
			return "", errors.New("the Release file is not a torrent")
		}
		if hash != "" && !strings.EqualFold(hash, h) {
			return "", releaseRefused{"the torrent file does not match its info hash"}
		}
		if hash == "" {
			if j, err := e.Get(ctx, h); err == nil && j.ID != "" {
				if skip[j.ID] || hiddenItem(d, j) {
					return "", errors.New("the torrent is already in " + d.Name + " for something else")
				}
				return j.ID, nil
			}
		}
		hash = h
	}
	if d.Adapter == "qbittorrent" && hash == "" {
		if hash = linkHash(link); hash == "" {
			return "", releaseRefused{"the Release has no info hash, so " + d.Name + "'s download of it could not be followed"}
		}
	}
	// qBittorrent makes a missing category as it adds; SABnzbd would file the
	// job under its default one, so the games category is made there first
	// when HolyArrs may change that Downloader.
	if d.Adapter == "sabnzbd" && d.Category != "" && d.Writable {
		raw := rawEngine(e)
		has, ok := raw.(interface {
			HasCategory(ctx context.Context, name string) (bool, error)
		})
		if mk, can := raw.(categoryMaker); ok && can {
			if there, err := has.HasCategory(ctx, d.Category); err == nil && !there {
				if err := mk.MakeCategory(ctx, d.Category); err != nil {
					log.Printf("downloads: could not make the category %q in %s: %v", d.Category, d.Name, err)
				}
			}
		}
	}
	done, err := m.space(ctx, d.URL)
	if err != nil {
		return "", err
	}
	ext, err := e.Add(ctx, AddRequest{URL: link, File: file, Name: rel.Name, Category: d.Category, SavePath: m.SavePath, InfoHash: hash, Skip: skip,
		AllowLocal: allowLocal, SourceURL: src.URL, OperationKey: fmt.Sprintf("game:%d:%s", d.ID, rel.Name)})
	done()
	if err != nil {
		log.Printf("downloads: warning: sending game %q to %s did not go through: %s", rel.Name, d.Name, sendReply(err))
		if unreachable(err) {
			m.downloaderFailed(ctx, d, err)
		}
		return "", fmt.Errorf("sending to %s: %w", d.Name, err)
	}
	if ext == "" {
		return "", fmt.Errorf("%s gave no id for the Release", d.Name)
	}
	m.downloaderOK(ctx, d)
	return ext, nil
}

// LooseJob reads one job a loose send added, by the id the Downloader gave.
// ErrNotFound means the Downloader no longer has it.
func (m *Manager) LooseJob(ctx context.Context, downloaderID int64, id string) (domain.Downloader, Job, error) {
	var d domain.Downloader
	if err := database.Get(ctx, m.Store.Read(), "downloaders", downloaderID, &d); err != nil {
		return d, Job{}, err
	}
	var j Job
	err := m.ControlEngine(ctx, d, func(e Engine) error {
		var err error
		j, err = e.Get(ctx, id)
		return err
	})
	return d, j, err
}

// LooseContent is where a finished job's files are on this machine, through
// the Downloader's path pairs. ok is false when that place is outside the
// save folder and every path pair, or cannot be seen from here: a Downloader
// never decides which folders HolyArrs reads.
func (m *Manager) LooseContent(d domain.Downloader, j Job) (string, bool) {
	content := j.ContentPath
	if content == "" {
		content = j.SavePath
	}
	if content == "" {
		return "", false
	}
	local := filepath.Clean(mapLocal(content, d.PathMap))
	roots := []string{m.SavePath}
	for _, pm := range d.PathMap {
		roots = append(roots, pm.Ours)
	}
	if !underAny(local, roots) {
		return local, false
	}
	return local, true
}
