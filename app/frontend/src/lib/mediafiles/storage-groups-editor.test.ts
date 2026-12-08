import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const src = readFileSync(new URL('./StorageGroups.svelte', import.meta.url), 'utf8');
const words = (lang: string) => JSON.parse(readFileSync(new URL(`../core/i18n/messages/${lang}/mediafiles.json`, import.meta.url), 'utf8'));

describe('storage group editor', () => {
	it('shows one kind of folder at a time, with a tab per kind once there is more than one', () => {
		expect(src).toMatch(/\{#if tabs\.length > 1\}<SegmentedControl options=\{tabs\} bind:value=\{tab\}/);
		expect(src).toContain('{#each tabFolders as f (f.id)}');
	});

	it('orders only the folders of the open tab and moves them past their own kind', () => {
		expect(src).toContain('{#each tabOrder as id, i (id)}');
		expect(src).toMatch(/moveWithin\(draft\.folders, id, -1, \(x\) => kindOf\(x\) === tab\)/);
	});

	it('names the unit in each free space choice', () => {
		expect(words('en')['mediafiles.storage.strategy.most_free']).toBe('Most free space (GB)');
		expect(words('en')['mediafiles.storage.strategy.most_free_percent']).toBe('Largest share free (%)');
		expect(words('de')['mediafiles.storage.strategy.most_free']).toBe('Am meisten frei (GB)');
		expect(words('de')['mediafiles.storage.strategy.most_free_percent']).toBe('Anteilig am meisten frei (%)');
	});
});
