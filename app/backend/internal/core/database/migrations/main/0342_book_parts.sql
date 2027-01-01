-- An audiobook of many files is one File for its first part, which the Slot
-- names, and a child File for each of the others. Deleting a File takes its
-- children with it, so before the first part's row goes the next part takes
-- its place: the Slot and the other files then hang on that one.
CREATE TRIGGER files_first_part_goes BEFORE DELETE ON files
WHEN EXISTS (SELECT 1 FROM files c WHERE c.parent_file_id = OLD.id AND c.role = 'main')
BEGIN
    UPDATE slots SET file_id = (SELECT c.id FROM files c WHERE c.parent_file_id = OLD.id AND c.role = 'main'
        ORDER BY c.state != 'present', coalesce(json_extract(c.media_info, '$.part'), 0), c.relative_path LIMIT 1)
        WHERE file_id = OLD.id;
    UPDATE files SET parent_file_id = (SELECT c.id FROM files c WHERE c.parent_file_id = OLD.id AND c.role = 'main'
        ORDER BY c.state != 'present', coalesce(json_extract(c.media_info, '$.part'), 0), c.relative_path LIMIT 1)
        WHERE parent_file_id = OLD.id AND id != (SELECT c.id FROM files c WHERE c.parent_file_id = OLD.id AND c.role = 'main'
        ORDER BY c.state != 'present', coalesce(json_extract(c.media_info, '$.part'), 0), c.relative_path LIMIT 1);
    UPDATE files SET parent_file_id = NULL WHERE parent_file_id = OLD.id;
END;
