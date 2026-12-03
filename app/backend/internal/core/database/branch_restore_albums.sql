-- Put the kept album choices back into upstream's columns.
UPDATE parts SET
  user_removed = (SELECT c.user_removed FROM branch_album_choices c WHERE c.id = parts.id),
  user_included = (SELECT c.user_included FROM branch_album_choices c WHERE c.id = parts.id)
  WHERE id IN (SELECT id FROM branch_album_choices);
DROP TABLE branch_album_choices;
