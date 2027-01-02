import { expect, test } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { setUpFresh } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { dataDir } from '../helpers/data-folder.ts';
import { walk } from '../helpers/walk.ts';

// Walk G6 & J1-J3 on books-walk-server: backup -> delete books & follow -> restore -> restart,
// then switch books off -> verify /readarr 404 & hidden everywhere -> switch books back on.
const tmp = dataDir('walk');
const owner = { name: 'luis', password: `e2e-${Math.random().toString(36).slice(2)}-pw` };

test('books backup restore and switch-off round trip keep books, follows and naming intact', async ({ page }) => {
	test.setTimeout(300_000);
	const cfg = join(tmp, 'cfg-books-setup');
	mkdirSync(cfg, { recursive: true });
	await walk.restart({ config: cfg, flags: 'books', program: 'now' });

	await setUpFresh(page, owner, join(tmp, 'movies-setup'), { books: true });
	const call = await api(page);

	// Add books folder, add a book (both forms), follow its author, and customize book naming.
	const booksDir = join(tmp, 'books-setup-walk');
	mkdirSync(booksDir, { recursive: true });
	const lfRes = await call('POST', '/library-folders', { path: booksDir, kind: 'book', label: 'Books' });
	expect(lfRes.status(), await lfRes.text()).toBe(201);
	const { id: lfID } = (await lfRes.json()) as { id: number };

	const addRes = await call('POST', '/books', {
		id: 'holyarrs:bk-salt-lantern',
		library_folder_id: lfID,
		forms: [{ format: 'ebook' }, { format: 'audiobook' }]
	});
	expect(addRes.status(), await addRes.text()).toBe(201);
	const { title: { id: bookID } } = (await addRes.json()) as { title: { id: number } };

	const followRes = await call('PUT', '/books/authors/holyarrs:au-mara-ellwood/follow', {
		auto_add: true,
		formats: ['ebook', 'audiobook']
	});
	expect(followRes.status(), await followRes.text()).toBe(200);

	const namingRes = await call('PUT', '/settings/naming', { book_folder_pattern: '{book_title} ({year}) - {author}' });
	expect(namingRes.status(), await namingRes.text()).toBe(200);

	// Walk G6: make a backup, delete book + unfollow author + change naming, restore, verify everything is back.
	const { name: backupName } = (await (await call('POST', '/backups')).json()) as { name: string };
	const zip = await (await call('GET', `/backups/${backupName}`)).body();

	expect((await call('POST', `/titles/${bookID}/delete`, { delete_files: false, apply: true })).status()).toBe(200);
	expect((await call('DELETE', '/books/authors/holyarrs:au-mara-ellwood/follow')).status()).toBe(200);
	expect((await call('PUT', '/settings/naming', { book_folder_pattern: '{book_title}' })).status()).toBe(200);

	const beforeTitles = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number }[] };
	expect(beforeTitles.titles.some((b) => b.id === bookID)).toBe(false);

	const runs = (await walk.state()).ended.length;
	const { csrf } = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
	const restored = await page.request.post('/api/v1/backups/restore', {
		headers: { 'X-CSRF-Token': csrf, 'Content-Type': 'application/octet-stream' },
		data: zip
	});
	expect(restored.status(), await restored.text()).toBe(202);
	await expect.poll(async () => (await walk.state()).ended.slice(runs), { timeout: 60_000 }).toEqual([{ program: 'now', code: 75, signal: null }]);
	await expect.poll(async () => (await page.request.get('/readyz').catch(() => null))?.status(), { timeout: 60_000 }).toBe(200);

	const afterTitles = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	expect(afterTitles.titles.some((b) => b.name === 'The Salt Lantern')).toBe(true);
	const afterFollow = (await (await call('GET', '/books/authors/holyarrs:au-mara-ellwood/follow')).json()) as { following: boolean };
	expect(afterFollow.following).toBe(true);
	const afterNaming = (await (await call('GET', '/settings/naming')).json()) as { naming: { book_folder_pattern: string } };
	expect(afterNaming.naming.book_folder_pattern).toBe('{book_title} ({year}) - {author}');

	// Walk J1-J3: restart with switch OFF -> books hidden & /readarr 404 -> restart ON -> data intact.
	await walk.restart({ config: cfg, flags: '', program: 'now' });
	expect((await page.request.get('/readarr/api/v1/system/status')).status()).toBe(404);
	expect(await (await call('GET', '/parts')).text()).not.toContain('books');
	expect(await (await call('GET', '/library/stats')).text()).not.toContain('books');
	expect((await call('POST', '/migrate/probe', { kind: 'readarr', url: 'http://127.0.0.1:8787', key: 'k' })).status()).toBe(400);

	await walk.restart({ config: cfg, flags: 'books', program: 'now' });
	const backTitles = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	expect(backTitles.titles.some((b) => b.name === 'The Salt Lantern')).toBe(true);
});
