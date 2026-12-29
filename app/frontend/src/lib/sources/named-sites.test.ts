import { describe, expect, it } from 'vitest';
import { emptyForm, formBody, freeleechKnown, keySiteOf, pickSite, switchFormat } from './api.ts';
import { siteList, type BuiltInSite } from './site-list.svelte.ts';

const named = (uses: 'newznab' | 'unit3d'): BuiltInSite => ({ id: `n-${uses}`, name: uses, url: 'https://named.test', private: true, sign_in: 'key', uses, kinds: ['movie'], gap_ms: 1000, per_hour: 60, timeout_ms: 5000 });

describe('named sites', () => {
	it('a Newznab one is Usenet with no torrent fields; a UNIT3D one is a torrent that knows freeleech', () => {
		siteList.sites = [named('newznab'), named('unit3d')];
		const f = emptyForm();
		f.format = 'site';
		f.seed_ratio = 2;
		pickSite(f, 'n-newznab');
		expect([formBody(f).protocol, formBody(f).min_seeders, (formBody(f).limits as Record<string, unknown>).seed_goal, freeleechKnown(f)]).toEqual(['usenet', 0, {}, false]);
		pickSite(f, 'n-unit3d');
		expect([formBody(f).protocol, freeleechKnown(f)]).toEqual(['torrent', true]);
		siteList.sites = null;
	});

	it('the kind of download follows the kind of feed, there and back', () => {
		siteList.sites = [named('newznab')];
		const f = emptyForm();
		switchFormat(f, 'site');
		pickSite(f, 'n-newznab');
		const seen = [f.protocol];
		for (const to of ['torznab', 'site'] as const) {
			switchFormat(f, to);
			seen.push(f.protocol);
		}
		expect(seen).toEqual(['usenet', 'torrent', 'usenet']);
		siteList.sites = null;
	});

	it('a key typed for one site is not carried to another one', () => {
		siteList.sites = [named('newznab'), { ...named('unit3d'), sign_in: 'none' }];
		const f = emptyForm();
		f.format = 'site';
		pickSite(f, 'n-newznab');
		f.api_key = 'mine';
		pickSite(f, 'n-newznab');
		expect(f.api_key).toBe('mine');
		pickSite(f, 'n-unit3d');
		expect(formBody(f).api_key).toBe('');
		siteList.sites = null;
	});

	it('a feed typed by hand after picking a site has none of that site\'s words', () => {
		siteList.sites = [named('unit3d')];
		const f = emptyForm();
		switchFormat(f, 'site');
		pickSite(f, 'n-unit3d');
		expect(keySiteOf(f)?.id).toBe('n-unit3d');
		switchFormat(f, 'rss');
		expect(keySiteOf(f)).toBeUndefined();
		expect(keySiteOf({ ...f, named_site: 'n-unit3d' })?.id).toBe('n-unit3d');
		siteList.sites = null;
	});
});
