-- Home's Just arrived dates an episode, movie or track by the first main file
-- it got, so a better copy is not new. The old copy's slot_ids were the only
-- way back to that file, and they are emptied when a file is taken off its
-- Slot (a swap on disk, a match by hand that replaces, a download again after
-- a delete) and trimmed when one episode of a two-episode file is upgraded.
-- first_file_at keeps the time instead, as files.added_at text. Unlinking a
-- file leaves it, unless the file was never the Slot's or a changed match
-- leaves the Slot without a file.
ALTER TABLE slots ADD COLUMN first_file_at TEXT;

-- What Home read until now: the Slot's own main file, and older main copies
-- that still name the Slot. Before 0286 a deleted Slot's id could be given
-- out again, so a copy counts only for a Slot of its own Version that already
-- existed when the copy was last written.
UPDATE slots SET first_file_at = held.at
FROM (
    SELECT slot_id, min(at) AS at FROM (
        SELECT s.id AS slot_id, f.added_at AS at FROM slots s JOIN files f ON f.id = s.file_id
        WHERE f.role = 'main'
        UNION ALL
        SELECT s.id, f.added_at
        FROM files f, json_each(CASE WHEN json_valid(f.slot_ids) THEN f.slot_ids ELSE '[]' END) j JOIN slots s ON s.id = j.value
        WHERE f.role = 'main' AND f.state != 'present' AND s.version_id = f.version_id AND f.updated_at >= s.created_at
    ) GROUP BY slot_id
) AS held
WHERE slots.id = held.slot_id;

-- From here on the database keeps it, so no way of linking a file can leave
-- it out: a Slot that gets a main file keeps the earlier of that file's
-- arrival and the one it has.
CREATE TRIGGER slots_first_file_insert AFTER INSERT ON slots
WHEN NEW.file_id IS NOT NULL
BEGIN
    UPDATE slots SET first_file_at = (SELECT added_at FROM files WHERE id = NEW.file_id)
    WHERE id = NEW.id AND EXISTS (SELECT 1 FROM files f WHERE f.id = NEW.file_id AND f.role = 'main'
        AND (slots.first_file_at IS NULL OR f.added_at < slots.first_file_at));
END;

CREATE TRIGGER slots_first_file_link AFTER UPDATE OF file_id ON slots
WHEN NEW.file_id IS NOT NULL
BEGIN
    UPDATE slots SET first_file_at = (SELECT added_at FROM files WHERE id = NEW.file_id)
    WHERE id = NEW.id AND EXISTS (SELECT 1 FROM files f WHERE f.id = NEW.file_id AND f.role = 'main'
        AND (slots.first_file_at IS NULL OR f.added_at < slots.first_file_at));
END;
