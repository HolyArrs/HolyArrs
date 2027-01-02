-- Per-kind books category and post-import books category for Downloaders.
ALTER TABLE downloaders ADD COLUMN category_books TEXT NOT NULL DEFAULT '';
ALTER TABLE downloaders ADD COLUMN category_after_import_books TEXT NOT NULL DEFAULT '';
