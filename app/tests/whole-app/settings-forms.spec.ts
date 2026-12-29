import { expect, test, type Page } from '@playwright/test';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';

// The pop-up forms in Settings: the first box is ready to type in, focus goes back to the button that
// opened it, typed words are not lost to a stray tap or Escape, and the list behind keeps its place.

let page: Page;
const names = ['Forms one', 'Forms two'];
test.beforeAll(async ({ browser }) => {
	page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
	await signIn(page, owner());
	const { csrf } = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
	const post = async (path: string, data: unknown) => {
		const made = await page.request.post(`/api/v1${path}`, { headers: { 'X-CSRF-Token': csrf }, data });
		if (!made.ok() && !/that name/.test(await made.text())) throw new Error(`${path}: ${await made.text()}`);
	};
	await post('/downloaders', { name: 'Forms', kind: 'transmission', url: 'http://10.99.99.1:9091', allow_local_network: true, category: 'forms' });
	await post('/media-servers', { name: 'Forms', kind: 'jellyfin', url: 'http://10.99.99.1:8096', token: 'abc', allow_local_network: true });
	await post('/alerts', { name: 'Forms', kind: 'discord', enabled: true, moments: [], url: 'https://discord.com/api/webhooks/123/abc' });
	const { kinds } = (await (await page.request.get('/api/v1/subtitle-sites/kinds')).json()) as { kinds: { kind: string; needs_account: boolean; later: boolean }[] };
	const site = kinds.find((k) => !k.needs_account && !k.later)!;
	await post('/subtitle-sites', { kind: site.kind, name: 'Forms', url: 'http://10.99.99.1:9', priority: 25, allow_local_network: true, enabled: false, limits: { gap_ms: 10, per_window: 60, window_seconds: 3600, downloads_per_day: 0 } });
	const { library_folders: folders } = (await (await page.request.get('/api/v1/library-folders')).json()) as { library_folders: { id: number; kind: string }[] };
	await post('/outside-lists', { name: 'Forms', kind: 'tmdb_list', title_kind: 'movie', ref: '1', library_folder_id: folders.find((f) => f.kind === 'movie')!.id, enabled: false, sync_every_hours: 12 });
	const { sources } = (await (await page.request.get('/api/v1/sources')).json()) as { sources: { name: string }[] };
	for (const [i, name] of names.entries()) {
		if (sources.some((x) => x.name === name)) continue;
		const made = await page.request.post('/api/v1/sources', { headers: { 'X-CSRF-Token': csrf }, data: { name, url: `http://10.99.99.${i + 1}:9/api`, api_key: 'abc', format: 'newznab', protocol: 'usenet', priority: 25, allow_local_network: true } });
		expect(made.ok(), await made.text()).toBe(true);
	}
});
test.beforeEach(async () => {
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/settings/sources');
});
test.afterAll(async () => {
	await page.context().close();
});

const row = (name: string) => page.getByTestId('source').filter({ hasText: name });
const change = (name: string) => row(name).getByRole('button', { name: 'Change' });
const form = () => page.getByRole('dialog', { name: /^(Change |Add an Indexer)/ });
const question = () => page.getByRole('dialog').filter({ hasText: 'Leave without saving?' });
const outside = () => page.mouse.click(8, 450);

test('the form opens with its first box focused, and the list behind keeps its place', async () => {
	await change(names[1]).click();
	await expect(form().getByLabel('Name', { exact: true })).toBeFocused();
	await expect(row(names[1])).toHaveCount(1);
});

for (const way of ['Cancel', 'Escape', 'Close', 'outside'] as const) {
	test(`focus goes back to Change after ${way}`, async () => {
		await change(names[1]).focus();
		await page.keyboard.press('Enter');
		await expect(form()).toBeVisible();
		if (way === 'Escape') await page.keyboard.press('Escape');
		else if (way === 'outside') await outside();
		else await form().getByRole('button', { name: way, exact: true }).click();
		await expect(form()).toHaveCount(0);
		await expect(change(names[1])).toBeFocused();
	});
}

test('focus goes back to Change after Save', async () => {
	await change(names[1]).click();
	await form().getByLabel('Name', { exact: true }).fill('Forms two');
	await form().getByRole('button', { name: 'Save', exact: true }).click();
	await expect(form()).toHaveCount(0);
	await expect(change(names[1])).toBeFocused();
});

test('focus goes back to Add an Indexer', async () => {
	const add = page.getByRole('button', { name: 'Add an Indexer' });
	await add.click();
	await page.keyboard.press('Escape');
	await expect(form()).toHaveCount(0);
	await expect(add).toBeFocused();
});

for (const [path, row] of [
	['downloaders', 'downloader'],
	['media-servers', 'media-server'],
	['alerts', 'alert'],
	['outside-lists', 'outside-list'],
	['subtitles', 'subtitle-site']
]) {
	test(`${path}: focus goes in and back, and typed words are kept`, async () => {
		await page.goto(`/settings/${path}`);
		const button = page.getByTestId(row).filter({ hasText: 'Forms' }).getByRole('button', { name: /^Change/ });
		await button.click();
		const name = page.getByRole('dialog', { name: 'Change Forms' }).getByLabel('Name', { exact: true });
		await expect(name).toBeFocused();
		await name.fill('Half typed');
		await page.keyboard.press('Escape');
		await question().getByRole('button', { name: 'Stay', exact: true }).click();
		await expect(question()).toHaveCount(0);
		await expect(name).toHaveValue('Half typed');
		await outside();
		await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
		await expect(page.getByRole('dialog')).toHaveCount(0);
		await expect(button).toBeFocused();
	});
}

test('a clean-up rule half filled in asks too', async () => {
	await page.goto('/settings/cleanup');
	await page.getByRole('button', { name: 'New rule' }).click();
	await expect(page.getByTestId('cleanup-name')).toBeFocused();
	await page.getByTestId('cleanup-name').fill('Half typed');
	await page.keyboard.press('Escape');
	await question().getByRole('button', { name: 'Stay', exact: true }).click();
	await expect(page.getByTestId('cleanup-name')).toHaveValue('Half typed');
});

for (const way of ['a link in the form', 'Back'] as const) {
	test(`typed words are kept until you say so: ${way}`, async () => {
		await page.goto('/settings/alerts');
		await page.getByRole('link', { name: 'Indexers', exact: true }).first().click();
		await expect(page).toHaveURL(/\/settings\/sources$/);
		await page.getByRole('button', { name: 'Add an Indexer' }).click();
		const name = form().getByLabel('Name', { exact: true });
		await name.fill('Half typed');
		const leave = async () => (way === 'Back' ? page.evaluate(() => history.back()) : form().getByTestId('sources-builtin-link').click());
		await leave();
		await question().getByRole('button', { name: 'Stay', exact: true }).click();
		await expect(question()).toHaveCount(0);
		await expect(name).toHaveValue('Half typed');
		await expect(page).toHaveURL(/\/settings\/sources$/);
		await leave();
		await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
		await expect(page).toHaveURL(way === 'Back' ? /\/settings\/alerts$/ : /\/add-ons\/indexers$/);
	});
}

test('a media server card reads its libraries again after a change', async () => {
	let title = 'Old films';
	await page.route(/\/api\/v1\/media-servers\/\d+\/libraries$/, (r) => r.fulfill({ json: { libraries: [{ key: '1', title, kind: 'movie' }] } }));
	await page.goto('/settings/media-servers');
	const card = page.getByTestId('media-server').filter({ hasText: 'Forms' });
	await card.getByTestId('owned-toggle').click();
	await expect(card).toContainText('Old films');
	title = 'New films';
	await card.getByRole('button', { name: 'Change', exact: true }).click();
	await page.locator('form.sc-form').getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(card).not.toContainText('Old films');
	await card.getByTestId('owned-toggle').click();
	await expect(card).toContainText('New films');
	await page.unroute(/\/api\/v1\/media-servers\/\d+\/libraries$/);
});

for (const way of ['Escape', 'Close', 'outside'] as const) {
	test(`typed words are kept until you say so: ${way}`, async () => {
		const leave = async () => (way === 'Escape' ? page.keyboard.press('Escape') : way === 'outside' ? outside() : form().getByRole('button', { name: 'Close', exact: true }).click());
		await change(names[0]).click();
		await form().getByLabel('Name', { exact: true }).fill('Half typed');
		await leave();
		await question().getByRole('button', { name: 'Stay', exact: true }).click();
		await expect(question()).toHaveCount(0);
		await expect(form().getByLabel('Name', { exact: true })).toHaveValue('Half typed');
		await leave();
		await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
		await expect(form()).toHaveCount(0);
		await expect(change(names[0])).toBeFocused();
		// A form opened after that starts clean and closes without a question.
		await change(names[0]).click();
		await expect(form().getByLabel('Name', { exact: true })).toHaveValue(names[0]);
		await page.keyboard.press('Escape');
		await expect(form()).toHaveCount(0);
	});
}

test('Escape pressed again and again never drops typed words', async () => {
	await change(names[0]).click();
	const name = form().getByLabel('Name', { exact: true });
	await name.fill('Half typed');
	// The browser holds back one Escape in a row for a page and closes the dialog itself on a later one.
	for (let i = 1; i <= 6; i++) {
		await page.keyboard.press('Escape');
		await expect(question()).toHaveCount(i % 2);
		await expect(name, `after Escape ${i}`).toHaveValue('Half typed');
	}
	await page.keyboard.press('Escape');
	await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
	await expect(form()).toHaveCount(0);
	await expect(change(names[0])).toBeFocused();
});

test('a tag taken off with a press counts as a change', async () => {
	await change(names[0]).click();
	const tags = form().getByPlaceholder('Type a tag, then Enter');
	await tags.fill('keepme');
	await tags.press('Enter');
	await form().getByRole('button', { name: 'Save', exact: true }).click();
	await expect(form()).toHaveCount(0);
	await change(names[0]).click();
	await form().getByRole('button', { name: 'Remove keepme', exact: true }).click();
	await outside();
	await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
	await expect(form()).toHaveCount(0);
	await change(names[0]).click();
	await expect(form().getByRole('button', { name: 'Remove keepme', exact: true })).toHaveCount(1);
	await page.keyboard.press('Escape');
	await expect(form()).toHaveCount(0);
});

test('a question still open when the save lands goes away', async () => {
	let go = () => {};
	const held = new Promise<void>((r) => (go = r));
	await page.route(/\/api\/v1\/sources\/\d+$/, async (r) => (r.request().method() === 'PUT' ? (await held, r.continue()) : r.continue()));
	await change(names[0]).click();
	await form().getByLabel('Name', { exact: true }).fill(names[0]);
	await form().getByRole('button', { name: 'Save', exact: true }).click();
	await page.keyboard.press('Escape');
	await expect(question()).toHaveCount(1);
	go();
	await expect(form()).toHaveCount(0);
	await expect(question()).toHaveCount(0);
	await page.unroute(/\/api\/v1\/sources\/\d+$/);
});

test('the pop-up keeps its title and boxes while it closes', async () => {
	await change(names[0]).click();
	const seen = await form().evaluate(async (el) => {
		const title = el.querySelector('h2')!.textContent;
		[...el.querySelectorAll('button')].find((b) => b.textContent!.trim() === 'Cancel')!.click();
		const out: string[] = [];
		while ((el as HTMLDialogElement).open) {
			if (el.querySelector('h2')!.textContent !== title || !el.querySelector('form')) out.push(el.querySelector('h2')!.textContent!);
			await new Promise((r) => requestAnimationFrame(r));
		}
		return out;
	});
	expect(seen).toEqual([]);
});

test('Tab reaches the buttons in the order they are drawn, both ways round', async () => {
	for (const dir of ['ltr', 'rtl']) {
		await page.evaluate((d) => document.documentElement.setAttribute('dir', d), dir);
		await change(names[0]).click();
		const x = await form().evaluate((el) => [...el.querySelectorAll('.ui-actions button')].map((b) => b.getBoundingClientRect().x));
		expect(x.length).toBeGreaterThan(1);
		expect(x).toEqual([...x].sort((a, b) => (dir === 'ltr' ? a - b : b - a)));
		await page.keyboard.press('Escape');
		await expect(form()).toHaveCount(0);
	}
	await page.evaluate(() => document.documentElement.removeAttribute('dir'));
});

test('frosted Glass draws one frame around a pop-up form', async () => {
	await change(names[0]).click();
	await page.evaluate(() => document.documentElement.setAttribute('data-frosted', ''));
	await expect(form().locator('section.ui-settings').first()).toHaveCSS('box-shadow', 'none');
});

test('a phone fits the pop-up form and its question', async () => {
	await page.setViewportSize({ width: 390, height: 844 });
	await change(names[0]).click();
	await form().getByLabel('Name', { exact: true }).fill('Half typed');
	await noSidewaysScroll(page);
	await page.keyboard.press('Escape');
	await expect(question().getByRole('button', { name: 'Stay', exact: true })).toBeInViewport();
	await question().getByRole('button', { name: 'Leave without saving', exact: true }).click();
	await expect(form()).toHaveCount(0);
});
