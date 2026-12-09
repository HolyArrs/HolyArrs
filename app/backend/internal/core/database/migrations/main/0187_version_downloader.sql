-- A Version may pin its downloads to one Downloader. No foreign key:
-- removing that Downloader leaves the Version on automatic routing again.
ALTER TABLE versions ADD COLUMN downloader_id INTEGER;
