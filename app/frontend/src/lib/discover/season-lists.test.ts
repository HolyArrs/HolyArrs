import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/core/api.ts';
import { SeasonLists } from './season-lists.svelte.ts';

afterEach(() => vi.restoreAllMocks());

describe('stale season lists', () => {
	it('reloads the season the season tools show, though it is closed in the list', () => {
		const get = vi.spyOn(api, 'get').mockResolvedValue({ episodes: [] });
		const sl = new SeasonLists(() => ({ id: 7, seasons: [], rev: 0, manage: false, tools: 2 }));
		sl.eps = { 1: [], 2: [] };
		sl.refresh(7, [1, 2]);
		expect(Object.keys(sl.eps)).toEqual(['2']);
		expect(get.mock.calls.map((c) => c[0])).toEqual(['/titles/7/episodes?season=2&files=1']);
	});
});
