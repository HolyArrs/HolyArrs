import { expect, test, type Locator, type Page } from '@playwright/test';
import { mkdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { owner, signIn } from '../helpers/helpers.ts';
import { api, type Call } from '../helpers/api.ts';
import { tmp } from '../helpers/data-folder.ts';

// Settings > Folders: Add a folder sits above the folder groups and opens its form in a sheet in the middle of the screen,
// on a desktop and on a phone; each folder is a card that opens its own settings in a sheet the same way.
test.describe.configure({ mode: 'serial', timeout: 120_000 });

const root = join(tmp, 'folder-add-sheet');
let page: Page;
let call: Call;

/** centred checks the open sheet sits in the middle of the window and fits inside it. The page keeps a lane for its
 * scrollbar, so the sheet is centred beside that lane: equal margins on both sides, and on the top and bottom. */
async function centred(p: Page, sheet: Locator) {
	const box = (await sheet.boundingBox())!;
	const view = p.viewportSize()!;
	expect(box.x).toBeGreaterThanOrEqual(0);
	expect(box.y).toBeGreaterThanOrEqual(0);
	expect(box.x + box.width).toBeLessThanOrEqual(view.width);
	expect(box.y + box.height).toBeLessThanOrEqual(view.height);
	const m = await sheet.evaluate((el) => { const cs = getComputedStyle(el); return [cs.marginLeft, cs.marginRight, cs.marginTop, cs.marginBottom].map(parseFloat); });
	expect(Math.abs(m[0] - m[1])).toBeLessThanOrEqual(1);
	expect(Math.abs(m[2] - m[3])).toBeLessThanOrEqual(1);
	expect(m[0]).toBeGreaterThan(0);
}

async function folders(): Promise<{ id: number; path: string; label: string }[]> {
	return ((await (await call('GET', '/library-folders')).json()) as { library_folders: { id: number; path: string; label: string }[] }).library_folders;
}

test.beforeAll(async ({ browser }) => {
	rmSync(root, { recursive: true, force: true });
	mkdirSync(root, { recursive: true });
	page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
	await signIn(page, owner());
	call = await api(page);
});

test.afterAll(async () => {
	for (const f of await folders()) if (f.path.startsWith(root)) await call('DELETE', `/library-folders/${f.id}`);
});

test('the button sits above the first group, opens a centred sheet, and Cancel puts focus back on it', async () => {
	await page.goto('/settings/library-folders');
	const add = page.getByRole('button', { name: 'Add a folder' });
	const group = page.locator('#main .fl-group').first();
	await expect(group).toBeVisible();
	expect((await add.boundingBox())!.y).toBeLessThan((await group.boundingBox())!.y);
	// Folders are cards in a list, not table rows: no column heads.
	await expect(page.locator('#main .fl-head')).toHaveCount(0);

	await add.click();
	const sheet = page.locator('dialog[open]');
	await expect(sheet.getByRole('heading', { name: 'Add a Library folder' })).toBeVisible();
	await centred(page, sheet);
	await expect(add).toBeAttached();
	await sheet.getByLabel('Folder path').fill(join(root, 'cancelled'));
	await sheet.getByRole('button', { name: 'Cancel' }).click();
	await expect(page.locator('dialog[open]')).toHaveCount(0);
	await expect(add).toBeFocused();

	// Escape closes it the same way.
	await add.click();
	await expect(sheet.getByLabel('Folder path')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.locator('dialog[open]')).toHaveCount(0);
	await expect(add).toBeFocused();
	expect((await folders()).some((f) => f.path.includes('cancelled'))).toBe(false);
});

test('an empty path says what is needed and keeps the sheet open', async () => {
	await page.goto('/settings/library-folders');
	await page.getByRole('button', { name: 'Add a folder' }).click();
	const sheet = page.locator('dialog[open]');
	await sheet.getByLabel('Folder path').fill('');
	await sheet.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(sheet.getByRole('alert')).toHaveText('The path inside the container, if you use Docker.');
	await expect(sheet).toBeVisible();
	// Closing and opening again starts without the old error.
	await sheet.getByRole('button', { name: 'Cancel' }).click();
	await page.getByRole('button', { name: 'Add a folder' }).click();
	await expect(page.locator('dialog[open]').getByRole('alert')).toHaveCount(0);
	await page.keyboard.press('Escape');
});

test('adding a folder closes the sheet and shows its card with the full path', async () => {
	const path = join(root, 'a-rather-long-folder-name-that-has-to-wrap-inside-its-card', 'and-one-more-level-of-nesting', 'Movies');
	mkdirSync(path, { recursive: true });
	await page.goto('/settings/library-folders');
	await page.getByRole('button', { name: 'Add a folder' }).click();
	const sheet = page.locator('dialog[open]');
	await sheet.getByLabel('Folder path').fill(path);
	await sheet.getByRole('textbox', { name: /^Name/ }).fill('Sheet movies');
	await sheet.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(page.locator('dialog[open]')).toHaveCount(0);
	await expect(page.getByText('Library folder added')).toBeVisible();
	const made = (await folders()).find((f) => f.path === path)!;
	const card = page.locator(`#main #folder-${made.id}`);
	await expect(card).toBeVisible();
	await expect(card.locator('.name')).toHaveText('Sheet movies');
	await expect(card.locator('.where')).toHaveText(path);
	// The path wraps inside the card instead of running out of it.
	const where = (await card.locator('.where').boundingBox())!;
	const box = (await card.boundingBox())!;
	expect(where.x + where.width).toBeLessThanOrEqual(box.x + box.width);
	await expect(page.getByRole('button', { name: 'Add a folder' })).toBeFocused();
});

test('a folder card opens its settings in a wide centred sheet, and closing puts focus back on the card', async () => {
	const made = (await folders()).find((f) => f.label === 'Sheet movies')!;
	await page.goto('/settings/library-folders');
	const open = page.locator(`#main #folder-${made.id}`).getByTestId('folder-open');
	await expect(open).toHaveAccessibleName('Sheet movies');
	await open.click();
	const sheet = page.locator('dialog[open]');
	await expect(sheet.getByRole('heading', { name: 'Sheet movies' })).toBeVisible();
	await centred(page, sheet);
	// Wider than the old 560px box on a large screen.
	expect((await sheet.boundingBox())!.width).toBeGreaterThan(700);
	const settings = sheet.getByTestId('folder-settings');
	await expect(settings.getByTestId('folder-quality')).toBeVisible();
	await expect(settings.getByRole('button', { name: `Remove ${made.path}` })).toBeVisible();
	await expect(settings.getByLabel('Tags for new titles')).toBeVisible();
	// Rename from the sheet; the card and the sheet's title follow.
	await settings.getByRole('button', { name: `Rename ${made.path}` }).click();
	await settings.getByRole('textbox', { name: 'Name' }).fill('Sheet movies two');
	await settings.getByRole('button', { name: 'Save' }).click();
	await expect(sheet.getByRole('heading', { name: 'Sheet movies two' })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.locator('dialog[open]')).toHaveCount(0);
	await expect(open).toBeFocused();
	await expect(page.locator(`#main #folder-${made.id} .name`)).toHaveText('Sheet movies two');
});

test('a link to #folder-ID opens that folder', async () => {
	const made = (await folders()).find((f) => f.path.startsWith(root))!;
	// Arrive from another page, as from a Library card: a new hash on the open page alone does not load it again.
	await page.goto('/settings');
	await page.goto(`/settings/library-folders#folder-${made.id}`);
	const sheet = page.locator('dialog[open]');
	await expect(sheet.getByTestId('folder-settings')).toHaveAttribute('data-id', String(made.id));
	await page.keyboard.press('Escape');
	await expect(page.locator(`#main #folder-${made.id} .open`)).toBeFocused();
});

test('?add opens the sheet straight away', async () => {
	await page.goto('/settings/library-folders?add');
	const sheet = page.locator('dialog[open]');
	await expect(sheet.getByLabel('Folder path')).toBeVisible();
	await centred(page, sheet);
	await sheet.getByRole('button', { name: 'Close' }).click();
	await expect(page.locator('dialog[open]')).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Add a folder' })).toBeVisible();
});

test('phone: the sheet is centred, scrolls, and its buttons stay in reach', async ({ browser }) => {
	const ph = await (await browser.newContext({ viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true })).newPage();
	await signIn(ph, owner());
	await ph.goto('/settings/library-folders?add');
	const sheet = ph.locator('dialog[open]');
	await expect(sheet.getByLabel('Folder path')).toBeVisible();
	await centred(ph, sheet);
	const body = sheet.locator('.body');
	expect(await body.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
	await body.evaluate((el) => el.scrollTo(0, el.scrollHeight));
	await expect(sheet.getByLabel('Look only: never change files here')).toBeInViewport();
	await expect(sheet.getByRole('button', { name: 'Add', exact: true })).toBeInViewport();
	await sheet.getByRole('button', { name: 'Cancel' }).click();
	await expect(ph.locator('dialog[open]')).toHaveCount(0);
	// The folder cards fit the phone with no sideways scrolling, and a card's sheet is centred and scrolls too.
	expect(await ph.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	const card = ph.locator('#main .folder').filter({ hasText: 'Sheet movies' }).getByTestId('folder-open');
	await card.click();
	const settings = ph.locator('dialog[open]');
	await expect(settings.getByTestId('folder-settings')).toBeVisible();
	await centred(ph, settings);
	const scroll = settings.locator('.body');
	await scroll.evaluate((el) => el.scrollTo(0, el.scrollHeight));
	await expect(settings.getByTestId('folder-settings').locator('.only').last()).toBeInViewport();
	await settings.getByRole('button', { name: 'Close' }).click();
	await expect(card).toBeFocused();
	await ph.context().close();
});
