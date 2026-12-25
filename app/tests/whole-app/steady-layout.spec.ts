import { devices, expect, test, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';

// Pressing a control must not move the controls around it, and a page must not jump as it loads.
const places = (page: Page, sel: string) => page.locator(sel).evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return [Math.round(r.x), Math.round(r.width)]; }));

test('the Library toolbar stays put when the view changes', async ({ page }) => {
	await signIn(page, owner());
	await page.goto('/library?kind=movie');
	const parts = '[data-testid="library-view"] button[role="radio"], #library-find, [data-testid="library-find"]';
	const views = page.getByRole('radiogroup', { name: 'View' });
	await views.getByRole('radio', { name: 'Rows' }).click();
	const before = await places(page, parts);
	expect(before.length).toBeGreaterThan(4);
	for (const name of ['Banners', 'Posters', 'Overview', 'Rows']) {
		await views.getByRole('radio', { name }).click();
		await expect.poll(() => places(page, parts), { message: name }).toEqual(before);
	}
});

test('the Search tabs stay put when the type changes', async ({ page }) => {
	await signIn(page, owner());
	await page.goto('/search?q=a');
	const tabs = page.getByTestId('search-scope');
	await expect(tabs).toBeVisible();
	const before = await places(page, '[data-testid="search-scope"] button');
	for (const name of await tabs.getByRole('radio').allInnerTexts()) {
		await tabs.getByRole('radio', { name }).click();
		await expect.poll(() => places(page, '[data-testid="search-scope"] button'), { message: name }).toEqual(before);
	}
});

test('phone pages do not jump as they load', async ({ browser }) => {
	const ctx = await browser.newContext({ ...devices['Pixel 7'] });
	const page = await ctx.newPage();
	await signIn(page, owner());
	await page.addInitScript(() => {
		const w = window as unknown as { shift: number };
		w.shift = 0;
		new PerformanceObserver((l) => { for (const e of l.getEntries()) w.shift += (e as unknown as { value: number }).value; }).observe({ type: 'layout-shift', buffered: true });
	});
	for (const url of ['/library?kind=movie', '/downloads/history', '/settings/libraries']) {
		await page.goto(url);
		await page.waitForLoadState('networkidle');
		await page.waitForTimeout(500);
		// 0.1 is where a jump becomes noticeable (web.dev, Cumulative Layout Shift); these pages sat at 0.07 to 0.36.
		expect(await page.evaluate(() => (window as unknown as { shift: number }).shift), url).toBeLessThan(0.05);
	}
	await ctx.close();
});
