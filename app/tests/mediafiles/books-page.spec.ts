import { expect, test, type Browser, type Page } from '@playwright/test';
import { mkdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, openLibraryTab, openOwnTab, owner, signIn } from '../helpers/helpers.ts';
import { api, type Call } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { bringInBooks, jobDone } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';

// A book's page with the switch on. Run with tests/setups/books.config.ts; books-off.spec.ts is the other half.
// Books, copies, editions and shelves come through the real API from the metadata stand-in, and the files are brought in
// from a folder. Only errors, a slow answer and a silent metadata server are made up.
test.describe.configure({ mode: 'default' });

type Title = { id: number; name: string };
const both = [{ format: 'ebook' }, { format: 'audiobook' }];
const wanted: [id: string, name: RegExp, forms: { format: string }[]][] = [
	['bk-salt-lantern', /^The Salt Lantern$/, both], ['bk-ferrymans-ledger', /^The Ferryman's Ledger$/, [both[0]]], ['bk-drowned-observatory', /^The Drowned Observatory$/, both], ['bk-glass-harbour', /^The Glass Harbour$/, both],
	['bk-long-watch', /^The Long Watch/, both], ['bk-night-market', /夜市の灯台守|Night Market/, [both[0]]], ['bk-moon-well', /بئر القمر/, [both[0]]], ['bk-quiet-sea', /^Cartographers/, both]
];
const ids: Record<string, number> = {};

const folder = join(tmp, 'books-library');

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

const copies = (page: Page) => page.getByTestId('book-copy');
const versions = (page: Page) => page.getByTestId('book-versions').getByTestId('version');

/** Each test finds the books by name, so it also runs on its own after "add the books". */
async function findBooks(call: Call) {
	const { titles } = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: Title[] };
	for (const [id, name] of wanted) ids[id] = titles.find((t) => name.test(t.name))?.id ?? 0;
}

test('add the books', async ({ browser }) => {
	test.setTimeout(120_000);
	const page = await open(browser);
	const call = await api(page);
	mkdirSync(folder, { recursive: true });
	expect([201, 400, 409]).toContain((await call('POST', '/library-folders', { path: folder, kind: 'book' })).status());
	for (const [id, , forms] of wanted) expect([201, 409], id).toContain((await call('POST', '/books', { id: `holyarrs:${id}`, forms })).status());
	await findBooks(call);
	for (const [id] of wanted) expect(ids[id], id).toBeGreaterThan(0);
	await bringInBooks(call, folder, 'shelf', { 'Mara Ellwood/The Salt Lantern': 'bk-salt-lantern', 'Mara Ellwood/The Drowned Observatory': 'bk-drowned-observatory', "Mara Ellwood/The Ferryman's Ledger": 'bk-ferrymans-ledger' });
	await bringInBooks(call, folder, 'unsure-parts', { 'Mara Ellwood/The Long Watch': 'bk-long-watch' });
	// One part goes from the disk, and a scan notices.
	rmSync(join(folder, 'Mara Ellwood/The Drowned Observatory/The Drowned Observatory - 05.mp3'));
	const run = await call('POST', '/schedules/rescan_library/run');
	expect(run.ok(), await run.text()).toBe(true);
	await jobDone(call, ((await run.json()) as { job_id: number }).job_id);
	await page.context().close();
});

for (const l of looks)
	test(`a book's four tabs, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(180_000);
		const page = await open(browser, l);
		await findBooks(await api(page));
		const lantern = ids['bk-salt-lantern'];
		await page.goto(`/library/${lantern}`);
		await expect(page).toHaveTitle(/^The Salt Lantern/);
		await expect(page.getByRole('heading', { level: 1, name: 'The Salt Lantern' })).toBeVisible();
		await expect(page.getByTestId('hero-authors')).toHaveText('Mara Ellwood');
		const credits = page.getByTestId('book-credits');
		await expect(credits).toContainText('Written by');
		await expect(credits).toContainText('The Tidewater Lamps, book 1');
		await expect(credits).toContainText('Imogen Vale');
		await expect(page.getByTestId('own-file-card').getByRole('heading')).toHaveText('In your library');
		const shelf = page.locator('.ui-shelf').filter({ has: page.getByRole('heading', { name: 'More in The Tidewater Lamps' }) });
		await expect(shelf.getByRole('link', { name: 'The Drowned Observatory' })).toHaveAttribute('href', `/library/${ids['bk-drowned-observatory']}`);
		await expect(shelf).toContainText('Book 1.5 · 2016');
		await expect(shelf).not.toContainText('The Salt Lantern');
		await expect(page.locator('.ui-shelf').filter({ has: page.getByRole('heading', { name: 'More by Mara Ellwood' }) })).toContainText('Cartographers of the Quiet Sea');
		// Overview has Follow for the book; owner sees no Request button and search lives on the Library tab.
		for (const name of [/search now/i, /choose a release|pick a copy/i, /^request/i]) await expect(page.locator('main').getByRole('button', { name })).toHaveCount(0);
		await expect(page.locator('main').getByRole('button', { name: /^follow/i })).toHaveCount(1);
		await look(page, l, 'overview');

		await openLibraryTab(page);
		await expect(copies(page)).toHaveCount(2);
		const audio = copies(page).filter({ hasText: 'Audiobook' });
		await expect(copies(page).filter({ hasText: 'Ebook' })).toContainText('EPUB');
		await expect(audio).toContainText('Length0h 3m');
		await expect(audio.getByTestId('book-doubt')).toHaveCount(0);
		await expect(audio.getByTestId('book-readers')).toHaveText('Read by Imogen Vale');
		await expect(audio).toContainText('Unabridged');
		await look(page, l, 'library');
		await audio.getByText('38 parts').click();
		const list = audio.getByRole('list', { name: /Parts of Audiobook/ });
		await expect(list.getByRole('listitem')).toHaveCount(38);
		await expect(list.getByRole('listitem').first()).toContainText('01 - Chapter 1.mp3');
		await expect(list.getByRole('listitem').last()).toContainText('38 - Chapter 38.mp3');
		await versions(page).nth(1).locator('summary').click();
		await look(page, l, 'library-parts');

		await openOwnTab(page, 'History');
		await expect(page.getByTestId('history-pane')).toBeVisible();
		await look(page, l, 'history');
		await openOwnTab(page, 'Settings');
		const settings = page.getByTestId('settings-pane');
		await expect(settings.getByTestId('keep-switch')).toBeVisible();
		await expect(settings.getByRole('button', { name: 'Delete book' })).toBeVisible();
		for (const id of ['quality-row', 'subtitles-row', 'rename-row']) await expect(settings.getByTestId(id)).toHaveCount(0);
		await look(page, l, 'settings');
		await page.context().close();
	});

for (const l of looks)
	test(`missing, upcoming, long and non-Latin books, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(180_000);
		const page = await open(browser, l);
		await findBooks(await api(page));

		// One form here with a part gone, the other missing.
		const observatory = ids['bk-drowned-observatory'];
		await page.goto(`/library/${observatory}?tab=library`);
		await expect(page.getByTestId('lib-pane').getByTestId('status-card')).toContainText('Audiobook in your library');
		await expect(page.getByTestId('lib-pane').getByTestId('status-card')).toContainText('The ebook is still missing.');
		await expect(copies(page).filter({ hasText: 'Ebook' }).getByTestId('copy-state')).toHaveText('Missing · no file yet');
		await expect(copies(page).filter({ hasText: 'Audiobook' })).toContainText('1 part missing');
		await copies(page).filter({ hasText: 'Audiobook' }).getByText('12 parts').click();
		await expect(copies(page).getByRole('listitem').nth(4)).toContainText('not on disk');
		await look(page, l, 'library-one-form');

		await page.goto(`/library/${ids['bk-glass-harbour']}?tab=library`);
		await expect(page.getByTestId('lib-pane').getByTestId('status-card')).toContainText('Not out yet');
		await expect(copies(page).first().getByTestId('copy-state')).toHaveText(/^Out \S+/);
		await look(page, l, 'library-upcoming');

		for (const [id, name] of [['bk-long-watch', 'long-names'], ['bk-night-market', 'japanese'], ['bk-moon-well', 'arabic']] as const) {
			await page.goto(`/library/${ids[id]}`);
			await expect(page.getByTestId('hero-authors')).toBeVisible();
			await expect(page.getByTestId('book-info')).toContainText('ISBN');
			await look(page, l, `overview-${name}`);
			if (id !== 'bk-long-watch') continue;
			await openLibraryTab(page);
			await expect(copies(page)).toHaveCount(2);
			// A part that was never there, and tags that count the other way.
			await expect(copies(page).locator('[data-kind="part_missing"]')).toHaveText('A part seems to be missing. track 3 is not there');
			await expect(copies(page).locator('[data-kind="order_differs"]')).toContainText('two different orders');
			await look(page, l, `copies-${name}`);
		}
		await page.context().close();
	});

for (const l of looks)
	test(`loading, errors and a silent metadata server, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(120_000);
		const page = await open(browser, l);
		await findBooks(await api(page));
		const id = ids['bk-salt-lantern'];
		const book = new RegExp(`/api/v1/titles/${id}/book$`), shelves = new RegExp(`/api/v1/titles/${id}/book/shelves$`);
		let answer = () => {};
		const held = new Promise<void>((r) => (answer = r));
		for (const url of [book, shelves])
			await page.route(url, async (route) => {
				await held;
				await route.fulfill({ status: 500, json: { error: 'the database is busy' } });
			});
		await page.goto(`/library/${id}`);
		await expect(page.getByTestId('hero-authors')).toBeVisible();
		await expect(page.getByRole('heading', { name: 'More by Mara Ellwood' })).toBeVisible();
		await look(page, l, 'overview-loading');
		await openLibraryTab(page);
		await expect(page.locator('.copies[aria-busy="true"]')).toBeVisible();
		await look(page, l, 'library-loading');
		answer();
		await expect(page.getByTestId('lib-pane').getByRole('alert')).toContainText("Couldn't load the copies");
		await look(page, l, 'library-error');
		await page.unroute(book);
		await page.getByTestId('lib-pane').getByRole('button', { name: 'Try again' }).click();
		await expect(copies(page)).toHaveCount(2);

		await page.getByTestId('own-tabs').getByRole('tab', { name: 'Overview' }).click();
		await expect(page.getByText("Couldn't load the other books")).toBeVisible();
		await look(page, l, 'overview-error');
		await page.unroute(shelves);
		await page.getByRole('button', { name: 'Try again' }).click();
		await expect(page.getByRole('heading', { name: 'More in The Tidewater Lamps' })).toBeVisible();

		await page.route(shelves, async (route) => {
			const res = await route.fetch();
			await route.fulfill({ response: res, json: { ...(await res.json()), library_only: true } });
		});
		await page.reload();
		await expect(page.getByTestId('shelves-library-only')).toBeVisible();
		await look(page, l, 'overview-library-only');
		await page.context().close();
	});

for (const l of looks)
	test(`add a narration, pick another edition and delete, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(180_000);
		const page = await open(browser, l);
		const call = await api(page);
		await findBooks(call);
		const id = ids['bk-salt-lantern'];
		await page.goto(`/library/${id}?tab=library`);
		await expect(versions(page)).toHaveCount(2);

		// The form starts on the narration no copy takes yet.
		await page.getByTestId('book-versions').getByRole('button', { name: 'Add' }).click();
		const dialog = page.getByRole('dialog');
		await expect(dialog.getByRole('heading', { name: 'Add a copy of The Salt Lantern' })).toBeVisible();
		await expect(dialog.getByLabel('Form')).toHaveValue('audiobook');
		const narration = dialog.getByLabel('Narration');
		await expect(narration.getByRole('option', { name: /Any narration \(another copy\)/ })).toBeDisabled();
		await narration.selectOption({ label: await narration.getByRole('option', { name: /Oren Pike, Lucia Marsh/ }).innerText() });
		await look(page, l, 'add-copy', false);
		await dialog.getByRole('button', { name: 'Add copy' }).click();
		await expect(dialog).toBeHidden();
		await expect(page.getByText('Audiobook 2 added')).toBeVisible();
		await expect(versions(page)).toHaveCount(3);
		await expect(copies(page)).toHaveCount(3);
		const cast = copies(page).filter({ hasText: 'Oren Pike' });
		await expect(cast).toContainText('Audiobook 2');
		await expect(cast).toContainText('Full cast');
		await look(page, l, 'library-two-narrations');

		// Another edition for the ebook, and back to any.
		const ebook = versions(page).filter({ hasText: 'Ebook' });
		await ebook.locator('summary').click();
		await ebook.getByRole('button', { name: 'Change Ebook' }).click();
		await dialog.getByLabel('Edition').selectOption({ label: await dialog.getByLabel('Edition').getByRole('option', { name: /Salzlaterne/ }).innerText() });
		await look(page, l, 'change-edition', false);
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toBeHidden();
		await expect(copies(page).filter({ hasText: 'Ebook' }).getByTestId('book-edition')).toContainText('Die Salzlaterne · German · 2017');
		expect((await (await call('GET', `/titles/${id}/book`)).json()).copies.filter((c: { format: string; picked_id?: number }) => c.format === 'ebook' && c.picked_id)).toHaveLength(1);

		// Delete one copy; the others stay.
		const second = versions(page).filter({ hasText: 'Audiobook 2' });
		await second.locator('summary').click();
		await second.getByRole('button', { name: 'Version actions for Audiobook 2' }).click();
		await expect(page.getByRole('menuitem', { name: 'Stop Audiobook 2' })).toBeVisible();
		if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `copy-menu-${l.size}-${l.scheme}.png`), animations: 'disabled' });
		await page.getByRole('menuitem', { name: 'Remove Audiobook 2' }).click();
		await expect(page.getByRole('alertdialog').or(page.getByRole('dialog'))).toContainText('Remove Audiobook 2 from this book?');
		await page.getByRole('button', { name: 'Remove', exact: true }).click();
		await expect(versions(page)).toHaveCount(2);
		await expect(copies(page)).toHaveCount(2);

		// A copy with files is stopped and its files deleted first, so Remove is not offered.
		const first = versions(page).filter({ hasText: 'Audiobook' });
		await first.locator('summary').click();
		await first.getByRole('button', { name: 'Version actions for Audiobook' }).click();
		await expect(page.getByRole('menuitem', { name: 'Stop Audiobook and delete its files' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Remove Audiobook' })).toHaveCount(0);
		await page.keyboard.press('Escape');

		// What the delete sheet says, without the switch for lists.
		await openOwnTab(page, 'Settings');
		await page.getByTestId('settings-pane').getByRole('button', { name: 'Delete book' }).click();
		const sheet = page.getByTestId('delete-sheet');
		await expect(sheet.getByTestId('delete-plan')).toContainText('Leaves your Library');
		await expect(sheet.getByRole('switch')).toHaveCount(1);
		await look(page, l, 'delete', false);
		await sheet.getByRole('button', { name: 'Cancel' }).click();
		await page.context().close();
	});

for (const l of looks)
	test(`change the match, ${l.size}, ${l.scheme}`, async ({ browser }) => {
		test.setTimeout(120_000);
		const page = await open(browser, l);
		await findBooks(await api(page));
		await page.goto(`/library/${ids['bk-quiet-sea']}`);
		await page.getByRole('button', { name: 'More actions' }).first().click();
		await expect(page.getByRole('menuitem', { name: 'Delete book' })).toBeVisible();
		for (const name of ['Choose a release', 'Rename files']) await expect(page.getByRole('menuitem', { name })).toBeVisible();
		if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, `more-menu-${l.size}-${l.scheme}.png`), animations: 'disabled' });
		await page.getByRole('menuitem', { name: /match/i }).click();
		const sheet = page.getByRole('dialog');
		await expect(sheet).toContainText('Pick the right book.');
		await expect(sheet).toContainText('Cartographers of the Quiet Sea (Tobias Renn, Mara Ellwood)');
		await look(page, l, 'change-match', false);
		await page.context().close();
	});

test('the whole page by keyboard, and what is changed stays', async ({ browser }) => {
	test.setTimeout(180_000);
	const page = await open(browser);
	const call = await api(page);
	await findBooks(call);
	const id = ids['bk-ferrymans-ledger'];

	// The missing form: this book has no audiobook edition, so any narration will do.
	await page.goto(`/library/${id}`);
	const tabs = page.getByTestId('own-tabs');
	await tabs.getByRole('tab', { name: 'Overview' }).focus();
	await page.keyboard.press('ArrowRight');
	await expect(tabs.getByRole('tab', { name: /^Library/ })).toBeFocused();
	await expect(page).toHaveURL(/tab=library/);
	const add = page.getByTestId('book-versions').getByRole('button', { name: 'Add' });
	await add.focus();
	await page.keyboard.press('Enter');
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByLabel('Form')).toBeFocused();
	await expect(dialog.getByLabel('Form')).toHaveValue('audiobook');
	await dialog.getByLabel('Copy name').fill('For the car');
	await page.keyboard.press('Enter');
	await expect(dialog).toBeHidden();
	await expect(copies(page).filter({ hasText: 'For the car' })).toHaveAttribute('data-form', 'audiobook');
	await expect(add).toBeFocused();
	await page.reload();
	await expect(copies(page)).toHaveCount(2);

	// Parts open and close with the keyboard, and the list can be scrolled with it.
	await page.goto(`/library/${ids['bk-salt-lantern']}?tab=library`);
	const summary = page.getByTestId('book-parts').locator('summary');
	await summary.focus();
	await page.keyboard.press('Enter');
	await page.keyboard.press('Tab');
	await expect(page.getByRole('list', { name: 'Parts of Audiobook, in order' })).toBeFocused();

	// The one form left can't be removed from the book; the book can be deleted.
	await page.goto(`/library/${id}?tab=settings`);
	const del = page.getByTestId('settings-pane').getByRole('button', { name: 'Delete book' });
	await del.focus();
	await page.keyboard.press('Enter');
	const sure = page.getByTestId('delete-sheet').getByRole('button', { name: 'Delete book', exact: true });
	await expect(sure).toBeEnabled();
	await sure.focus();
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/\/library\?.*kind=book/);
	await expect(page.getByTestId('library-card').or(page.getByTestId('library-row')).first()).toBeVisible();
	const { titles } = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: Title[] };
	expect(titles.map((t) => t.id)).not.toContain(id);
	await page.context().close();
});

test('a second books folder to add a copy in and to move the book to', async ({ browser }) => {
	test.setTimeout(120_000);
	const page = await open(browser);
	const call = await api(page);
	await findBooks(call);
	const path = join(tmp, 'books-second');
	mkdirSync(path, { recursive: true });
	expect((await call('POST', '/library-folders', { path, kind: 'book', label: 'Second shelf' })).status()).toBe(201);
	const id = ids['bk-moon-well'];
	await page.goto(`/library/${id}?tab=library`);
	await page.getByTestId('book-versions').getByRole('button', { name: 'Add' }).click();
	await expect(page.getByRole('dialog').getByLabel('Library folder for this copy').getByRole('option')).toHaveCount(2);
	await look(page, looks[0], 'add-copy-folders', false);
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
	await openOwnTab(page, 'Settings');
	await page.getByTestId('folder-row').getByRole('button').click();
	await page.getByRole('menuitemradio', { name: 'Second shelf' }).or(page.getByRole('menuitem', { name: 'Second shelf' })).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move files' }).click();
	await expect(page.getByTestId('folder-row')).toContainText('Second shelf', { timeout: 20_000 });
	expect((await (await call('GET', `/titles/${id}`)).json()).folder_path).toContain('books-second');
	await page.context().close();
});

test('a member sees the book, not where its files are or how to change it', async ({ browser }) => {
	const own = await open(browser);
	const call = await api(own);
	await findBooks(call);
	const inv = (await (await call('POST', '/users/invites', { role: 'member' })).json()) as { path: string };
	const page = await (await browser.newContext({ viewport: sizes.phone })).newPage();
	const r = await page.request.post(`/api/v1/auth/invites/${inv.path.split('/').pop()}`, { data: { ...owner(), name: `reader${Date.now()}` } });
	expect(r.status(), await r.text()).toBe(201);
	const id = ids['bk-salt-lantern'];
	await page.goto(`/library/${id}?tab=library`);
	await expect(page.getByTestId('own-tabs').getByRole('tab')).toHaveText([/^Overview/, /^Library/]);
	await expect(copies(page)).toHaveCount(2);
	await expect(page.getByTestId('book-versions')).toHaveCount(0);
	await page.getByText('38 parts').click();
	const list = page.getByTestId('book-parts').getByRole('listitem');
	await expect(list).toHaveCount(38);
	await expect(list.first()).toContainText('Part 1');
	await expect(page.locator('body')).not.toContainText('.mp3');
	await axe(page, 'a book for a member, phone');
	await page.context().close();
	await own.context().close();
});
