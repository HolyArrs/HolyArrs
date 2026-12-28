import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import { lang } from '#lib/core/i18n/i18n.svelte.ts';
import DecisionPanel from './DecisionPanel.svelte';
import type { Decision } from '../core/types.ts';

const base: Decision = { slot_id: 1, title_id: 2, title: 'The Dark Knight', year: 2008, kind: 'movie', version: 'Main', versions: 1, why: 'conflict', reason: 'The new edition differs from the copy in place.', has_copy: true, since: new Date().toISOString() } as Decision;

// #1938: a card that waits on arrived files shows both sides in one glance.
describe('Needs a decision compares the copies', () => {
	it('shows the copy on disk beside the download', () => {
		const d = {
			...base,
			copy: { name: 'The.Dark.Knight.2008.IMAX.mkv', size: 35561900680, runtime: 152, read: { resolution: 2160, source: 'bluray', hdr: ['dv'], channels: '5.1', edition: ['IMAX'], group: 'E' } },
			incoming: { name: 'The.Dark.Knight.2008.1080p.WEB-DL-GRP', size: 8e9, read: { resolution: 1080, source: 'web_dl', group: 'GRP' } }
		};
		const { body } = render(DecisionPanel, { props: { items: [d] } });
		expect(body).toContain('data-testid="decision-compare"');
		expect(body).toContain('On disk');
		expect(body).toContain('Downloaded');
		expect(body).toMatch(/33 GB · 4K · BluRay · Dolby Vision · 5\.1 · IMAX · 152m · -E/);
		expect(body).toMatch(/7\.5 GB · 1080p · WEB-DL · -GRP/);
		expect(body).not.toMatch(/cmp-meta[^>]*>\s*·/); // no line starts with a dot
	});
	it('shows nothing to compare when nothing arrived', () => {
		const { body } = render(DecisionPanel, { props: { items: [{ ...base, why: 'ran_out', has_copy: false }] } });
		expect(body).not.toContain('decision-compare');
	});
	it('shows only the download when there is no copy', () => {
		const { body } = render(DecisionPanel, { props: { items: [{ ...base, has_copy: false, incoming: { name: 'x', size: 1024 } }] } });
		expect(body).toContain('Downloaded');
		expect(body).not.toContain('On disk');
	});
});

describe('Why a Release was not sent', () => {
	const paused = 'This earlier torrent is still paused in qBittorrent. Resume it there and try again, or choose another Release.';
	function panel(reason: string) {
		const { body } = render(DecisionPanel, { props: { items: [{ ...base, why: 'not_sent', reason, has_copy: false }] } });
		return { body, why: body.split('data-testid="decision-why-box"')[1]?.split('</div>')[0] };
	}
	it('explains a paused retry without blaming tags or exhausted Releases', () => {
		const { body, why } = panel(paused);
		expect(why).toContain(paused);
		expect(body).not.toContain('check the tags');
		expect(body).not.toContain('ran out of Releases');
	});
	it('keeps translated tag guidance when only the pause has a translated detail', () => {
		const { value, words } = lang;
		try {
			lang.value = 'de';
			lang.words = { ...words, 'downloads.why.notSent': 'Tags prüfen.', 'server.downloads.this-earlier-torrent-is-still-paused': 'Torrent pausiert.' };
			expect(panel(paused).why).toContain('Torrent pausiert.');
			const reason = "Not sent: No Downloader takes the title's tags.";
			const { body, why } = panel(reason);
			expect(body).toContain(reason);
			expect(why).toContain('Tags prüfen.');
			expect(panel('').why).toContain('Tags prüfen.');
		} finally {
			lang.value = value;
			lang.words = words;
		}
	});
});

// #3103: the path pair is added in Settings first, so that link leads on a movie, an episode and an album.
describe('A download in a folder HolyArrs does not read', () => {
	const reason = "HolyArrs doesn't read the folder this download is saved in: /data/media/music; add a path pair for it or for a folder above it in Settings › Downloaders, or press Test there, then import again.";
	const buttons = (html: string) => [...html.matchAll(/<(a|button)[^>]*class="ui-btn (primary|secondary)[^>]*>([\s\S]*?)<\/\1>/g)].map((m) => `${m[2]}: ${m[3].replace(/<[^>]*>/g, '').trim()}`);
	it('names the folder and leads to the Downloaders, with Import again beside it', () => {
		const { body } = render(DecisionPanel, { props: { items: [{ ...base, download_id: 7, reason, has_copy: false }] } });
		expect(body.split('data-testid="decision-reason"')[1]).toContain('/data/media/music');
		expect(body).toMatch(/href="[^"]*\/settings\/downloaders"/);
		expect(buttons(body)).toEqual(['primary: Open Downloaders', 'secondary: Import again']);
	});
	it('does the same on the card of a whole album', () => {
		const track = { ...base, kind: 'artist', album: 'First Light', download_id: 7, reason, has_copy: false, pack_slot_ids: [1, 2] } as Decision;
		const { body } = render(DecisionPanel, { props: { items: [track, { ...track, slot_id: 2 }] } });
		const head = body.split('data-testid="decision-pack"')[1]?.split('class="subs')[0] ?? '';
		expect(buttons(head)).toEqual(['primary: Open Downloaders', 'secondary: Import again']);
	});
});
