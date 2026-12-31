import { expect, test, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { movieGridFixture } from '../helpers/movie-grid.ts';

const titlesOf = (kind: 'movie' | 'show' | 'artist') => Array.from({ length: 300 }, (_, i) => ({
	id: i + 1, kind, name: `Amber ${String(i + 1).padStart(4, '0')}`, year: 2024, ids: {}, keep_up_to_date: true, why_added: 'by_hand',
	stage: 'released', gate_open: true, gate_reason: '', artwork: [], genres: [], versions: [{ id: i + 1, label: 'Main', main: true }], slots: []
}));

async function serve(page: Page) {
	await page.route('**/api/v1/library/grid?**', (route) => route.fulfill({ json: movieGridFixture(new URL(route.request().url()), titlesOf('movie')) }));
	for (const kind of ['show', 'artist'] as const) await page.route((url) => url.pathname.endsWith('/api/v1/titles') && url.searchParams.get('kind') === kind, (route) => route.fulfill({ json: { titles: titlesOf(kind) } }));
}

/** Where the headings sit, what is above them, and what is painted along their middle. */
const headings = (page: Page) => page.locator('.library').evaluate((lib) => {
	const head = lib.querySelector('.rows > .lh, .rows > .row.head') as HTMLElement;
	const box = head.getBoundingClientRect();
	const bar = (lib.querySelector('[role="toolbar"]') as HTMLElement).getBoundingClientRect();
	const across = [0.02, 0.2, 0.4, 0.6, 0.8, 0.98].map((x) => document.elementFromPoint(box.left + box.width * x, box.top + box.height / 2));
	const cell = lib.querySelector('.entry :is(.lt, .name)') as HTMLElement;
	return {
		gap: Math.round(box.top - Math.max(0, bar.bottom)),
		covered: across.some((el) => !el || !head.contains(el)),
		aligned: Math.abs(cell.getBoundingClientRect().left - (head.querySelector('.sort') as HTMLElement).getBoundingClientRect().left) < 1
	};
});
const inPlace = { gap: 0, covered: false, aligned: true };

test('the column headings stay under the toolbar while a list scrolls, and still sort', async ({ page }) => {
	await signIn(page, owner());
	await serve(page);
	for (const kind of ['movie', 'show', 'artist']) {
		for (const view of ['rows', 'table']) {
			await page.goto(`/library?kind=${kind}&layout=${view}&sort=name`);
			await expect(page.locator('.library .entry').first()).toBeVisible();
			await page.evaluate(() => window.scrollTo(0, 2500));
			await expect.poll(() => headings(page), { message: `${kind} ${view}` }).toEqual(inPlace);
		}
	}

	await page.goto('/library?kind=movie&layout=rows&sort=name');
	await expect(page.locator('.library .entry').first()).toBeVisible();
	await page.evaluate(() => window.scrollTo(0, 2500));
	await page.getByTestId('library-select').click();
	await page.locator('.library .entry').nth(20).click();
	await expect(page.getByTestId('select-bar')).toBeVisible();
	await expect.poll(() => headings(page)).toEqual(inPlace);

	await page.locator('.rows > .lh').getByRole('button', { name: /^Title/ }).click();
	await expect(page).toHaveURL(/dir=desc/);
});

test('the headings stay below a toolbar that takes two rows', async ({ page }) => {
	await signIn(page, owner());
	await serve(page);
	await page.route('**/api/v1/library/leaving-soon', (route) => route.fulfill({ json: { titles: [{ id: 1 }] } }));
	for (const [width, view] of [[820, 'table'], [1194, 'rows'], [1194, 'table']] as const) {
		await page.setViewportSize({ width, height: 800 });
		await page.goto(`/library?kind=movie&layout=${view}&sort=name`);
		await expect(page.getByTestId('library-leaving-top')).toBeVisible();
		await expect(page.locator('.library .entry').first()).toBeVisible();
		if (width === 820) expect((await page.locator('.library [role="toolbar"]').first().boundingBox())!.height).toBeGreaterThan(100);
		await page.evaluate(() => window.scrollTo(0, 2500));
		await expect.poll(() => headings(page), { message: `${view} at ${width}` }).toEqual(inPlace);
	}
});

test('a row or a control reached by keyboard is not left behind the headings', async ({ page }) => {
	await signIn(page, owner());
	await serve(page);
	await page.goto('/library?kind=movie&layout=rows&sort=name');
	const row = page.locator('.library [data-title-id="60"]');
	await page.locator('.library .entry').first().waitFor();
	await page.evaluate(() => window.scrollTo(0, 3000));
	await expect(row).toBeAttached();
	const clear = (sel: string) => page.evaluate((s) => document.querySelector(s)!.getBoundingClientRect().top >= document.querySelector('.rows > .lh')!.getBoundingClientRect().bottom, sel);
	await row.focus();
	for (let i = 0; i < 12; i++) await page.keyboard.press('ArrowUp');
	await expect(page.locator('.library [data-title-id="48"]')).toBeFocused();
	expect(await clear('.library .entry:focus')).toBe(true);
	await page.evaluate(() => window.scrollBy(0, 400));
	await page.locator('.library [data-title-id="48"] .acts button').first().focus();
	expect(await clear('.library .entry .acts button:focus')).toBe(true);
});

test('a narrow window keeps the headings at the top, a phone has none', async ({ page }) => {
	await signIn(page, owner());
	await serve(page);
	await page.setViewportSize({ width: 740, height: 800 });
	await page.goto('/library?kind=movie&layout=rows&sort=name');
	await expect(page.locator('.library .entry').first()).toBeVisible();
	await page.evaluate(() => window.scrollTo(0, 2500));
	await expect.poll(() => headings(page)).toEqual(inPlace);
	await page.setViewportSize({ width: 375, height: 800 });
	await expect(page.locator('.rows > .lh')).toHaveCount(0);
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
