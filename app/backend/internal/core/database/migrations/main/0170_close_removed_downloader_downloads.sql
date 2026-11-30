-- A failed or vanished download of a removed Downloader could not be ended by anyone: close those that were left open.
UPDATE downloads SET state = 'cleaned', cleaned_at = updated_at, state_reason = 'the Downloader was removed'
WHERE state IN ('failed', 'vanished') AND COALESCE(state_reason, '') NOT LIKE 'dangerous files%' AND downloader_id IN (SELECT id FROM downloaders WHERE removed = 1);
