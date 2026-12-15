import { afterEach, describe, expect, it } from 'vitest';
import en from './messages/en/server-lines.json';
import { lang } from './i18n.svelte.ts';
import { serverWords } from './server-words.ts';
import { pinned } from '../../alerts/attention-alerts.ts';
import { checkName } from '../../health/checks.ts';

const start = { value: lang.value, words: lang.words };
afterEach(() => {
	lang.value = start.value;
	lang.words = start.words;
});

describe('feed monitoring warnings', () => {
	const message = 'No turned-on Source watches its newest list, so new releases are found only by searches';
	const status = `Sources: ${message}`;

	it('shows the same setting and advice for stored messages and Settings status in English', () => {
		expect(serverWords(message)).toContain('Turn on RSS monitoring');
		expect(serverWords(status)).toBe(`Indexers: ${serverWords(message)}`);
	});

	it('uses the Indexers label only for the feed warning, even when the bell splits it', () => {
		lang.value = 'de';
		lang.words = {
			'health.groups.sources': 'Indexer',
			'health.check.feed': 'Aktiviere die {setting}.',
			'settings.sources.newest': 'RSS-Überwachung',
			'server.migrate.sources': 'Quellen'
		};
		const body = 'Aktiviere die RSS-Überwachung.';
		expect(serverWords(message)).toBe(body);
		expect(serverWords(status)).toBe(`Indexer: ${body}`);
		expect(serverWords('Sources')).toBe('Quellen');
		const href = '/settings/sources';
		const [feed, other] = pinned([status, 'Sources: Other warning'].map((text) => ({ text, href, group: 'copies', severity: 'warning' })), [{ href, label: 'Indexer' }]);
		expect(feed).toMatchObject({ title: 'Indexer', body });
		expect(other).toMatchObject({ title: 'Sources', body: 'Other warning' });
	});
});

describe('the lines of the Spanish audit (#2053)', () => {
	it('knows the schedule, part and import lines, and reasons sent as one line', () => {
		lang.value = 'es';
		lang.words = Object.fromEntries(Object.entries(en as Record<string, string>).map(([k, v]) => [k, `es:${v}`]));
		for (const line of ['Stranded imports', 'Music is off.', 'Removes deleted files whose keep time is over.', 'Trailer reader, last good lookup 2 Jan 15:04 UTC', 'before updating from 1.0.0 to 1.1.0', 'holds S02E15']) expect(serverWords(line)).toMatch(/^es:/);
		expect(serverWords('Heat (1995) by clean name and year; holds S02E15')).toBe('es:Heat (1995) by clean name and year; es:holds S02E15');
		expect(serverWords('Heat (1995) by clean name and year; something else')).toContain('something else');
	});

	it('names a missing Downloader and never doubles a fixed subject', () => {
		expect(checkName('no_downloader', 'torrent')).toEqual({ label: 'Torrent Downloader', subject: '' });
		expect(checkName('backups', 'Backups').subject).toBe('');
		expect(checkName('source', 'Nyaa').subject).toBe('Nyaa');
	});
});
