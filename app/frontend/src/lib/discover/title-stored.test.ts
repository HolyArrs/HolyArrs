import { describe, expect, it } from 'vitest';
import type { TitleView } from '#lib/core/types.ts';
import { storedDetails, storedInfo, storedSchedule } from './title-stored.ts';

const show = (extra: Record<string, unknown> = {}, info: Record<string, unknown> = {}) =>
	({
		id: 7,
		kind: 'show',
		name: 'My name for it',
		provider_name: 'Harbour Lights',
		year: 2019,
		ids: { tvdb: '810001' },
		overview: 'A harbour town.',
		genres: ['Drama'],
		artwork: ['/poster.jpg'],
		backdrop: '/backdrop.jpg',
		show: { status: 'running', network: 'BBC One', seasons: [{ number: 1, episodes: 6, in_library: 2 }, { number: 0, episodes: 1, in_library: 0 }], ...info },
		...extra
	}) as unknown as TitleView;
const ask = (id: number, state: string, people: number[]) => ({ id, state, state_label: state, people: people.map((p) => ({ id: p, name: `p${p}` })), seasons: [1] });

describe('storedDetails', () => {
	it('fills the page from the record, with no TMDB id and no offline note', () => {
		const d = storedDetails(show());
		expect(d).toMatchObject({ kind: 'show', tmdb: '', name: 'Harbour Lights', year: 2019, overview: 'A harbour town.', network: 'BBC One', titleId: 7 });
		expect(d.partial).toBeUndefined();
	});
	it('never passes a copied id on', () => {
		const d = storedDetails(show({ ids: { tmdb: '810001', tvdb: '810001' } }));
		expect(d.tmdb).toBe('');
		expect(d.show?.ids?.tmdb).toBeUndefined();
		expect(d.show?.ids?.tvdb).toBe('810001');
	});
	it('shows the oldest open request, and whether it is mine', () => {
		const asks = [ask(9, 'asked', [3]), ask(4, 'approved', [2, 3]), ask(1, 'available', [2]), ask(2, 'turned_down', [2])];
		expect(storedDetails(show({ asks }), 2).ask).toMatchObject({ id: 4, state: 'approved', mine: true, people: 2, seasons: [1] });
		expect(storedDetails(show({ asks }), 5).ask?.mine).toBe(false);
		expect(storedDetails(show({ asks: [ask(1, 'available', [2])] }), 2).ask).toBeUndefined();
	});
	it('keeps the request just sent until the record lists one', () => {
		const sent = { id: 12, state: 'asked' as const, state_label: 'Requested', mine: true, people: 1 };
		expect(storedDetails(show(), 2, { ask: sent }).ask).toEqual(sent);
		expect(storedDetails(show({ asks: [ask(4, 'approved', [2])] }), 2, { ask: sent }).ask?.id).toBe(4);
		// Listed and closed since: it is over.
		for (const state of ['available', 'turned_down']) expect(storedDetails(show({ asks: [ask(12, state, [2])] }), 2, { ask: sent }).ask).toBeUndefined();
	});
	it('says which copies are there and whether it is on the Never-add list', () => {
		expect(storedDetails(show(), 2, { copies: ['main', '4k'], neverAdd: true })).toMatchObject({ copies: ['main', '4k'], neverAdd: true });
	});
});

describe('storedInfo', () => {
	it('lists the seasons and names the status in the words the page knows', () => {
		const i = storedInfo(show());
		expect(i.seasons.map((s) => [s.number, s.episodes]).sort()).toEqual([[0, 1], [1, 6]]);
		expect(i.status).toBe('Returning');
		expect(storedInfo(show({}, { status: 'ended' })).status).toBe('Ended');
		expect(storedInfo(show({}, { status: 'announced' })).status).toBe('Planned');
	});
	it('gives a span of years only when the end is known', () => {
		expect(storedInfo(show({}, { status: 'ended' })).dates.firstAir).toBeFalsy();
		expect(storedInfo(show({}, { status: 'ended', last_air_date: '2021-03-04T21:00:00Z' })).dates).toMatchObject({ firstAir: '2019-01-01', lastAir: '2021-03-04' });
	});
	it('reads a show with no seasons yet', () => {
		expect(storedInfo(show({ show: undefined })).seasons).toEqual([]);
	});
});

describe('storedSchedule', () => {
	it('names the next episode and the air time, and nothing it does not know', () => {
		expect(storedSchedule(show())).toEqual([]);
		const rows = storedSchedule(show({}, { next_air_date: '2027-02-03T21:00:00Z', air_time: '21:00', time_zone: 'Europe/London' }));
		expect(rows).toHaveLength(2);
		expect(rows[1].value).toBe('21:00 (Europe/London)');
	});
});
