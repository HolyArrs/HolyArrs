-- The artwork and details files HolyArrs saved beside Library media, with
-- the fingerprint of what it wrote. A file whose fingerprint no longer
-- matches was changed by someone else and is never written over. Skipped
-- rows say why a file could not be saved, so it can be tried again.
-- Paths are kept relative: name is inside the Version's folder, or beside
-- the video file when file_id is set, so moving a folder keeps them right.
-- state: saved (fingerprint is HolyArrs' copy), skipped (reason says why),
-- changed (someone changed or replaced it; it is theirs from then on).
CREATE TABLE local_files (
	id INTEGER PRIMARY KEY,
	title_id INTEGER NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
	version_id INTEGER NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
	file_id INTEGER REFERENCES files(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'saved' CHECK (state IN ('saved', 'skipped', 'changed')),
	fingerprint TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	tries INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX local_files_place ON local_files(version_id, COALESCE(file_id, 0), kind);
CREATE INDEX local_files_title ON local_files(title_id, state);
-- Rows saved beside a video are found by it when it is renamed or removed.
CREATE INDEX local_files_file ON local_files(file_id);
