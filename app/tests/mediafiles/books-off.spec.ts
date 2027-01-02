import { expect, test } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { ensureInLibrary, openLibraryTab, openOwnTab, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { tmp } from '../helpers/data-folder.ts';

// Books are held back: without their switch no folder screen names them and no books folder can be added.
test('without the books switch nothing of books shows on the folder screens', async ({ page }) => {
	await signIn(page, owner());
	await page.goto('/settings/library-folders');
	await expect(page.locator('.fl-group').first()).toBeVisible();
	await page.getByRole('button', { name: 'Add a folder' }).click();
	await expect(page.getByLabel('Holds').getByRole('option')).toHaveText(['Movies', 'Shows', 'Music']);
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/settings/libraries');
	await expect(page.getByTestId('library-card').first()).toBeVisible();
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/settings/naming');
	await expect(page.getByTestId('naming-example')).toBeVisible();
	await expect(page.getByTestId('book-naming')).toHaveCount(0);
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook|narrat/i);
	const naming = await (await (await api(page))('GET', '/settings/naming')).json() as { example_books?: unknown; words: Record<string, string> };
	expect(naming.example_books).toBeUndefined();
	expect(naming.words.book_title).toBeUndefined();
	expect(naming.words.narrator).toBeUndefined();

	await page.goto('/settings/sources');
	await expect(page.getByTestId('source-limits')).toBeVisible();
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);
	const badSrc = await (await api(page))('POST', '/sources', { name: 'No books', format: 'torznab', url: 'https://example.invalid/api', kinds: ['book'] });
	expect(badSrc.status()).toBe(400);
	expect(await badSrc.text()).not.toContain('book');

	await page.goto('/settings/pick-rules');
	await expect(page.getByTestId('pick-rule').first()).toBeVisible();
	await expect(page.locator('body')).not.toContainText(/\bebooks?\b|audiobook/i);
	const prList = await (await (await api(page))('GET', '/pick-rules')).json() as { pick_rules: { name: string; kinds: string[] }[] };
	expect(prList.pick_rules.some((r) => r.kinds.includes('ebook') || r.kinds.includes('audiobook'))).toBe(false);
	await page.goto('/settings/pick-rules/new');
	await expect(page.locator('#pr-kinds')).toBeVisible();
	await expect(page.locator('#pr-kinds')).not.toContainText(/ebook|audiobook/i);

	await page.goto('/settings/downloaders');
	await page.getByRole('button', { name: 'Add a Downloader' }).click();
	await expect(page.locator('#dl-cat-books')).toHaveCount(0);
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/downloads/history');
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/settings/requests');
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/requests');
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/explore');
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);

	await page.goto('/calendar');
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);
	const calOff = await (await api(page))('GET', '/calendar?titles=books');
	expect(calOff.status()).toBe(400);
	const icsOff = await (await (await api(page))('GET', '/calendar.ics')).text();
	expect(icsOff).not.toMatch(/\(Ebook\)|\(Audiobook\)/);

	for (const p of ['/books/search?q=Salt', '/explore/books', '/books/details/bk-salt-lantern', '/books/authors/holyarrs:au-mara-ellwood/follow', '/books/series/holyarrs:se-tidewater-lamps/follow', '/artwork/openlibrary/b/77001']) {
		const res = await (await api(page))('GET', p);
		expect(res.status(), p).toBe(404);
	}

	// PR 10: Open Library and books stay hidden in Settings > Metadata while the books switch is off.
	const metaOff = await (await (await api(page))('GET', '/settings/metadata')).json() as { sources: { id: string }[]; hosts: string[] };
	expect(metaOff.sources.some((s) => s.id === 'books')).toBe(false);
	expect(metaOff.hosts.some((h) => h.includes('openlibrary.org'))).toBe(false);
	await page.goto('/settings/tmdb');
	await expect(page.getByTestId('books-own-note')).toHaveCount(0);
	await expect(page.locator('body')).not.toContainText(/open library|openlibrary\.org/i);

	// PR 9: /readarr is 404, Readarr/LazyLibrarian move apps refused, and Parts/Search/Cleanup/Stats/API Keys hide books.
	expect((await page.request.get('/readarr/api/v1/system/status')).status()).toBe(404);
	expect((await (await api(page))('POST', '/migrate/probe', { kind: 'readarr', url: 'http://127.0.0.1:8787', key: 'k' })).status()).toBe(400);
	expect((await (await api(page))('POST', '/migrate/probe', { kind: 'lazylibrarian', url: 'http://127.0.0.1:5299', key: 'k' })).status()).toBe(400);
	expect(await (await (await api(page))('GET', '/library/stats')).text()).not.toContain('"books"');

	for (const route of ['/settings/parts', '/settings/search', '/settings/api', '/settings/cleanup', '/library/stats']) {
		await page.goto(route);
		await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook|readarr|lazylibrarian/i);
	}
	await page.goto('/settings/move');
	await page.getByRole('button', { name: 'Add an app' }).click();
	await expect(page.locator('body')).not.toContainText(/readarr|lazylibrarian/i);

	const path = join(tmp, 'books-off');
	mkdirSync(path, { recursive: true });
	const r = await (await api(page))('POST', '/library-folders', { path, kind: 'book' });
	expect(r.status()).toBe(400);
	expect(await r.text()).not.toContain('book');
});

// The Library knows no books either: not in the side panel, not on the phone's switch, and a link to them opens Movies.
for (const [name, width] of [['desktop', 1280], ['phone', 390]] as const) {
	test(`without the books switch the Library has no books, ${name}`, async ({ browser }) => {
		const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
		await signIn(page, owner());
		const asked: string[] = [];
		page.on('request', (r) => { if (/kind=book/.test(r.url()) && r.url().includes('/api/')) asked.push(r.url()); });
		await page.goto('/library?kind=book&group=author&forms=both');
		await expect(page).toHaveURL(/kind=movie/);
		await expect(page).toHaveTitle(/^Movies/);
		if (name === 'phone') await expect(page.getByTestId('library-kind').getByRole('radio')).toHaveCount(3);
		else await expect(page.getByRole('navigation').getByRole('link', { name: 'Music' }).first()).toBeVisible();
		await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook/i);
		await page.getByRole('button', { name: /^Sort( &|)/ }).first().click();
		await expect(page.getByRole('region', { name: 'Filter' })).toBeVisible();
		await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook|group by (series|author)/i);
		expect(asked).toEqual([]);

		// Books opened while the switch was on are forgotten.
		await page.evaluate(() => localStorage.setItem('holyarrs.library-last-kind', 'book'));
		await page.goto('/library');
		await expect(page).toHaveURL(/kind=movie/);
		const call = await api(page);
		expect(await (await call('GET', '/parts')).text()).not.toContain('book');
		expect((await call('GET', '/titles?grid=1&kind=book')).status()).toBe(400);
		await page.context().close();
	});
}

// The page of a movie shares its parts with the page of a book, and shows none of a book's.
test('without the books switch a movie page is as before and the routes of books answer nothing', async ({ browser }) => {
	test.setTimeout(120_000);
	await ensureInLibrary(browser, 'imdb:tt9000030', 'Quiet Orchard');
	const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
	await signIn(page, owner());
	const call = await api(page);
	const { titles } = (await (await call('GET', '/titles?grid=1&kind=movie')).json()) as { titles: { id: number; name: string }[] };
	const id = titles.find((t) => t.name === 'Quiet Orchard')!.id;
	const asked: string[] = [];
	page.on('request', (r) => { if (/\/api\/.*\/books?\b/.test(r.url())) asked.push(r.url()); });
	await page.goto(`/library/${id}`);
	await expect(page.getByTestId('own-tabs').getByRole('tab')).toHaveCount(4);
	await openLibraryTab(page);
	await expect(page.getByTestId('lib-pane').getByRole('button', { name: 'Pick a copy' })).toBeVisible();
	await openOwnTab(page, 'Settings');
	const settings = page.getByTestId('settings-pane');
	for (const row of ['quality-row', 'subtitles-row']) await expect(settings.getByTestId(row)).toBeVisible();
	await expect(page.locator('body')).not.toContainText(/\bbooks?\b|audiobook|narrat/i);
	await settings.getByRole('button', { name: 'Delete movie' }).click();
	await expect(page.getByTestId('delete-sheet').getByRole('switch')).toHaveCount(2);
	expect(asked).toEqual([]);
	for (const path of [`/titles/${id}/book`, `/titles/${id}/book/shelves`, '/books/lookup?term=lamp', '/books/authors/1', '/books/authors/holyarrs:au-mara-ellwood', '/books/series/holyarrs:se-tidewater-lamps']) {
		const r = await call('GET', path);
		expect(r.status(), path).toBe(404);
		expect(await r.text()).not.toMatch(/book/i);
	}
	// Their pages are as unknown as an address nobody made up yet, and ask for nothing.
	await page.goto('/library/collections/nothing/here');
	const unknown = await page.getByRole('heading', { level: 1 }).innerText();
	for (const path of ['/library/authors/1', '/library/bookseries/holyarrs:se-tidewater-lamps']) {
		await page.goto(path);
		await expect(page.getByRole('heading', { level: 1 }), path).toHaveText(unknown);
		await expect(page.locator('main')).not.toContainText(/book|author|series/i);
	}
	expect(asked).toEqual([]);
	await page.context().close();
});
