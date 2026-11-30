import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// Page changes must not morph the size of the page snapshot group: Firefox at a scaled
// display showed the new page far too large for a moment (#818).
const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8');

describe('page view transition', () => {
	it('keeps the page group from animating its size', () => {
		expect(css).toMatch(/::view-transition-group\(page\)\s*\{\s*animation:\s*none;?\s*\}/);
	});
	it('lets the page snapshots keep their own height', () => {
		expect(css).toMatch(/::view-transition-old\(page\),\s*::view-transition-new\(page\)\s*\{[^}]*height:\s*auto/);
	});
});
