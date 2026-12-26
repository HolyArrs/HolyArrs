-- Hot poller and maintenance indexes:
-- 1. lookup_cache_fetched lets CapTo read oldest entries outside the writer
--    without sorting the entire lookup_cache table.
-- 2. downloads_downloader_finished_seeding extends finished lookup coverage to
--    seeding rows (downloads_downloader_finished only covers 'finished').
-- 3. client_links_linked supports adoptOutside without scanning unlinked rows.
-- 4. dl_items_gone / dl_items_empty_stale keep daily pruning off full scans.
-- 5. downloads_live_state(id) supports orphanCandidates without scanning
--    cleaned/vanished/failed download history or temp-sorting by id.
--    (plex_playbacks_resume is intentionally omitted: it causes pre-ANALYZE
--    TopLibraries sibling queries to regress off plex_playbacks_library.)
CREATE INDEX IF NOT EXISTS lookup_cache_fetched ON lookup_cache(fetched_at);
CREATE INDEX IF NOT EXISTS downloads_downloader_finished_seeding ON downloads(downloader_id, id)
    WHERE state IN ('finished', 'seeding');
CREATE INDEX IF NOT EXISTS client_links_linked ON client_links(title_id, downloader_id, hash)
    WHERE state = 'linked' AND title_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS dl_items_gone ON dl_items(gone_at)
    WHERE gone_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS dl_items_empty_stale ON dl_items(last_change_at)
    WHERE data = '{}';
CREATE INDEX IF NOT EXISTS downloads_live_state ON downloads(id)
    WHERE state IN ('sent', 'queued', 'downloading', 'stalled', 'paused', 'finished', 'seeding');
