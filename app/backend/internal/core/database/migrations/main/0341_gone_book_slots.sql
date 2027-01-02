-- Downloads and Releases keep a Slot's id after the Slot is gone, and only its
-- Version said that it was of a book. The ids of a book's Slots stay here, so
-- such a row is still known as a book's. Slot ids are never used again.
CREATE TABLE gone_book_slots (
    slot_id INTEGER PRIMARY KEY
);

CREATE TRIGGER versions_book_gone BEFORE DELETE ON versions WHEN old.book_format != '' BEGIN
    INSERT OR IGNORE INTO gone_book_slots (slot_id) SELECT id FROM slots WHERE version_id = old.id;
END;
