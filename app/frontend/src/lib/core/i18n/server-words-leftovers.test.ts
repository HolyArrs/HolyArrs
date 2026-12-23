import { afterEach, describe, expect, it } from 'vitest';
import en from './messages/en/server-lines.json';
import { lang } from './i18n.svelte.ts';
import { serverWords } from './server-words.ts';

const start = { value: lang.value, words: lang.words };
afterEach(() => {
	lang.value = start.value;
	lang.words = start.words;
});

describe('the lines of the second Spanish audit (#2220)', () => {
	const spanish = () => {
		lang.value = 'es';
		lang.words = Object.fromEntries(Object.entries(en as Record<string, string>).map(([k, v]) => [k, `es:${v}`]));
	};

	it('knows parts, job kinds, the WeTrakr schedule, Source health and turned-down reasons', () => {
		spanish();
		for (const line of [
			'Core workers', 'Event hooks', 'Import and scan workers', 'Import from other apps worker', 'Library rescan worker', 'Media-server refresh',
			'Playback', 'Search and download workers', 'Subtitle plugin worker', 'Subtitle translation worker', 'subtitle search', 'Working.',
			'Asks for what is new on the WeTrakr watchlists of people who turned it on.', 'the files did not fill these episodes',
			'turned down: the files did not fill these episodes'
		]) expect(serverWords(line), line).toMatch(/^es:/);
		expect(serverWords('file is 1080p web, lower than the copy in place (1080p bluray)')).toMatch(/^es:file is /);
	});

	it('knows a resting Source, the update line, a genre row and the built-in indexers (#2637)', () => {
		spanish();
		for (const text of ['No answer in time. Check the address, and that no firewall is in the way.', 'HolyArrs could not reach it.', 'It asked HolyArrs to slow down.', "Blocked by the site's bot check. Reach this site through Jackett or Prowlarr."]) {
			expect(serverWords(`${text} HolyArrs tries again on its own.`)).toBe(`es:es:${text} HolyArrs tries again on its own.`);
			expect(serverWords(`Source Nyaa: ${text} HolyArrs tries again on its own.`)).toBe(`es:Source Nyaa: es:es:${text} HolyArrs tries again on its own.`);
		}
		expect(serverWords('HolyArrs 1.4.5 is out')).toBe('es:HolyArrs 1.4.5 is out');
		expect(serverWords('Just out in drama')).toBe('Es:Just out in es:drama');
		expect(serverWords('Just out in the cold')).toBe('Just out in the cold');
		expect(serverWords('A French public torrent site for films and shows.')).toMatch(/^es:/);
	});

	it('reads the whole could-not-be-placed line, and the trailer reader time', () => {
		spanish();
		expect(serverWords('The file for S02E15 could not be placed: The Blacklist (2013) by clean name and year; holds S02E15; a sample, not the full video (it plays 3 minutes).'))
			.not.toMatch(/The file for/);
		expect(serverWords('Trailer reader, last good lookup 14 Dec 21:49 UTC')).not.toContain('Dec 21');
	});
});
