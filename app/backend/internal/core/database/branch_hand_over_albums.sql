-- Hand the branch's album choice columns over to upstream's 0180: keep the
-- choices in a table of their own and drop the columns 0180 adds.
CREATE TABLE branch_album_choices AS SELECT id, user_removed, user_included FROM parts;
ALTER TABLE parts DROP COLUMN user_removed;
ALTER TABLE parts DROP COLUMN user_included;
