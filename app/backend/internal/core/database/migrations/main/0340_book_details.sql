-- The metadata server's id of a book, looked up on every add and refresh.
CREATE INDEX titles_holyarrs ON titles(json_extract(source_ids, '$.holyarrs'));

-- The edition the details source shows for its format. A Version with no
-- edition picked goes by the editions in the same language.
ALTER TABLE book_editions ADD COLUMN preferred INTEGER NOT NULL DEFAULT 0 CHECK (preferred IN (0, 1));
