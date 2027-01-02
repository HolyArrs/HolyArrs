-- Allow saved move credentials for Readarr and LazyLibrarian.
CREATE TABLE move_credentials_new (
    kind       TEXT NOT NULL CHECK (kind IN ('radarr', 'sonarr', 'lidarr', 'readarr', 'lazylibrarian', 'prowlarr', 'bazarr', 'seerr', 'overseerr', 'qbittorrent', 'sabnzbd')),
    address    TEXT NOT NULL DEFAULT '',
    secret_id  INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    created_by TEXT NOT NULL,
    PRIMARY KEY (kind, address)
);
INSERT INTO move_credentials_new (kind, address, secret_id, created_at, created_by)
SELECT kind, address, secret_id, created_at, created_by FROM move_credentials;
DROP TABLE move_credentials;
ALTER TABLE move_credentials_new RENAME TO move_credentials;
