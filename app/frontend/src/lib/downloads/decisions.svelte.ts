// The Needs a decision badge on Downloads: how many movies wait for a person. Read again on Slot and title news and every minute.

import { api } from '../core/api.ts';
import type { Decision } from '../core/types.ts';

export const decisions = $state<{ count: number; items: Decision[] }>({ count: 0, items: [] });

let busy = false;
let again = false;

/** Errors leave the last list. Concurrent calls coalesce into one in-flight read plus one trailing read. */
export async function refreshDecisions(): Promise<void> {
	if (busy) {
		again = true;
		return;
	}
	busy = true;
	try {
		const r = await api.get<{ items: Decision[]; count: number }>('/needs-decision');
		decisions.items = r.items;
		decisions.count = r.count;
	} catch {
		// Keep the last list.
	} finally {
		busy = false;
		if (again) {
			again = false;
			void refreshDecisions();
		}
	}
}
