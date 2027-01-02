import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import SeasonToolsSheet from './SeasonToolsSheet.svelte';

// The preview lists the files the episodes hold, so it may only show once they are in.
const ep = { id: 1, episode: 1, slots: [{ file_id: 5, file: { RelativePath: 'a.mkv' } }] } as never;
const tab = (props: { episodes: never[]; loaded: boolean; failed?: boolean }) => render(SeasonToolsSheet, { props: { open: true, mode: 'rename', titleId: 1, season: 1, ...props } }).body;

describe("a season's Rename tab and its episodes", () => {
	it('shows the loading look until they are in', () => {
		const body = tab({ episodes: [], loaded: false });
		expect(body).toContain('ui-sk');
		expect(body).not.toContain('data-testid="rename-preview"');
		expect(body).not.toContain('role="alert"');
	});
	it('says the load failed and offers Retry', () => {
		const body = tab({ episodes: [], loaded: false, failed: true });
		expect(body).toContain('role="alert"');
		expect(body).toContain('Retry');
		expect(body).not.toContain('data-testid="rename-preview"');
		expect(body).not.toContain('ui-sk');
	});
	for (const [what, episodes] of [['an empty season', []], ['a season with files', [ep]]] as [string, never[]][]) {
		it(`mounts the preview for ${what}`, () => {
			const body = tab({ episodes, loaded: true });
			expect(body).toContain('data-testid="rename-preview"');
			expect(body).not.toContain('role="alert"');
		});
	}
	it('keeps the preview when a reload of a loaded season fails', () => {
		expect(tab({ episodes: [ep], loaded: true, failed: true })).toContain('data-testid="rename-preview"');
	});
});
