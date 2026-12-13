-- A Version may choose its own Downloader and category. No foreign key:
-- removing that Downloader leaves the Version on automatic routing again.
ALTER TABLE versions ADD COLUMN downloader_id INTEGER;
ALTER TABLE versions ADD COLUMN category TEXT NOT NULL DEFAULT '';

-- Every category a Version has used, so each Downloader keeps watching the
-- downloads in it. Names are only added: an old one may still hold downloads.
ALTER TABLE downloaders ADD COLUMN version_categories TEXT NOT NULL DEFAULT '[]';

CREATE TRIGGER version_category_added AFTER INSERT ON versions WHEN NEW.category <> '' BEGIN
    UPDATE downloaders SET version_categories = json_insert(CASE WHEN json_type(version_categories) = 'array' THEN version_categories ELSE '[]' END, '$[#]', NEW.category)
    WHERE NOT EXISTS (SELECT 1 FROM json_each(version_categories) WHERE value = NEW.category);
END;

CREATE TRIGGER version_category_changed AFTER UPDATE OF category ON versions WHEN NEW.category <> '' BEGIN
    UPDATE downloaders SET version_categories = json_insert(CASE WHEN json_type(version_categories) = 'array' THEN version_categories ELSE '[]' END, '$[#]', NEW.category)
    WHERE NOT EXISTS (SELECT 1 FROM json_each(version_categories) WHERE value = NEW.category);
END;

CREATE TRIGGER downloader_version_categories AFTER INSERT ON downloaders
WHEN EXISTS (SELECT 1 FROM versions WHERE category <> '') BEGIN
    UPDATE downloaders SET version_categories = (SELECT json_group_array(DISTINCT category) FROM versions WHERE category <> '')
    WHERE id = NEW.id;
END;
