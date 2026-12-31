import { expect, test, type Browser, type Page } from '@playwright/test';
import { mkdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { libraryStatus, libraryView, noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { bringInBooks, filesIn } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';

// The Library's Books with the switch on. Run with tests/setups/books.config.ts; books-off.spec.ts is the other half.
// The books come from the metadata stand-in through the real API, and the files of some are brought in from a folder.
// Only the error and the slow answer are made up.
test.describe.configure({ mode: 'default' });

const both = [{ format: 'ebook' }, { format: 'audiobook' }];
const long = /The Long Watch: Being a Full/;
const wanted: [string, { format: string }[]][] = [
	['bk-salt-lantern', both], ['bk-ferrymans-ledger', [both[0]]], ['bk-drowned-observatory', both], ['bk-glass-harbour', both], ['bk-quiet-sea', both], ['bk-night-trains', [both[1]]],
	['bk-orchard-wall', [both[0]]], ['bk-long-watch', both], ['bk-either-or', [both[0]]], ['bk-small-storms', [both[1]]], ['bk-night-market', [both[0]]], ['bk-moon-well', [both[0]]]
];
/** The folders of the made-up files, with the book each is. */
const shelf = {
	'Mara Ellwood/The Salt Lantern': 'bk-salt-lantern', 'Mara Ellwood/The Drowned Observatory': 'bk-drowned-observatory', "Mara Ellwood/The Ferryman's Ledger": 'bk-ferrymans-ledger',
	'Tobias Renn/Cartographers of the Quiet Sea': 'bk-quiet-sea', 'Tobias Renn/Night Trains, Short Nights': 'bk-night-trains', 'The Lighthouse Keeper of the Night Market': 'bk-night-market'
};

const sizes = { desktop: { width: 1440, height: 1000 }, phone: { width: 390, height: 844 } } as const;
type Look = { size: keyof typeof sizes; scheme: 'dark' | 'light' };
const looks: Look[] = [{ size: 'desktop', scheme: 'dark' }, { size: 'desktop', scheme: 'light' }, { size: 'phone', scheme: 'dark' }, { size: 'phone', scheme: 'light' }];

async function open(browser: Browser, { size, scheme }: Look = looks[0]) {
	const ctx = await browser.newContext({ viewport: sizes[size], colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

// SHOTS names a folder for a picture of every state.
async function look(page: Page, l: Look, name: string) {
	if (l.size === 'phone') await noSidewaysScroll(page);
	await axe(page, `${name}, ${l.size}, ${l.scheme}`);
	if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `${name}-${l.size}-${l.scheme}.png`), animations: 'disabled' });
}

const rows = (page: Page) => page.getByTestId('library-row');
const names = (page: Page) => rows(page).locator('a[dir="auto"]').allTextContents();
const sortFilter = (page: Page) => page.getByRole('button', { name: /^Sort( &|)/ }).first();

for (const l of looks)
	test(`no books, loading and an error, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		const page = await open(browser, l);
		if (l.size === 'desktop') await page.getByRole('navigation').getByRole('link', { name: 'Books' }).first().click();
		else {
			await page.goto('/library?kind=movie');
			await page.getByTestId('library-kind').getByRole('radio', { name: 'Books' }).click();
		}
		await expect(page).toHaveURL(/kind=book/);
		await expect(page).toHaveTitle(/^Books/);
		await expect(page.getByRole('heading', { name: 'No books yet' })).toBeVisible();
		await expect(page.locator('main').getByRole('link', { name: 'Folders' })).toHaveAttribute('href', '/settings/library-folders');
		await look(page, l, 'empty');

		let answer = () => {};
		const held = new Promise<void>((r) => (answer = r));
		await page.route(/\/api\/v1\/titles\?grid=1&kind=book/, async (route) => {
			await held;
			await route.fulfill({ status: 500, json: { error: 'the database is busy' } });
		});
		await page.reload();
		await expect(page.getByRole('progressbar', { name: 'Loading the Library' })).toBeVisible();
		await look(page, l, 'loading');
		answer();
		await expect(page.getByRole('alert').getByRole('button', { name: 'Try again' })).toBeVisible();
		await look(page, l, 'error');
		await page.unroute(/\/api\/v1\/titles\?grid=1&kind=book/);
		await page.getByRole('button', { name: 'Try again' }).click();
		await expect(page.getByRole('heading', { name: 'No books yet' })).toBeVisible();
		await page.context().close();
	});

test('add the books', async ({ browser }) => {
	test.setTimeout(120_000);
	const page = await open(browser);
	const call = await api(page);
	const path = join(tmp, 'books-library');
	mkdirSync(path, { recursive: true });
	expect((await call('POST', '/library-folders', { path, kind: 'book' })).status()).toBe(201);
	for (const [id, forms] of wanted) {
		const r = await call('POST', '/books', { id: `holyarrs:${id}`, forms });
		expect(r.status(), `${id}: ${await r.text()}`).toBe(201);
	}
	await bringInBooks(call, path, 'shelf', shelf);
	// A book's size is that of all its files, also of the 38 parts.
	const { titles } = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { name: string; size_bytes: number }[] };
	for (const [folder, name] of [['Mara Ellwood/The Salt Lantern', 'The Salt Lantern'], ['Mara Ellwood/The Drowned Observatory', 'The Drowned Observatory']])
		expect(titles.find((t) => t.name === name)?.size_bytes, name).toBe(filesIn(join(path, folder)).reduce((n, f) => n + statSync(f).size, 0));
	await page.context().close();
});

for (const l of looks)
	test(`posters, rows, groups and the panel, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(120_000);
		const page = await open(browser, l);
		await page.goto('/library?kind=book&layout=posters&sort=name');
		const card = (name: string | RegExp) => page.getByTestId('library-card').filter({ hasText: name });
		await expect(card('The Drowned Observatory').getByTestId('poster-author')).toHaveText('Mara Ellwood');
		await expect(card('The Drowned Observatory').getByRole('link', { name: 'The Drowned Observatory, Mara Ellwood, 2018, Ebook missing, Audiobook in library' })).toHaveCount(1);
		await expect(card('The Drowned Observatory').getByTestId('book-forms').locator('i')).toHaveCount(2);
		await expect(card('The Glass Harbour').getByRole('link', { name: /Ebook upcoming, Audiobook upcoming/ })).toHaveCount(1);
		await expect(card(long).getByTestId('poster-author')).toContainText('Maximiliana Featherstonehaugh-Achterberg');
		await look(page, l, 'posters');
		// Four kinds fit the one row of a small phone too.
		if (l.size === 'phone')
			for (const width of [320, 360, 375, 390]) {
				await page.setViewportSize({ width, height: 844 });
				const last = (await page.getByRole('button', { name: 'More actions' }).last().boundingBox())!;
				expect(last.x + last.width, `${width}px`).toBeLessThanOrEqual(width - 15);
				await noSidewaysScroll(page);
			}
		await card(long).scrollIntoViewIfNeeded();
		if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `posters-long-names-${l.size}-${l.scheme}.png`), animations: 'disabled' });

		await page.goto('/library?kind=book&layout=rows&sort=name');
		await expect(rows(page)).toHaveCount(wanted.length);
		await look(page, l, 'rows');
		if (l.size === 'phone') await expect(rows(page).filter({ hasText: 'The Drowned Observatory' })).toContainText('Ebook missing · Ebook, Audiobook');
		await page.goto('/library?kind=book&layout=rows&group=series&sort=bookset');
		await expect(page.getByRole('heading', { name: 'The Tidewater Lamps' })).toBeVisible();
		await look(page, l, 'rows-by-series');
		await page.goto('/library?kind=book&layout=rows&group=author&sort=name');
		await expect(page.getByRole('heading', { name: 'Tobias Renn' })).toBeVisible();
		await look(page, l, 'rows-by-author');
		for (const view of ['table', 'overview']) {
			await page.goto(`/library?kind=book&layout=${view}&sort=name`);
			await expect(rows(page).first()).toBeVisible();
			await look(page, l, view === 'table' ? 'banners' : view);
		}
		await page.goto('/library?kind=book&layout=posters&q=nothing-like-it');
		await expect(page.getByText('Nothing for “nothing-like-it”').or(page.getByText(/nothing-like-it/)).first()).toBeVisible();
		await look(page, l, 'no-match');

		await page.goto('/library?kind=book&layout=posters');
		await expect(card('The Salt Lantern')).toHaveCount(1);
		await sortFilter(page).click();
		await expect(page.getByTestId('forms-filter').getByRole('button', { name: /^Ebook and audiobook/ })).toContainText('1');
		await expect(page.getByTestId('author-filter').getByRole('button', { name: /^Tobias Renn/ })).toContainText('2');
		// An ebook beside an audiobook is no second copy to filter by; In library as covers it.
		await expect(page.getByRole('button', { name: /^More than one copy/ })).toHaveCount(0);
		await look(page, l, 'sort-filter');
		if (l.size === 'phone' && process.env.SHOTS) {
			await page.getByTestId('author-filter').scrollIntoViewIfNeeded();
			await page.screenshot({ path: join(process.env.SHOTS, `sort-filter-authors-${l.size}-${l.scheme}.png`), animations: 'disabled' });
		}
		await page.keyboard.press('Escape');
		await page.goto('/library?kind=book&layout=rows&forms=ebook&author=0&q=tidewater&sort=bookset');
		await expect(rows(page)).toHaveCount(2);
		await look(page, l, 'search-and-filter');
		if (l.size === 'desktop') {
			await page.getByRole('button', { name: 'Columns' }).click();
			await expect(page.getByRole('checkbox', { name: 'Narrator' })).toBeVisible();
			if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `columns-${l.size}-${l.scheme}.png`), animations: 'disabled' });
		}
		await page.context().close();
	});

test('filter, sort, group, search and columns', async ({ browser }) => {
	test.setTimeout(120_000);
	const page = await open(browser);
	await page.goto('/library?kind=book&layout=rows&sort=name');
	await expect(rows(page)).toHaveCount(12);
	await expect(page.locator('main')).toContainText('12 books');

	// One form missing counts as Missing and as In library.
	const observatory = rows(page).filter({ hasText: 'The Drowned Observatory' });
	await libraryStatus(page, 'missing');
	await expect(observatory.getByTestId('library-status')).toHaveText('Ebook missing');
	await expect(page.getByTestId('search-all-missing')).toHaveCount(0);
	await libraryStatus(page, 'have');
	await expect(observatory).toHaveCount(1);
	await expect(rows(page)).toHaveCount(6);
	await sortFilter(page).click();
	await page.getByTestId('forms-filter').getByRole('button', { name: /^Audiobook/ }).click();
	await page.keyboard.press('Escape');
	await expect(rows(page)).toHaveCount(3);
	await expect(page).toHaveURL(/forms=audiobook/);
	await page.getByRole('button', { name: 'Clear', exact: true }).click();

	// The second author of a book counts too, and the address keeps the choice.
	await sortFilter(page).click();
	await page.getByTestId('author-filter').getByRole('button', { name: /^Mara Ellwood/ }).click();
	await page.keyboard.press('Escape');
	await expect(rows(page)).toHaveCount(6);
	await page.reload();
	await expect(rows(page)).toHaveCount(6);
	await expect(page.getByRole('group', { name: 'Active filters' })).toContainText('Mara Ellwood');
	await page.getByRole('button', { name: 'Clear', exact: true }).click();

	// By author goes by the sort name. Books with no series sink to the end both ways.
	await sortFilter(page).click();
	const sorts = page.getByRole('region', { name: 'Sort', exact: true });
	await sorts.getByRole('button', { name: 'Author', exact: true }).click();
	await expect.poll(async () => (await names(page))[0]).toBe('The Orchard Wall');
	await sorts.getByRole('button', { name: 'Group by series' }).click();
	await page.keyboard.press('Escape');
	await expect(page).toHaveURL(/group=series/);
	await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Tales of the Northern Shores', 'The Tidewater Lamps', 'Not in a series']);
	await expect.poll(async () => (await names(page)).slice(0, 5)).toEqual(['The Orchard Wall', 'The Salt Lantern', "The Ferryman's Ledger", 'The Drowned Observatory', 'The Glass Harbour']);
	await expect(page.getByRole('link', { name: /Open (series|collection)/ })).toHaveCount(0);

	// By author, a book by two people is under both, and the arrow keys go through every row.
	await sortFilter(page).click();
	await sorts.getByRole('button', { name: 'Group by author' }).click();
	await page.keyboard.press('Escape');
	const shared = rows(page).filter({ hasText: 'Cartographers of the Quiet Sea' });
	await expect(shared).toHaveCount(2);
	await shared.nth(1).focus();
	await page.keyboard.press('ArrowUp');
	await page.keyboard.press('ArrowDown');
	await expect(shared.nth(1)).toBeFocused();
	await page.keyboard.press('Home');
	await expect(rows(page).first()).toBeFocused();
	await page.getByRole('button', { name: /Grouped by author/ }).first().click();
	await expect(page).not.toHaveURL(/group=/);

	// Search finds titles, authors, series and words without their accents.
	const find = page.getByTestId('library-find').locator('input');
	for (const [words, n] of [['tidewater', 4], ['renn quiet', 1], ['thordis', 1], ['灯村', 1], ['سلمى', 1]] as const) {
		await find.fill(words);
		await expect(rows(page), words).toHaveCount(n);
	}
	await find.fill('');
	await expect(rows(page)).toHaveCount(12);

	await page.getByRole('button', { name: 'Columns' }).click();
	await page.getByRole('checkbox', { name: 'Narrator' }).check();
	for (const c of ['Book series', 'Length', 'Size', 'Added']) await page.getByRole('checkbox', { name: c, exact: true }).uncheck();
	await expect(page.getByRole('checkbox', { name: 'Quality' })).toHaveCount(0);
	await page.keyboard.press('Escape');
	await expect(rows(page).filter({ hasText: 'The Salt Lantern' })).toContainText('Imogen Vale');

	// The view is the one Movies uses, and a plain Library link comes back to Books.
	await libraryView(page, 'Posters');
	await page.goto('/library?kind=movie');
	await expect(page.getByRole('radio', { name: 'Posters', exact: true })).toBeChecked();
	await page.goto('/library?kind=book');
	await expect(page.getByTestId('library-card')).toHaveCount(12);
	await page.goto('/library');
	await expect(page).toHaveURL(/kind=book/);
	await page.context().close();
});

test('selecting books offers only what works for them', async ({ browser }) => {
	const page = await open(browser);
	await page.goto('/library?kind=book&layout=rows&sort=name');
	await rows(page).first().focus();
	await page.keyboard.press('Space');
	const bar = page.getByTestId('select-bar');
	await expect(bar).toContainText('1 selected');
	await expect(bar.getByRole('button', { name: 'Keep up to date', exact: true })).toBeVisible();
	for (const id of ['select-rename', 'select-relink', 'select-find-copy']) await expect(bar.getByTestId(id)).toHaveCount(0);
	await expect(bar.getByRole('button', { name: 'Search now' })).toHaveCount(0);
	await bar.getByRole('button', { name: 'Stop keeping' }).click();
	await expect(page.getByText(/No longer kept|not kept/i).first()).toBeVisible();
	await sortFilter(page).click();
	await expect(page.getByRole('region', { name: 'Filter' }).getByRole('button', { name: /^Not kept/ })).toContainText('1');
	await page.context().close();
});
