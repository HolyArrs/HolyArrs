package sources

import (
	"context"
	"database/sql"
)

// ForgetSlotsTx lets the Releases found for the Slots go of them, when their
// title becomes another movie, show or artist or their Version is removed:
// search results, held ones, the ones turned down for them, the ones a pack
// was picked to fill and what was judged for each Slot. One that matches no
// other Slot is an old search result from then on, which the daily clean removes.
func ForgetSlotsTx(ctx context.Context, tx *sql.Tx, slotIDs []int64) error {
	if len(slotIDs) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `WITH gone AS MATERIALIZED (SELECT value AS id FROM json_each(?)),
		found AS MATERIALIZED (SELECT id FROM releases WHERE EXISTS (SELECT 1 FROM json_each(matched_slot_ids) WHERE value IN (SELECT id FROM gone))),
		left AS MATERIALIZED (SELECT r.id,
			(SELECT json_group_array(value) FROM json_each(r.matched_slot_ids) WHERE value NOT IN (SELECT id FROM gone)) AS slots,
			(SELECT json_group_array(value) FROM json_each(json_extract(r.verdict, '$.turned_down_slot_ids')) WHERE value NOT IN (SELECT id FROM gone)) AS down
			FROM releases r WHERE r.id IN (SELECT id FROM found))
		UPDATE releases SET matched_slot_ids = left.slots,
			state = CASE WHEN left.slots = '[]' AND releases.state IN ('held', 'turned_down') THEN 'passed_over' ELSE releases.state END,
			hold_until = CASE WHEN left.slots = '[]' THEN NULL ELSE hold_until END,
			verdict = CASE WHEN left.down = '[]' THEN json_remove(verdict, '$.turned_down_slot_ids') ELSE json_set(verdict, '$.turned_down_slot_ids', json(left.down)) END
		FROM left WHERE left.id = releases.id`, jsonText(slotIDs))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH gone AS MATERIALIZED (SELECT value AS id FROM json_each(?))
		UPDATE releases SET verdict = json_set(verdict, '$.pick_slot_ids',
			(SELECT json_group_array(value) FROM json_each(json_extract(releases.verdict, '$.pick_slot_ids')) WHERE value NOT IN (SELECT id FROM gone)))
		WHERE EXISTS (SELECT 1 FROM json_each(json_extract(verdict, '$.pick_slot_ids')) WHERE value IN (SELECT id FROM gone))`, jsonText(slotIDs))
	if err != nil {
		return err
	}
	// by_slot is keyed by the Slot id; with no Slot left it goes.
	_, err = tx.ExecContext(ctx, `WITH gone AS MATERIALIZED (SELECT value AS id FROM json_each(?))
		UPDATE releases SET verdict = CASE
			WHEN EXISTS (SELECT 1 FROM json_each(releases.verdict, '$.by_slot') WHERE CAST(key AS INTEGER) NOT IN (SELECT id FROM gone))
			THEN json_set(verdict, '$.by_slot', json((SELECT json_group_object(key, json(value))
				FROM json_each(releases.verdict, '$.by_slot') WHERE CAST(key AS INTEGER) NOT IN (SELECT id FROM gone))))
			ELSE json_remove(verdict, '$.by_slot') END
		WHERE EXISTS (SELECT 1 FROM json_each(verdict, '$.by_slot') WHERE CAST(key AS INTEGER) IN (SELECT id FROM gone))`, jsonText(slotIDs))
	return err
}
