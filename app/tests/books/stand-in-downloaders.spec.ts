import { expect, test } from '@playwright/test';
import { existsSync, mkdirSync, readFileSync, rmSync, statSync, truncateSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { tmp } from '../helpers/data-folder.ts';
import { indexerKey, indexerPort, qbitPort, sabKey, sabPort } from '../fakes/index.mjs';

// The fake Downloaders with files on the disk, each through the app: a book's .torrent added by hand on Downloads
// (the app does not look for books yet), and a movie from a usenet Source that ends up in the Library.
const source = `http://127.0.0.1:${indexerPort}`;
const qbit = `http://127.0.0.1:${qbitPort}`;
const sab = `http://127.0.0.1:${sabPort}`;
const control = async (address: string, q: Record<string, string>) => {
	const r = await fetch(`${address}?${new URLSearchParams(q)}`);
	expect(r.ok, await r.clone().text()).toBe(true);
	return r.json();
};

test('qBittorrent takes a book the app sends, stops halfway, finishes and deletes its files', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	const content = join(tmp, 'content-observatory');
	const save = join(tmp, 'torrents');
	rmSync(save, { recursive: true, force: true });
	mkdirSync(content, { recursive: true });
	for (const n of ['01', '02', '03', '04']) writeFileSync(join(content, `The Drowned Observatory - Part ${n}.mp3`), `part ${n}`.padEnd(2000, '.'));
	writeFileSync(join(content, 'cover.jpg'), 'cover'.padEnd(500, '.'));

	const { hash, title } = (await control(`${source}/set`, { release: 'observatory-80', files: content })) as { hash: string; title: string };
	await control(`${qbit}/content`, { hash, from: content });
	await control(`${qbit}/set`, { save });
	const d = (await (await call('POST', '/downloaders', { name: 'Books qBittorrent', kind: 'qbittorrent', url: qbit, secret: ['e2e', 'any', 'key'].join('-'), category: 'books', allow_local_network: true })).json()) as { id: number };
	try {
		const torrent = Buffer.from(await (await fetch(`${source}/books/observatory-80.torrent`)).arrayBuffer());
		const { csrf } = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
		const sent = await page.request.post(`/api/v1/downloaders/${d.id}/torrents`, {
			headers: { 'X-CSRF-Token': csrf },
			multipart: { category: 'books', torrents: { name: 'book.torrent', mimeType: 'application/x-bittorrent', buffer: torrent } }
		});
		expect(await sent.json()).toMatchObject({ added: 1 });
		const state = async () => ((await control(`${qbit}/state`, {})) as { torrents: Record<string, unknown>[] }).torrents.find((t) => t.hash === hash);
		expect(await state()).toMatchObject({ name: title, category: 'books', save_path: save, state: 'downloading', progress: 0 });

		const part = (n: string) => join(save, title, `The Drowned Observatory - Part ${n}.mp3`);
		await control(`${qbit}/set`, { hash, write: '1', half: '1' });
		expect([statSync(part('01')).size, statSync(part('02')).size, existsSync(part('03'))]).toEqual([2000, 1000, false]);
		const files = async () => ((await (await call('GET', `/downloaders/${d.id}/items/${hash}/files`)).json()) as { files: { name: string; size: number; progress: number }[] }).files;
		await expect.poll(async () => (await files()).map((f) => f.progress)).toEqual([1, 0.5, 0, 0, 0]);

		await control(`${qbit}/set`, { hash, write: 'all' });
		await expect.poll(async () => (await files()).every((f) => f.progress === 1)).toBe(true);
		expect(readFileSync(part('04'))).toEqual(readFileSync(join(content, 'The Drowned Observatory - Part 04.mp3')));

		expect((await call('POST', `/downloaders/${d.id}/items/${hash}/remove`, { delete_files: true })).ok()).toBe(true);
		await expect.poll(() => existsSync(join(save, title))).toBe(false);
	} finally {
		await call('DELETE', `/downloaders/${d.id}`);
		await control(`${source}/set`, { release: 'observatory-80', files: '' });
	}
});

test('SABnzbd takes a movie from a usenet Source, and its finished files reach the Library', async ({ page }) => {
	test.setTimeout(120_000);
	await signIn(page, owner());
	const call = await api(page);
	const name = 'Quiet.Orchard.2022.1080p.WEB-DL.H264-HOLYARRS';
	// Large enough for the import's checks of a movie of 101 minutes; sparse, so quick to make.
	const movie = join(tmp, 'content-movie', `${name}.mkv`);
	mkdirSync(join(tmp, 'content-movie'), { recursive: true });
	writeFileSync(movie, '');
	truncateSync(movie, 400 << 20);
	await control(`${sab}/set`, { complete: join(tmp, 'usenet') });
	await control(`${sab}/content`, { job: name, from: movie });

	const s = (await (await call('POST', '/sources', { name: 'Usenet stand-in', format: 'newznab', url: `${source}/usenet/api`, api_key: indexerKey, allow_local_network: true })).json()) as { id: number };
	const d = (await (await call('POST', '/downloaders', { name: 'Books SABnzbd', kind: 'sabnzbd', url: sab, secret: sabKey, category: 'movies', path_map: [{ theirs: join(tmp, 'usenet'), ours: join(tmp, 'usenet') }], allow_local_network: true })).json()) as { id: number };
	try {
		const added = await call('POST', '/titles', { id: 'tmdb:900003', search_on_add: true, keep_up_to_date: true, follow: false });
		expect(added.ok(), await added.text()).toBe(true);
		const title = ((await added.json()) as { title: { id: number } }).title.id;
		const job = async () => ((await control(`${sab}/state`, {})) as { jobs: { name: string; category: string; storage: string }[] }).jobs.find((j) => j.name === name);
		await expect.poll(job, { timeout: 45_000 }).toMatchObject({ category: 'movies' });

		await control(`${sab}/set`, { job: name, progress: '0.5' });
		const progress = async () => ((await (await call('GET', '/downloads/view')).json()) as { downloads: { title_id?: number; progress?: number }[] }).downloads.find((x) => x.title_id === title)?.progress;
		await expect.poll(progress, { timeout: 30_000 }).toBeCloseTo(0.5, 1);

		await control(`${sab}/set`, { job: name, status: 'Completed' });
		expect((await job())?.storage).toBe(join(tmp, 'usenet', 'movies', name, `${name}.mkv`));
		const copies = async () => ((await (await call('GET', `/titles/${title}/copies`)).json()) as { files: unknown[] }).files.length;
		await expect.poll(copies, { timeout: 60_000 }).toBe(1);
		await call('POST', `/titles/${title}/delete`, { delete_files: true, never_add: false, apply: true });
	} finally {
		await call('DELETE', `/downloaders/${d.id}`);
		await call('DELETE', `/sources/${s.id}`);
	}
});
