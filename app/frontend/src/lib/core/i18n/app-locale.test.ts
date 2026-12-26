import { afterEach, describe, expect, it, vi } from 'vitest';
import { appLocale, lang, relativeLocale } from './i18n.svelte.ts';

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

	it('writes Sorani and Sindhi dates with the digits 0 to 9', () => {
		for (const code of ['ckb', 'sd'] as const) {
			lang.value = code;
			const shown = new Date(Date.UTC(2026, 10, 12)).toLocaleDateString(appLocale(), { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });
			expect(shown, code).toMatch(/2026/);
			expect(shown, code).toMatch(/12/);
		}
	});

	it('never shows "+3 d" where a browser has no words for it', () => {
		for (const code of ['ht', 'ckb', 'mg', 'gd', 'sd'] as const) {
			lang.value = code;
			for (const [n, unit] of [[3, 'day'], [-3, 'month'], [-1, 'year']] as const) expect(new Intl.RelativeTimeFormat(relativeLocale(), { numeric: 'always' }).format(n, unit), code).not.toMatch(/ [dmy]$/);
		}
	});

	it('uses a close language where the browser has no dates, as Chrome does', () => {
		vi.spyOn(Intl.DateTimeFormat, 'supportedLocalesOf').mockImplementation((l) => [l].flat().map(String).filter((x) => /^(en|fr|ur)/.test(x)));
		const near = (['ht', 'ckb', 'mg', 'gd', 'sd'] as const).map((code) => ((lang.value = code), appLocale()));
		vi.restoreAllMocks();
		expect(near).toEqual(['fr', 'en-GB', 'fr', 'en-GB', 'ur']);
	});
});
