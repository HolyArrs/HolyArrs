import { describe, expect, it, vi } from 'vitest';

vi.mock('$app/navigation', () => ({ replaceState: () => {} }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://x/'), state: {} } }));

import { createOwnedTitle } from './title-owned.svelte.ts';

// Matching, undoing, rescanning or renaming files must tell the Library tab to reload its season lists (#1323).
describe('owned title episode changes', () => {
	it('bumps the revision on every change, so each one is noticed', () => {
		const own = createOwnedTitle();
		const start = own.episodesRev;
		own.episodesChanged();
		own.episodesChanged();
		expect(own.episodesRev).toBe(start + 2);
	});
});
