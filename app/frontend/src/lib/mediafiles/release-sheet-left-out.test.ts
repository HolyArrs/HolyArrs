import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const src = readFileSync(new URL('./ReleaseSheet.svelte', import.meta.url), 'utf8');

describe('left-out releases of a show', () => {
	it('offers no Pick on a season or whole-show sheet', () => {
		expect(src).toContain("const noEpisode = $derived(show && typeof scope?.body.slot_id !== 'number');");
		expect(src).toMatch(/\{#if !\(left && noEpisode\)\}<button type="button" class="rs-choose"/);
	});
});
