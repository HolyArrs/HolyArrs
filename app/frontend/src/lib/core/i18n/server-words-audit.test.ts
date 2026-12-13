import { afterEach, describe, expect, it } from 'vitest';
import en from './messages/en/server-lines.json';
import { lang } from './i18n.svelte.ts';
import { serverWords } from './server-words.ts';
import { checkName } from '../../health/checks.ts';

const start = { value: lang.value, words: lang.words };
afterEach(() => {
	lang.value = start.value;
	lang.words = start.words;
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
