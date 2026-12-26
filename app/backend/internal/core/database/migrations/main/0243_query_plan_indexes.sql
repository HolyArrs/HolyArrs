-- High-impact query-plan indexes and redundant index cleanup:
-- 1. music_packages_index avoids walking 143+ MB of body overflow pages on startup.
-- 2. items_air_day / parts_album_release_date speed up Calendar range queries.
-- 3. asks_asked_by / ask_people_user_ask / plex_watchlist_items_ask / asks_turned_down
--    eliminate full scans on Home ask progress and Requests views.
-- 4. subtitles_fetched_saved avoids full subtitles scan + temp sort in handleBetter.
-- 5. versions_library_folder_lower covers shared_folder=1 version lookups.
-- 6. jobs_next_kind avoids cross-pool scanning of queued jobs.
-- 7. releases_source is a strict prefix of releases_source_name(source_id, name).
CREATE INDEX IF NOT EXISTS music_packages_index ON music_packages(mbid, rank, pictures);
CREATE INDEX IF NOT EXISTS items_air_day ON items(air_day)
    WHERE kind = 'episode' AND air_day IS NOT NULL;
CREATE INDEX IF NOT EXISTS parts_album_release_date ON parts(release_date)
    WHERE kind = 'album' AND included = 1 AND dropped_at IS NULL;
CREATE INDEX IF NOT EXISTS asks_asked_by ON asks(asked_by)
    WHERE title_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ask_people_user_ask ON ask_people(user_id, ask_id);
CREATE INDEX IF NOT EXISTS plex_watchlist_items_ask ON plex_watchlist_items(ask_id, user_id)
    WHERE ask_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS asks_turned_down ON asks(decided_at DESC, id DESC)
    WHERE state = 'turned_down' AND decided_by IS NOT NULL;
CREATE INDEX IF NOT EXISTS subtitles_fetched_saved ON subtitles(saved_at)
    WHERE place = 'beside' AND state = 'present' AND origin = 'fetched';
CREATE INDEX IF NOT EXISTS versions_library_folder_lower ON versions(library_folder_id, lower(folder_name));
CREATE INDEX IF NOT EXISTS jobs_next_kind ON jobs(state, kind, priority, run_after)
    WHERE state = 'queued';
DROP INDEX IF EXISTS releases_source;
