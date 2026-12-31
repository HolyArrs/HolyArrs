// Ticking several waiting requests on the Requests page and answering them together: what is ticked, and one message for the answers that did not go through.
import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { toasts } from '#lib/core/toasts.svelte.ts';
import type { Ask } from '#lib/core/types.ts';

type Row = Pick<Ask, 'id' | 'state'>;
export type Mode = 'approve' | 'turn_down';

/** What there is to say about an answer: refused with the reason, answered by someone else first, or counted with a note from the server. */
export type Outcome = { how: 'refused'; why: string } | { how: 'taken' } | { how: 'noted'; declined: boolean; why: string };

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

/** The requests as one list per title, each title's main copy before its 4K one. */
export function byTitle<T extends Pick<Ask, 'id' | 'kind' | 'tmdb_id' | 'ref' | 'four_k'>>(list: T[]): T[][] {
	const out = new Map<string, T[]>();
	for (const a of list) {
		const key = `${a.kind}:${a.tmdb_id || a.ref || `#${a.id}`}`;
		out.set(key, [...(out.get(key) ?? []), a]);
	}
	return [...out.values()].map((same) => same.sort((a, b) => Number(!!a.four_k) - Number(!!b.four_k) || a.id - b.id));
}

// A message names a few: two hundred names would fill the screen.
const NAMED = 3;
const named = (names: string[]) => (names.length > NAMED + 1 ? t('requests.page.namesMore', { list: names.slice(0, NAMED).join(', '), n: names.length - NAMED }) : names.join(', '));
const words = (names: string[]) => (names.length === 1 ? names[0] : t('requests.page.nRequests', { n: names.length }));

/** One message for all that were refused, by reason, and one for each other way they ended: a message each would push the first ones off the screen. */
export function sayOutcomes(mode: Mode, list: { id: number; name: string; end: Outcome }[], open: (id?: number) => void) {
	const byReason = (of: (end: Outcome) => string | undefined) => {
		const reasons = new Map<string, string[]>();
		for (const { name, end } of list) {
			const why = of(end);
			if (why !== undefined) reasons.set(why, [...(reasons.get(why) ?? []), name]);
		}
		const names = [...reasons.values()].flat();
		return { names, body: names.length === 1 ? [...reasons.keys()][0] : [...reasons].map(([why, some]) => `${named(some)}: ${why}`).join(' ') };
	};
	const refused = byReason((x) => (x.how === 'refused' ? x.why : undefined));
	if (refused.names.length) {
		const only = refused.names.length === 1 ? list.find((x) => x.end.how === 'refused')?.id : undefined;
		toasts.push(t(mode === 'approve' ? 'requests.page.couldNotApprove' : 'requests.page.couldNotDecline', { name: words(refused.names) }), 'fail', { body: refused.body, action: { label: t('requests.board.requests'), run: () => open(only) } });
	}
	for (const declined of [false, true]) {
		const noted = byReason((x) => (x.how === 'noted' && x.declined === declined ? x.why : undefined));
		if (noted.names.length) toasts.push(t(declined ? 'requests.page.declinedToast' : 'requests.page.approvedToast', { one: words(noted.names) }), 'info', { body: noted.body });
	}
	const taken = list.filter((x) => x.end.how === 'taken').map((x) => x.name);
	if (taken.length) toasts.push(t('requests.page.alreadyAnswered', { name: words(taken) }), 'info', taken.length > 1 ? { body: named(taken) } : {});
}
