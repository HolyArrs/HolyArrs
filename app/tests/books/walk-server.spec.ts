import { expect, test } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { setUpFresh } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { dataDir } from '../helpers/data-folder.ts';
import { walk } from '../helpers/walk.ts';

// The server of the books walk, on its own: every way to end and start the program keeps the same config folder.
const tmp = dataDir('walk');
const owner = { name: 'luis', password: `e2e-${Math.random().toString(36).slice(2)}-pw` };

test('the program is killed, restarted with other switches, restored and updated on one config folder', async ({ page }) => {
	test.setTimeout(300_000);
	await setUpFresh(page, owner, join(tmp, 'movies'));
	const call = await api(page);
	const books = join(tmp, 'books');
	mkdirSync(books, { recursive: true });
	const addBooks = async () => (await (await api(page))('POST', '/library-folders', { path: books, kind: 'book' })).status();
	expect(await addBooks()).toBe(201);
	const folders = async () => ((await (await call('GET', '/library-folders')).json()) as { library_folders: { path: string }[] }).library_folders.map((f) => f.path);

	expect((await walk.kill()).ended.at(-1)).toMatchObject({ code: null, signal: 'SIGKILL' });
	await expect(page.request.get('/readyz')).rejects.toThrow();
	await walk.start();
	expect(await folders()).toContain(books);

	expect(await walk.restart({ flags: '' })).toMatchObject({ running: true, flags: '', program: 'now' });
	expect((await walk.state()).ended.at(-1)).toMatchObject({ code: 0 });
	expect(await folders()).not.toContain(books);
	expect(await addBooks()).toBe(400);
	await walk.restart({ flags: 'books' });
	expect(await folders()).toContain(books);
	await expect(walk.start()).rejects.toThrow('it runs already');

	// A restore ends the program, which comes back by itself.
	const runs = (await walk.state()).ended.length;
	const { name } = (await (await (await api(page))('POST', '/backups')).json()) as { name: string };
	const zip = await (await call('GET', `/backups/${name}`)).body();
	const { csrf } = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
	const restored = await page.request.post('/api/v1/backups/restore', { headers: { 'X-CSRF-Token': csrf, 'Content-Type': 'application/octet-stream' }, data: zip });
	expect(restored.status(), await restored.text()).toBe(202);
	await expect.poll(async () => (await walk.state()).ended.slice(runs), { timeout: 60_000 }).toEqual([{ program: 'now', code: 75, signal: null }]);
	await expect.poll(async () => (await page.request.get('/readyz').catch(() => null))?.status(), { timeout: 60_000 }).toBe(200);
	expect(await folders()).toContain(books);

	// Another version on the same folder says its own number, makes its backup and keeps what is there.
	await walk.build({ name: 'next', version: '99.0.0' });
	await walk.restart({ program: 'next' });
	expect(await (await call('GET', '/app/about')).json()).toMatchObject({ version: '99.0.0' });
	const kinds = async () => ((await (await call('GET', '/backups')).json()) as { backups: { kind: string }[] }).backups.map((b) => b.kind);
	await expect.poll(kinds, { timeout: 30_000 }).toContain('update');
	expect(await folders()).toContain(books);
});
