import { readdirSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { kindTabs, moveWithin, openTab } from './storage-groups.ts';

const dir = new URL('../core/i18n/messages/', import.meta.url);
const langs = readdirSync(dir).filter((l) => !l.includes('.'));
const words = (lang: string) => JSON.parse(readFileSync(new URL(`${lang}/mediafiles.json`, dir), 'utf8')) as Record<string, string>;
// Folders 1-2 hold movies, 10-11 shows, 20 music.
const kindOf = (id: number) => (id < 10 ? 'movie' : id < 20 ? 'show' : id < 30 ? 'music' : '');
const word = (k: string) => ({ movie: 'Movies', show: 'Shows', music: 'Music' })[k] ?? k;

describe('storage group editor tabs', () => {
	it('gives each kind a tab that counts its ticked folders', () => {
		expect(kindTabs(['movie', 'show', 'music'], [1, 10, 2], kindOf, word)).toEqual([
			{ value: 'movie', label: 'Movies (2)' },
			{ value: 'show', label: 'Shows (1)' },
			{ value: 'music', label: 'Music' }
		]);
	});

	it('opens on the first kind the group holds, and keeps a tab that still has folders', () => {
		expect(openTab(['movie', 'show', 'music'], [20, 10], kindOf)).toBe('show');
		expect(openTab(['movie', 'show'], [], kindOf)).toBe('movie');
		expect(openTab(['show', 'music'], [], kindOf)).toBe('show');
		expect(openTab(['movie', 'show'], [1], kindOf, 'show')).toBe('show');
	});

	it('falls back when the open tab lost its last folder, and copes with no folders at all', () => {
		expect(openTab(['show'], [10], kindOf, 'movie')).toBe('show');
		expect(openTab([], [], kindOf, 'music')).toBe('movie');
	});

	it('reorders one kind without moving the others, as placement reads them per kind', () => {
		const shows = (x: number) => kindOf(x) === 'show';
		const ids = [1, 10, 2, 20, 11];
		const moved = moveWithin(ids, 11, -1, shows);
		expect(moved).toEqual([1, 11, 2, 20, 10]);
		expect(moved.filter((x) => kindOf(x) === 'movie')).toEqual([1, 2]);
		expect(moveWithin(ids, 99, 1, shows)).toBe(ids);
	});
});

describe('free space choices in every language', () => {
	it('names the unit in each choice in English and German', () => {
		expect(words('en')['mediafiles.storage.strategy.most_free']).toBe('Most free space (GB)');
		expect(words('en')['mediafiles.storage.strategy.most_free_percent']).toBe('Largest share free (%)');
		expect(words('de')['mediafiles.storage.strategy.most_free']).toBe('Am meisten frei (GB)');
		expect(words('de')['mediafiles.storage.strategy.most_free_percent']).toBe('Anteilig am meisten frei (%)');
	});

	it('gives the gigabyte choice a unit and both hints their example in all languages', () => {
		const wrong: string[] = [];
		for (const l of langs) {
			const w = words(l);
			if (!/[(（]/.test(w['mediafiles.storage.strategy.most_free'] ?? '')) wrong.push(`${l} label`);
			for (const k of ['most_free', 'most_free_percent']) if (!/4/.test(w[`mediafiles.storage.strategyHint.${k}`] ?? '')) wrong.push(`${l} ${k}`);
			if (!/50\s?[%٪]|[%٪]\s?50/.test(w['mediafiles.storage.strategyHint.most_free_percent'] ?? '')) wrong.push(`${l} percent example`);
		}
		expect(langs.length).toBeGreaterThanOrEqual(50);
		expect(wrong).toEqual([]);
	});
});
