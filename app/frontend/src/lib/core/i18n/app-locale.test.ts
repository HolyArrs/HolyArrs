import { afterEach, describe, expect, it } from 'vitest';
import { appLocale, joined, lang, relativeLocale } from './i18n.svelte.ts';

describe('appLocale', () => {
	afterEach(() => {
		lang.value = 'en';
	});

	it('gives Thai dates the Gregorian year, not the Buddhist one', () => {
		lang.value = 'th' as typeof lang.value;
		const tag = appLocale();
		expect(tag).toBe('th-TH-u-ca-gregory');
		const shown = new Date(Date.UTC(2026, 10, 12)).toLocaleDateString(tag, { year: 'numeric', timeZone: 'UTC' });
		expect(shown).toContain('2026');
		expect(shown).not.toContain('2569');
	});

	it('leaves other languages as plain tags', () => {
		lang.value = 'de' as typeof lang.value;
		expect(appLocale()).toBe('de');
	});

	it('joins names the way the language does, with its own words where Chrome has none', () => {
		expect(joined(['Sonarr', 'Radarr', 'Plex'])).toBe('Sonarr, Radarr, and Plex');
		lang.value = 'de';
		expect(joined(['Sonarr', 'Radarr'])).toBe('Sonarr und Radarr');
		lang.value = 'yo'; // no pack here: the English words, never those of another language
		expect(joined(['Sonarr'])).toBe('Sonarr');
		expect(joined(['Sonarr', 'Radarr', 'Plex'])).toBe('Sonarr, Radarr and Plex');
		expect(joined(['Sonarr', 'Radarr'], 'disjunction')).toBe('Sonarr or Radarr');
	});

	it('never shows "-3 m" where a browser has no words for it', () => {
		for (const code of ['ha', 'ig', 'so', 'xh', 'yo'] as const) {
			lang.value = code;
			for (const [n, unit] of [[3, 'day'], [-3, 'month'], [-1, 'year']] as const) expect(new Intl.RelativeTimeFormat(relativeLocale(), { numeric: 'always' }).format(n, unit), code).not.toMatch(/ [dmy]$/);
		}
	});
});
