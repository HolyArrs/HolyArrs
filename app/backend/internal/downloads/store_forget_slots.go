package downloads

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ForgetSlotsTx takes the Slot ids out of Downloads and the links to outside
// torrents, before the Slots are deleted. A pack keeps the ids of its other
// Slots. A Download left with none keeps its Release, so it still has a name.
func ForgetSlotsTx(ctx context.Context, tx *sql.Tx, slotIDs []int64) error {
	if len(slotIDs) == 0 {
		return nil
	}
	gone, err := json.Marshal(slotIDs)
	if err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE downloads SET slot_ids = (SELECT json_group_array(value) FROM json_each(downloads.slot_ids) WHERE value NOT IN (SELECT value FROM json_each(?1)))
			WHERE EXISTS (SELECT 1 FROM json_each(downloads.slot_ids) WHERE value IN (SELECT value FROM json_each(?1)))`,
		`UPDATE downloads SET pack_files = (SELECT json_group_array(json_set(p.value, '$.slots', json((SELECT json_group_array(s.value)
				FROM json_each(p.value, '$.slots') s WHERE s.value NOT IN (SELECT value FROM json_each(?1))))))
			FROM json_each(downloads.pack_files) p)
			WHERE EXISTS (SELECT 1 FROM json_each(downloads.pack_files) p, json_each(p.value, '$.slots') s WHERE s.value IN (SELECT value FROM json_each(?1)))`,
		`UPDATE client_links SET slot_ids = (SELECT json_group_array(value) FROM json_each(client_links.slot_ids) WHERE value NOT IN (SELECT value FROM json_each(?1)))
			WHERE EXISTS (SELECT 1 FROM json_each(client_links.slot_ids) WHERE value IN (SELECT value FROM json_each(?1)))`,
	} {
		if _, err := tx.ExecContext(ctx, q, string(gone)); err != nil {
			return err
		}
	}
	return nil
}
