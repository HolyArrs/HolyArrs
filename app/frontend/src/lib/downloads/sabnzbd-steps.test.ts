import { describe, expect, it } from 'vitest';
import { statusDetail } from './imports.ts';
import { barTone, historyStatus, inHistory } from './sections.ts';
import { pick, stageCounts, stageOf, statusWord, stepLine, subCounts, counts, TABS } from './status-tabs.ts';
import { retryable } from './usenet.ts';
import type { DownloadRow } from '../core/types.ts';

const row = (o: Partial<DownloadRow>) =>
	({ id: 1, phase: 'downloading', state: 'downloading', progress: 1, text: '', protocol: 'usenet', downloader_kind: 'sabnzbd', client_item: true, outside: true, hash: 'h', downloader_id: 3, ...o }) as DownloadRow;

describe('a job SABnzbd gave up on but still lists as Queued', () => {
	const gone = row({ client_hint: 'incomplete', progress: 0 });
	it('counts under Problems > Failed and nowhere else', () => {
		expect(stageOf(gone)).toBe('failed');
		expect(pick([gone], TABS, 'problems', 'failed')).toHaveLength(1);
		expect(pick([gone], TABS, 'progress')).toHaveLength(0);
		expect(counts([gone], TABS).find((c) => c.key === 'problems')?.count).toBe(1);
		expect(subCounts([gone], TABS.find((x) => x.key === 'progress')).every((c) => c.count === 0)).toBe(true);
		expect(stageCounts([gone]).get('importing')).toBeUndefined();
		expect(inHistory(gone)).toBe(true);
		expect(barTone(gone)).toBe('bad');
	});
	it('says why in our own words, for own and outside jobs', () => {
		expect(historyStatus(gone, undefined)).toEqual({ text: 'Failed: Missing articles', bad: true });
		expect(historyStatus(row({ client_item: false, outside: false, client_hint: 'incomplete', progress: 0 }), undefined)).toEqual({ text: 'Failed: Missing articles', bad: true });
		expect(historyStatus(row({ client_hint: 'client_failed', progress: 0 }), undefined).text).toBe('Failed: Downloader error');
	});
	it('offers Try again only once SABnzbd says Failed', () => {
		expect(retryable(gone)).toBe(false);
		expect(retryable({ ...gone, phase: 'failed' })).toBe(true);
	});
	it('leaves a replaced failure under Done', () => {
		expect(stageOf(row({ phase: 'failed', replaced: true, client_hint: 'incomplete' }))).toBe('done');
	});
});

describe('the steps SABnzbd is at after the download', () => {
	it.each([
		['pp_waiting', 'Waiting its turn'],
		['verifying', 'Verifying'],
		['repairing', 'Repairing'],
		['unpacking', 'Unpacking']
	] as const)('%s reads Processing with its own step, not Importing', (client_hint, step) => {
		const r = row({ client_hint });
		expect(stageOf(r)).toBe('importing');
		expect(statusWord(r)).toBe('Processing');
		expect(stepLine(r, statusDetail(r, undefined))).toBe(step);
		expect(statusDetail(r, undefined)).toBe(step);
	});
	it('keeps Importing for the import HolyArrs does itself', () => {
		expect(statusWord(row({ phase: 'importing', state: 'finished' }))).toBe('Importing');
		expect(statusWord(row({ phase: 'waiting_to_import', state: 'finished' }))).toBe('Importing');
	});
	it('leaves other Downloaders as they were', () => {
		const r = row({ downloader_kind: 'nzbget', client_hint: 'verifying' });
		expect(statusWord(r)).toBe('Importing');
		expect(statusDetail(r, undefined)).toBe('unpacking');
	});
});
