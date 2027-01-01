package hooks

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
)

// tab asks the plugin of a served Downloader for one tab's rows. A plugin that
// has no such job gives plain downloads.ErrNotSupported, which says nothing
// about the Downloader. An open tab asks every few seconds, and any other error
// would read as an answer from it and wipe the failures counted so far.
func (e *PluginEngine) tab(ctx context.Context, id, op string, out any) error {
	if e.Conn == nil {
		return downloads.ErrNotSupported // the plugin's own kind has no such job
	}
	err := e.callFor(ctx, id, op, map[string]string{"id": id}, out)
	if err != nil && saysNotSupported(err) {
		return downloads.ErrNotSupported
	}
	return err
}

// TorrentFiles lists a torrent's files for the Files tab.
func (e *PluginEngine) TorrentFiles(ctx context.Context, id string) ([]downloads.TorrentFile, error) {
	out := []downloads.TorrentFile{}
	if err := e.tab(ctx, id, "files", &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Size, out[i].Progress = max(0, out[i].Size), max(0, min(1, out[i].Progress))
	}
	return orEmpty(out), nil
}

// Peers lists a torrent's connected peers for the Peers tab.
func (e *PluginEngine) Peers(ctx context.Context, id string) ([]downloads.Peer, error) {
	out := []downloads.Peer{}
	if err := e.tab(ctx, id, "peers", &out); err != nil {
		return nil, err
	}
	for i := range out {
		p := &out[i]
		p.Progress, p.Speed, p.UpSpeed = max(0, min(1, p.Progress)), max(0, p.Speed), max(0, p.UpSpeed)
	}
	return orEmpty(out), nil
}

// Trackers lists a torrent's trackers for the Trackers tab, without passkeys.
func (e *PluginEngine) Trackers(ctx context.Context, id string) ([]downloads.Tracker, error) {
	var out []downloads.Tracker
	if err := e.tab(ctx, id, "trackers", &out); err != nil {
		return nil, err
	}
	return downloads.ServedTrackers(out), nil
}

// orEmpty is list, never nil: a plugin may answer null for nothing to show.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
