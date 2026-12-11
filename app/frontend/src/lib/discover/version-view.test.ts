import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { onlyVersion } from './episode-points.ts';

// #1973: with a second Version, the episode rows and the sheet must be able to show it, not only the first one.
describe('onlyVersion', () => {
	const e = { id: 7, slots: [{ id: 1, version_id: 10 }, { id: 2, version_id: 20 }] };

	it('keeps the picked Version alone', () => {
		expect(onlyVersion(e, 20).slots).toEqual([{ id: 2, version_id: 20 }]);
		expect(onlyVersion(e, 20).id).toBe(7);
	});
	it('never shows another Version for one the episode does not have', () => {
		expect(onlyVersion(e, 30).slots).toEqual([]);
	});
	it('leaves a show with one Version as it is', () => {
		expect(onlyVersion(e, 0)).toBe(e);
	});
});

describe('the Library tab', () => {
	const src = readFileSync(new URL('./TitleLibrary.svelte', import.meta.url), 'utf8');
	it('offers the Version switch and reads rows through it', () => {
		expect(src).toContain('data-testid="version-switch"');
		expect(src).toContain('onlyVersion(');
		// The "Below good enough" filter and its count look at the Version on screen only.
		expect(src).toContain('inside.map((x) => onlyVersion(x, ver)), belowOnly)');
		expect(src).toContain('.map((x) => onlyVersion(x, ver)).filter(belowGoodEnough)');
	});
});
