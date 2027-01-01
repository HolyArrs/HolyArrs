import { afterEach, describe, expect, it, vi } from 'vitest';
import { session } from '../core/session.svelte.ts';
import { pickLine, samePlace, startPick, startTicked, type ByHandFile } from './import-files.ts';
import { importScope, oneTickPerPlace, titleImportItems, titleImportPath } from './title-import.ts';

afterEach(() => vi.restoreAllMocks());

const file = (name: string, over: Partial<ByHandFile['guess']> = {}, size = 10): ByHandFile => ({
	path: `/in/${name}`,
	name,
	size,
	kind: 'video',
	guess: { title_id: 7, title_name: 'Copper Valley', title_kind: 'show', version_id: 3, season: 1, episode: 2, confidence: 1, ...over }
});

describe('import files by hand from one title', () => {
	it('carries the title, season and episode in the address and back', () => {
		for (const [scope, path] of [
			[{ title_id: 7 }, '/library/import-files?title=7'],
			[{ title_id: 7, version_id: 4, season: 1 }, '/library/import-files?title=7&version=4&season=1'],
			[{ title_id: 7, season: 0 }, '/library/import-files?title=7&season=0'],
			[{ title_id: 7, season: 2, episode: 5 }, '/library/import-files?title=7&season=2&episode=5']
		] as const) {
			expect(titleImportPath(scope)).toBe(path);
			expect(importScope(new URL(path, 'http://x').searchParams)).toEqual(scope);
		}
	});

	it('reads no title from an address without one', () => {
		for (const q of ['', 'path=/in', 'title=', 'title=abc', 'title=0', 'season=1']) expect(importScope(new URLSearchParams(q))).toBeNull();
		expect(importScope(new URLSearchParams('title=7&episode=3'))).toEqual({ title_id: 7 });
	});

	it('offers the entry only to people who may open the page', () => {
		const can = vi.spyOn(session, 'can').mockReturnValue(false);
		expect(titleImportItems(7)).toEqual([]);
		can.mockImplementation((p) => p === 'settings');
		expect(titleImportItems(7, 1)).toEqual([{ label: 'Import files by hand', icon: 'folderMove', href: expect.stringMatching(/\/library\/import-files\?title=7&season=1$/) }]);
	});

	it('finds the other files aimed at the same place, never those still to pick', () => {
		const files = [file('a.mkv'), file('b.mkv'), file('c.mkv', { episode: 3 }), file('d.mkv', { version_id: 4 }), file('e.mkv', { episode: undefined }), file('f.mkv', { episode: undefined })];
		const picks = Object.fromEntries(files.map((f) => [f.path, startPick(f)]));
		expect(samePlace(picks, '/in/a.mkv')).toEqual(['/in/b.mkv']);
		expect(samePlace(picks, '/in/d.mkv')).toEqual([]);
		expect(samePlace(picks, '/in/e.mkv')).toEqual([]);
	});

	it('names the Version of a pick when it is known', () => {
		expect(pickLine({ ...startPick(file('a.mkv'))!, version_name: '4K' })).toBe('Copper Valley · S01E02 · 4K');
	});

	it('ticks one file for each place: the surest, then the biggest', () => {
		const files = [file('small.mkv'), file('big.mkv', {}, 90), file('unsure.mkv', { confidence: 0.7 }, 900), file('other.mkv', { episode: 3 })];
		const picks = Object.fromEntries(files.map((f) => [f.path, startPick(f)]));
		const ticked = Object.fromEntries(files.map((f) => [f.path, startTicked(f, picks[f.path])]));
		expect(oneTickPerPlace(files, picks, ticked)).toEqual({ '/in/small.mkv': true, '/in/unsure.mkv': true });
		expect(ticked).toEqual({ '/in/small.mkv': false, '/in/big.mkv': true, '/in/unsure.mkv': false, '/in/other.mkv': true });
	});
});
