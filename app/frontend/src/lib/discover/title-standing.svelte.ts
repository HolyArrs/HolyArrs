// What the Library record of a show does not say to someone who asks for titles: the request still waiting (the record lists one only once it is approved), the lines its copies answer, and whether it may be added again.
import { untrack } from 'svelte';
import { api } from '#lib/core/api.ts';
import type { LookupShow, TitleView } from '#lib/core/types.ts';
import type { TitleDetails } from '#lib/metadata/index.ts';
import { lookupShowOf } from '#lib/ui/trusted-ids.ts';

export type Standing = Pick<TitleDetails, 'ask' | 'copies' | 'neverAdd'>;

export async function readStanding(o: TitleView): Promise<Standing> {
	const { source, ids } = lookupShowOf(o);
	if (!ids[source]) return {};
	const term = encodeURIComponent(`${source}:${ids[source]}`);
	const { shows } = await api.get<{ shows: (LookupShow & Pick<Standing, 'copies'>)[] }>(`/shows/lookup?term=${term}&source=${source === 'tvmaze' ? 'tvmaze' : 'tvdb'}`);
	const s = shows.find((x) => x.title_id === o.id);
	return s ? { ask: s.ask, copies: s.copies, neverAdd: s.never_add } : {};
}

/** Read once per show; with no show to read for, it stays empty. */
export class ShowStanding {
	now = $state.raw<Standing>({});

	constructor(show: () => TitleView | undefined) {
		const id = $derived(show()?.id);
		$effect(() => {
			const o = id ? untrack(show) : undefined;
			this.now = {};
			// A request sent meanwhile is newer than this answer.
			if (o) void readStanding(o).then((s) => id === o.id && (this.now = { ...s, ...this.now }), () => {});
		});
	}

	asked(ask: Standing['ask']) {
		this.now = { ...this.now, ask };
		return ask;
	}
}
