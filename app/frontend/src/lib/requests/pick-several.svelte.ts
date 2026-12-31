// Ticking several waiting requests on the Requests page and answering them together: what is ticked, and one message for the answers that did not go through.
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { toasts } from '#lib/core/toasts.svelte.ts';
import type { Ask } from '#lib/core/types.ts';

type Row = Pick<Ask, 'id' | 'state'>;
export type Mode = 'approve' | 'turn_down';

/** Why an answer did not count: refused with the reason, or answered by someone else first. */
export type Outcome = { how: 'refused'; why: string } | { how: 'taken' };

export function createPicked() {
	let ids = $state.raw(new Set<number>());
	const waiting = (list: Row[]) => list.filter((a) => a.state === 'asked');
	return {
		has: (id: number) => ids.has(id),
		toggle(id: number) {
			const next = new Set(ids);
			if (!next.delete(id)) next.add(id);
			ids = next;
		},
		/** Ticks every waiting request of the list. */
		all: (list: Row[]) => void (ids = new Set([...ids, ...waiting(list).map((a) => a.id)])),
		clear: () => void (ids = new Set()),
		/** Unticks the answered ones; the others stay ticked. */
		drop(gone: number[]) {
			if (gone.some((id) => ids.has(id))) ids = new Set([...ids].filter((id) => !gone.includes(id)));
		},
		/** Ticks refused requests again, unless other ones were ticked since: those are for another answer. */
		again(refused: number[], shown: Row[]) {
			const open = waiting(shown);
			if (open.some((a) => ids.has(a.id))) return;
			ids = new Set(open.filter((a) => refused.includes(a.id)).map((a) => a.id));
		}
	};
}

const words = (names: string[]) => (names.length === 1 ? names[0] : t('requests.page.nRequests', { n: names.length }));

/** One message for all that were refused, by reason, and one for those someone else answered first: a message each would push the first ones off the screen. */
export function sayOutcomes(mode: Mode, list: { name: string; end: Outcome }[]) {
	const reasons = new Map<string, string[]>();
	for (const { name, end } of list) if (end.how === 'refused') reasons.set(end.why, [...(reasons.get(end.why) ?? []), name]);
	const refused = [...reasons.values()].flat();
	if (refused.length) {
		const body = refused.length === 1 ? [...reasons.keys()][0] : [...reasons].map(([why, names]) => `${names.join(', ')}: ${why}`).join(' ');
		toasts.push(t(mode === 'approve' ? 'requests.page.couldNotApprove' : 'requests.page.couldNotDecline', { name: words(refused) }), 'fail', { body });
	}
	const taken = list.filter((x) => x.end.how === 'taken').map((x) => x.name);
	if (taken.length) toasts.push(t('requests.page.alreadyAnswered', { name: words(taken) }), 'info', taken.length > 1 ? { body: taken.join(', ') } : {});
}
