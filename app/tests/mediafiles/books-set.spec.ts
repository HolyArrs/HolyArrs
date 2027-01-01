import { expect, test, type Browser, type Locator, type Page } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api, type Call } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { bringInBooks } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';

// The pages of an author and of a book series with the switch on. Run with tests/setups/books.config.ts;
// books-off.spec.ts is the other half. Books come through the real API from the metadata stand-in, and the files of two are
// brought in from a folder. Only errors, a slow answer, an empty page and a silent metadata server are made up.
test.describe.configure({ mode: 'default' });

type Book = { id: string; name: string; title_id?: number };
type SetAnswer = { overview?: string; picture?: string; groups: { name: string; books: Book[] }[]; more?: number; library_only?: boolean };
const both = ['ebook', 'audiobook'];
const inLibrary: [id: string, forms: string[]][] = [['bk-salt-lantern', both], ['bk-drowned-observatory', both], ['bk-quiet-sea', both], ['bk-long-watch', ['audiobook']], ['bk-night-market', ['ebook']], ['bk-moon-well', ['ebook']]];
const mara = '/library/authors/holyarrs:au-mara-ellwood';
const lamps = '/library/bookseries/holyarrs:se-tidewater-lamps';
const answers = /\/api\/v1\/books\/(authors|series)\/[^/]+$/;

/** Changes the answers of both pages. */
async function change(page: Page, edit: (s: SetAnswer) => void) {
	await page.route(answers, async (route) => {
		const res = await route.fetch();
		if (!res.ok()) return route.fulfill({ response: res });
		const s = (await res.json()) as SetAnswer;
		edit(s);
		await route.fulfill({ response: res, json: s });
	});
}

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
async function look(page: Page, l: Look, name: string, fullPage = true) {
	if (l.size === 'phone') await noSidewaysScroll(page);
	await axe(page, `${name}, ${l.size}, ${l.scheme}`);
	if (!process.env.SHOTS) return;
	if (fullPage) await page.evaluate(() => scrollTo(0, 0));
	await page.screenshot({ path: join(process.env.SHOTS, `${name}-${l.size}-${l.scheme}.png`), animations: 'disabled', fullPage });
}

const rows = (page: Page) => page.getByTestId('bookset-row');
const row = (page: Page, name: string) => rows(page).filter({ has: page.locator('.name b').getByText(name, { exact: true }) });
const shelf = (page: Page, name: string) => page.locator('.ui-shelf').filter({ has: page.getByRole('heading', { name, exact: true }) });
const names = (at: Locator) => at.locator('.ui-poster .t');
const tab = (page: Page, name: string) => page.getByTestId('bookset-tabs').getByRole('tab', { name }).click();
const dialog = (page: Page) => page.getByTestId('book-ask');

async function booksOf(call: Call) {
	return ((await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string; book: { authors: { id: number; name: string }[] } }[] }).titles;
}

/** The Library holds exactly these books, whatever ran before. */
async function reset(call: Call) {
	for (const t of await booksOf(call)) expect((await call('POST', `/titles/${t.id}/delete`, { delete_files: false, never_add: false, apply: true })).ok(), t.name).toBe(true);
	for (const [id, forms] of inLibrary) expect((await call('POST', '/books', { id: `holyarrs:${id}`, forms: forms.map((format) => ({ format })) })).status(), id).toBe(201);
}

test('add the books of the set pages', async ({ browser }) => {
	test.setTimeout(120_000);
	const page = await open(browser);
	const call = await api(page);
	const path = join(tmp, 'books-library');
	mkdirSync(path, { recursive: true });
	expect([201, 400, 409]).toContain((await call('POST', '/library-folders', { path, kind: 'book' })).status());
	await reset(call);
	// One book here in both forms, one with its ebook missing.
	await bringInBooks(call, path, 'shelf', { 'Mara Ellwood/The Salt Lantern': 'bk-salt-lantern', 'Mara Ellwood/The Drowned Observatory': 'bk-drowned-observatory' });
	await page.context().close();
});

for (const l of looks)
	test(`an author and a book series, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(180_000);
		const page = await open(browser, l);
		await page.goto(mara);
		await expect(page).toHaveTitle(/^Mara Ellwood/);
		await expect(page.getByRole('heading', { level: 1, name: 'Mara Ellwood' })).toBeVisible();
		await expect(page.getByTestId('bookset-line')).toHaveText('6 books · 2 in library');
		await expect(page.getByTestId('bookset-about')).toContainText('lighthouse keeper');
		await expect(page.getByTestId('bookset-picture')).toHaveJSProperty('naturalWidth', 500);
		const inLamps = shelf(page, 'The Tidewater Lamps');
		await expect(names(inLamps)).toHaveText(['The Salt Lantern', "The Ferryman's Ledger", 'The Drowned Observatory', 'The Glass Harbour']);
		await expect(inLamps).toContainText('Book 1.5 · 2016');
		await expect(inLamps).toContainText(/Book 3 · Out \S+/);
		await expect(inLamps.getByRole('link', { name: 'The Salt Lantern' })).toHaveAttribute('href', /^\/library\/\d+$/);
		await expect(inLamps.getByRole('link', { name: 'The Tidewater Lamps', exact: true })).toHaveAttribute('href', lamps);
		await expect(names(shelf(page, 'Not in a series'))).toHaveText([/^The Long Watch/, 'Cartographers of the Quiet Sea']);
		// Follow is available on the author header; searching lives on each book's Library tab.
		for (const name of [/get missing/i, /search/i]) await expect(page.getByTestId('bookset').getByRole('button', { name })).toHaveCount(0);
		await expect(page.getByTestId('bookset').getByRole('button', { name: /^follow/i })).toHaveCount(1);
		await look(page, l, 'author-overview');

		await tab(page, 'Library');
		await expect(page).toHaveURL(/tab=library/);
		await expect(page.getByTestId('status-card')).toContainText('2 of 5 books');
		await expect(page.getByTestId('status-card')).toContainText('1 book not in the library · 4 copies missing');
		await expect(rows(page)).toHaveCount(6);
		await expect(row(page, 'The Salt Lantern').getByTestId('row-count')).toHaveText('2 / 2');
		await expect(row(page, 'The Salt Lantern')).toContainText('Book 1 · 2015 · Ebook and audiobook');
		await expect(row(page, 'The Drowned Observatory').getByTestId('row-count')).toHaveText('1 / 2');
		await expect(row(page, 'The Drowned Observatory')).toContainText('Ebook missing');
		await expect(row(page, "The Ferryman's Ledger")).toContainText('Book 1.5 · 2016 · Not in library');
		await expect(page.getByRole('button', { name: "Keep The Ferryman's Ledger up to date" })).toBeDisabled();
		await look(page, l, 'author-library');
		for (const name of ['The Drowned Observatory', "The Ferryman's Ledger"]) await row(page, name).locator('button.main').click();
		await expect(row(page, 'The Drowned Observatory').getByTestId('bookset-copy')).toHaveCount(2);
		await expect(row(page, 'The Drowned Observatory')).toContainText('MP3 · 12 parts · 0h 1m');
		await expect(row(page, 'The Drowned Observatory')).toContainText('Read by Imogen Vale');
		await expect(row(page, 'The Drowned Observatory').getByRole('link', { name: /Open the book page/ })).toHaveAttribute('href', /^\/library\/\d+$/);
		await look(page, l, 'author-library-open');

		await page.getByTestId('lib-pane').getByRole('heading', { name: /The Tidewater Lamps/ }).getByRole('link').click();
		await expect(page).toHaveURL(new RegExp(`${lamps}$`));
		await expect(page.getByRole('heading', { level: 1, name: 'The Tidewater Lamps' })).toBeVisible();
		await expect(page.getByTestId('bookset-line')).toHaveText('by Mara Ellwood · 4 books · 2 in library');
		await expect(page.getByTestId('bookset-picture')).toBeVisible();
		await expect(names(page.getByTestId('bookset'))).toHaveText(['The Salt Lantern', "The Ferryman's Ledger", 'The Drowned Observatory', 'The Glass Harbour']);
		await look(page, l, 'series-overview');
		await tab(page, 'Library');
		await expect(page.getByTestId('status-card')).toContainText('2 of 3 books');
		await look(page, l, 'series-library');
		await page.getByTestId('bookset-line').getByRole('link', { name: 'Mara Ellwood' }).click();
		await expect(page).toHaveURL(new RegExp(`${mara}$`));
		await page.context().close();
	});

for (const l of looks)
	test(`long and non-Latin names, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(120_000);
		const page = await open(browser, l);
		for (const [id, name, file] of [['au-crew-1', /^Maximiliana/, 'long-names'], ['au-akari', /灯村/, 'japanese'], ['au-salma', /المنارية/, 'arabic']] as const) {
			await page.goto(`/library/authors/holyarrs:${id}`);
			await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
			await expect(page.getByTestId('bookset-line')).toHaveText('1 book · 0 in library');
			await look(page, l, `overview-${file}`);
			await tab(page, 'Library');
			await rows(page).locator('button.main').click();
			await expect(page.getByTestId('bookset-copy')).toHaveCount(1);
			await look(page, l, `library-${file}`);
		}
		await page.goto('/library/bookseries/holyarrs:se-northern-shores');
		await expect(page.getByTestId('bookset-line')).toContainText('by Mara Ellwood, Ines Calloway');
		await expect(page.getByTestId('bookset-about')).toHaveCount(0);
		await look(page, l, 'series-two-authors');
		await page.context().close();
	});

for (const l of looks)
	test(`loading, errors, nothing there and a silent metadata server, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(120_000);
		const page = await open(browser, l);
		let answer = () => {};
		const held = new Promise<void>((r) => (answer = r));
		await page.route(answers, async (route) => {
			await held;
			await route.fulfill({ status: 500, json: { error: 'the database is busy' } });
		});
		await page.goto(mara);
		await expect(page.locator('.pl.on')).toBeVisible();
		await look(page, l, 'loading');
		answer();
		await expect(page.getByRole('alert')).toContainText("Couldn't load this page");
		await look(page, l, 'error');
		await page.unroute(answers);
		await page.getByRole('button', { name: 'Try again' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Mara Ellwood' })).toBeVisible();

		await page.goto('/library/authors/holyarrs:au-nobody');
		await expect(page.getByRole('heading', { level: 1, name: 'Not found' })).toBeVisible();
		await look(page, l, 'not-found');

		await change(page, (s) => Object.assign(s, { groups: [], overview: '' }));
		await page.goto(mara);
		await expect(page.getByRole('heading', { name: 'No books known' })).toBeVisible();
		await look(page, l, 'empty');
		await page.unroute(answers);

		await change(page, (s) => {
			Object.assign(s, { library_only: true, more: 12, overview: '', picture: '' });
			for (const g of s.groups) g.books = g.books.filter((b) => b.title_id);
		});
		await page.goto(mara);
		await expect(page.getByTestId('bookset-library-only')).toBeVisible();
		await expect(page.getByTestId('bookset-more')).toHaveText('12 more books are not shown.');
		await look(page, l, 'library-only');
		await page.context().close();
	});

for (const l of looks)
	test(`add one book and all that are missing, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(180_000);
		const page = await open(browser, l);
		const call = await api(page);
		await reset(call);
		await page.goto(lamps);
		await page.getByRole('button', { name: "Add The Ferryman's Ledger" }).click();
		await expect(dialog(page).getByRole('heading')).toHaveText("Add The Ferryman's Ledger");
		// It comes only as an ebook, so that is what is ticked.
		await expect(dialog(page).getByLabel('Ebook', { exact: true })).toBeChecked();
		await expect(dialog(page).getByLabel('Audiobook', { exact: true })).not.toBeChecked();
		await look(page, l, 'add-one', false);
		await dialog(page).getByLabel('Ebook', { exact: true }).uncheck();
		await dialog(page).getByRole('button', { name: 'Add to library' }).click();
		await expect(dialog(page).getByRole('alert')).toHaveText('Pick at least one form.');
		await look(page, l, 'add-one-none', false);
		await dialog(page).getByLabel('Ebook', { exact: true }).check();
		await dialog(page).getByRole('button', { name: 'Add to library' }).click();
		await expect(dialog(page)).toBeHidden();
		const link = page.getByTestId('bookset').getByRole('link', { name: "The Ferryman's Ledger" });
		await expect(link).toBeFocused();
		await expect(page.getByRole('button', { name: "Add The Ferryman's Ledger" })).toHaveCount(0);

		// An author with three books that are out and not here; the first try fails for one of them.
		await page.goto('/library/authors/holyarrs:au-ines-calloway?tab=library');
		await expect(rows(page)).toHaveCount(3);
		await page.getByTestId('status-card').getByRole('button', { name: 'Add missing books' }).click();
		await expect(dialog(page)).toContainText('3 books that are out and not in the library are added.');
		await look(page, l, 'add-all', false);
		await dialog(page).getByRole('button', { name: 'Add to library' }).click();
		const alert = dialog(page).getByRole('alert');
		await expect(alert).toContainText("Couldn't add these books:", { timeout: 60_000 });
		await expect(alert).toContainText('The Lost Letters');
		await expect(alert).not.toContainText('The Orchard Wall');
		await look(page, l, 'add-all-failed', false);
		await dialog(page).getByRole('button', { name: 'Cancel' }).click();
		await expect(row(page, 'The Orchard Wall').getByTestId('row-count')).toHaveText('0 / 1');
		await expect(row(page, 'The Lost Letters')).toContainText('Not in library');

		// Not kept up to date any more, and it stays so.
		await page.getByRole('button', { name: 'Keep The Orchard Wall up to date' }).click();
		await expect(row(page, 'The Orchard Wall')).toContainText('No file, not kept up to date');
		await page.reload();
		await expect(page.getByRole('button', { name: 'Keep The Orchard Wall up to date' })).toHaveAttribute('aria-pressed', 'false');
		await look(page, l, 'library-not-kept');

		await page.route('**/api/v1/library-folders', (route) => route.fulfill({ json: { library_folders: [] } }));
		await row(page, 'The Lost Letters').locator('button.main').click();
		await row(page, 'The Lost Letters').getByRole('button', { name: 'Add to library' }).click();
		await expect(dialog(page).getByRole('link', { name: 'Open Library folders' })).toBeVisible();
		await expect(dialog(page).getByRole('button', { name: 'Add to library' })).toHaveCount(0);
		await look(page, l, 'add-no-folder', false);
		await page.context().close();
	});

test('the pages by keyboard alone', async ({ browser }) => {
	const page = await open(browser);
	await reset(await api(page));
	await page.goto(lamps);
	const tabs = page.getByTestId('bookset-tabs');
	await tabs.getByRole('tab', { name: 'Overview' }).focus();
	await page.keyboard.press('ArrowRight');
	await expect(tabs.getByRole('tab', { name: 'Library' })).toHaveAttribute('aria-selected', 'true');
	const main = row(page, "The Ferryman's Ledger").locator('button.main');
	await main.focus();
	await page.keyboard.press('Enter');
	await expect(main).toHaveAttribute('aria-expanded', 'true');
	await page.keyboard.press('Tab');
	await expect(page.getByRole('button', { name: "Add The Ferryman's Ledger" })).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(dialog(page)).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(dialog(page)).toBeHidden();
	await expect(page.getByRole('button', { name: "Add The Ferryman's Ledger" })).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(dialog(page).getByRole('button', { name: 'Add to library' })).toBeEnabled();
	await dialog(page).getByRole('checkbox', { name: 'Ebook' }).focus();
	await page.keyboard.press('Enter');
	await expect(dialog(page)).toBeHidden();
	await expect(main).toBeFocused();
	await page.context().close();
});

test('the Library and a book lead to its author and its book series', async ({ browser }) => {
	const page = await open(browser);
	const call = await api(page);
	await reset(call);
	const lantern = (await booksOf(call)).find((t) => t.name === 'The Salt Lantern')!;
	const byNumber = `/library/authors/${lantern.book.authors[0].id}`;
	await page.goto('/library?kind=book&layout=table&group=author');
	// Whatever columns were picked before, on a window with room for them.
	await page.setViewportSize({ width: 1920, height: 1000 });
	await page.getByRole('button', { name: 'Columns' }).click();
	await page.getByRole('checkbox', { name: 'Narrator' }).uncheck();
	for (const c of ['Author', 'Book series']) await page.getByRole('checkbox', { name: c, exact: true }).check();
	await page.keyboard.press('Escape');
	const cells = page.locator(`[data-title-id="${lantern.id}"]`).first();
	await expect(cells.getByRole('link', { name: 'Mara Ellwood' })).toHaveAttribute('href', byNumber);
	await expect(cells.getByRole('link', { name: /^The Tidewater Lamps/ })).toHaveAttribute('href', /^\/library\/bookseries\/\d+$/);
	// The name is a plain heading, as for movie collections, and the link stands beside it.
	const group = (name: string) => page.locator('.series-head').filter({ has: page.getByRole('heading', { name, exact: true }) });
	await expect(group('Mara Ellwood').getByRole('heading')).toBeVisible();
	await expect(group('Mara Ellwood').getByRole('heading').getByRole('link')).toHaveCount(0);
	await group('Mara Ellwood').getByRole('link', { name: 'Open author' }).click();
	await expect(page).toHaveURL(new RegExp(`${byNumber}$`));
	await expect(page.getByRole('heading', { level: 1, name: 'Mara Ellwood' })).toBeVisible();
	await page.goto('/library?kind=book&layout=table&group=series');
	await group('The Tidewater Lamps').getByRole('link', { name: 'Open series' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'The Tidewater Lamps' })).toBeVisible();

	await page.goto(`/library/${lantern.id}`);
	for (const at of [page.getByTestId('hero-authors'), page.getByTestId('book-credits')]) await expect(at.getByRole('link', { name: 'Mara Ellwood' })).toHaveAttribute('href', byNumber);
	await expect(page.getByRole('heading', { name: 'More by Mara Ellwood' }).getByRole('link')).toHaveAttribute('href', byNumber);
	await page.getByTestId('title-bookset').getByRole('link').click();
	await expect(page.getByRole('heading', { level: 1, name: 'The Tidewater Lamps' })).toBeVisible();
	await page.context().close();
});

test('a member sees both pages and changes nothing', async ({ browser }) => {
	const own = await open(browser);
	const call = await api(own);
	const inv = (await (await call('POST', '/users/invites', { role: 'member' })).json()) as { path: string };
	const page = await (await browser.newContext({ viewport: sizes.phone })).newPage();
	const r = await page.request.post(`/api/v1/auth/invites/${inv.path.split('/').pop()}`, { data: { ...owner(), name: `setreader${Date.now()}` } });
	expect(r.status(), await r.text()).toBe(201);
	for (const path of [mara, lamps]) {
		await page.goto(`${path}?tab=library`);
		await expect(rows(page).first()).toBeVisible();
		await expect(page.getByTestId('bookset').getByRole('button', { name: /^(Add|Keep)/ })).toHaveCount(0);
		await axe(page, `${path} for a member, phone`);
	}
	await page.context().close();
	await own.context().close();
});
