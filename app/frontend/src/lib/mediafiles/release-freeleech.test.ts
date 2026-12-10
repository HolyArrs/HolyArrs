import { readFileSync, readdirSync, statSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// #1289: Choose a release marks freeleech torrents, as the older apps show their indexer flags.
describe('freeleech mark in the release sheet', () => {
	const src = readFileSync(new URL('./ReleaseSheet.svelte', import.meta.url), 'utf8');

	it('shows the mark only for a release the server called freeleech', () => {
		expect(src).toMatch(/\{#if r\.freeleech\}<span class="rs-free"[^>]*>\{t\('mediafiles\.release\.freeleech'\)\}<\/span>\{\/if\}/);
	});

	it('has the word in every language', () => {
		const dir = new URL('../core/i18n/messages/', import.meta.url);
		const langs = readdirSync(dir).filter((d) => statSync(new URL(d, dir)).isDirectory());
		expect(langs.length).toBe(75);
		for (const l of langs) {
			const m = JSON.parse(readFileSync(new URL(`${l}/mediafiles.json`, dir), 'utf8'));
			expect(m['mediafiles.release.freeleech'], l).toBeTruthy();
			expect(JSON.parse(readFileSync(new URL(`${l}/settings-sources.json`, dir), 'utf8'))['settings.sources.freeleechHint'], l).toBeTruthy();
		}
	});
});
