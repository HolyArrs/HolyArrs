import { describe, expect, it, vi } from 'vitest';
import { render } from 'svelte/server';

vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/downloads') } }));
import DlTabsView from './DlTabsView.svelte';
import type { PaneDetail } from './pane-detail.svelte.ts';
import type { PaneTab } from './pane-facts.ts';
import type { DownloadRow } from '../core/types.ts';

const file = (index: number, name: string, priority: number) => ({ index, name, size: 100, progress: 0.5, priority });
const tracker = { url: 'https://tracker.example', tier: 0, status: 'working', message: '', seeds: 4, peers: 1, next_check: 60, ref: 'r1' };

function tab(name: PaneTab, kind: string, files = [file(0, 'Show/a.mkv', 1), file(1, 'Show/b.mkv', 0)]): string {
	const r = { id: 7, protocol: 'torrent', downloader_kind: kind, downloader_id: 2, hash: 'a'.repeat(40), progress: 0.5, state: 'downloading' } as unknown as DownloadRow;
	const pane = { det: { id: 7, files, trackers: [tracker], peers: [] }, fq: '', fsel: new Set(['Show/a.mkv']), sel: {}, closed: {}, filesBusy: false, trBusy: false, trAdd: '', prioWait: null } as unknown as PaneDetail;
	return render(DlTabsView, { props: { r, tab: name, pane, importOf: new Map(), watch: false, mayEdit: () => true } }).body;
}
const controls = (body: string) => body.match(/<(?:select|input type="checkbox")[^>]*>/g) ?? [];

describe('the Files and Trackers tabs', () => {
	it('lets qBittorrent and a plugin choose files and edit trackers', () => {
		for (const kind of ['qbittorrent', 'plugin-torrent', 'holyarrs-torrent']) {
			const body = tab('Files', kind);
			expect(controls(body).length).toBeGreaterThan(3);
			expect(controls(body).filter((c) => c.includes('disabled'))).toEqual([]);
			expect(body).toContain('data-testid="dl-files-prio-0"');
			expect(tab('Trackers', kind)).toContain('data-testid="dl-tracker-edit"');
		}
	});
	it('shows Transmission files and trackers without offering a change it refuses', () => {
		const body = tab('Files', 'transmission');
		expect(body).toContain('b.mkv');
		expect(controls(body).length).toBeGreaterThan(3);
		expect(controls(body).filter((c) => !c.includes('disabled'))).toEqual([]);
		expect(body).not.toContain('data-testid="dl-files-prio-0"');
		const one = controls(tab('Files', 'transmission', [file(0, 'film.mkv', 1)]));
		expect(one.length).toBe(1);
		expect(one[0]).toContain('disabled');
		const trackers = tab('Trackers', 'transmission');
		expect(trackers).toContain('https://tracker.example');
		expect(trackers).not.toContain('data-testid="dl-tracker-edit"');
	});
});
