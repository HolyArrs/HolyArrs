import { expect, test, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';

// Settings layout (#2224): buttons keep their fill, help lines do not overlap, a long choice fits
// its box, and frosted Glass keeps the words off the card edges.
test.describe.configure({ mode: 'serial' });

let page: Page;
test.beforeAll(async ({ browser }) => {
	page = await (await browser.newContext({ viewport: { width: 1920, height: 1080 } })).newPage();
	await signIn(page, owner());
});
test.afterAll(async () => {
	await page.context().close();
});

test('a primary button standing directly in a form keeps its fill', async () => {
	await page.goto('/settings/api');
	const make = page.getByRole('button', { name: 'Make a key', exact: true }).first();
	await expect(make).toBeVisible();
	await expect(make).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
});

test('the name box beside it keeps its top border', async () => {
	await expect(page.locator('#key-label')).not.toHaveCSS('border-top-width', '0px');
});

test('the help lines in a row are drawn under each other', async () => {
	await page.goto('/settings/api');
	const on = page.getByTestId('seerr-on');
	const was = await on.isChecked();
	if (!was) await on.locator('xpath=..').click();
	const hints = page.getByTestId('seerr-side-movies').or(page.locator('[data-testid^="seerr-side-"]')).first().locator('.hint');
	await expect(hints.nth(1)).toBeVisible();
	const [a, b] = [await hints.nth(0).boundingBox(), await hints.nth(1).boundingBox()];
	expect(b!.y).toBeGreaterThanOrEqual(a!.y + a!.height - 1);
	if (!was) await on.locator('xpath=..').click();
});

test('a long choice fits its select', async () => {
	await page.goto('/settings/search');
	const select = page.locator('select').filter({ hasText: 'a season pack wins when they are equal' });
	const short = await select.evaluate((el: HTMLSelectElement) => {
		const long = [...el.options].find((o) => o.text.includes('when they are equal'))!;
		el.value = long.value;
		const probe = el.cloneNode(true) as HTMLSelectElement;
		probe.style.cssText = 'position:absolute;width:max-content!important;min-width:0!important;max-width:none!important';
		el.parentElement!.append(probe);
		probe.value = long.value;
		const need = probe.getBoundingClientRect().width;
		probe.remove();
		return need - el.getBoundingClientRect().width;
	});
	expect(short).toBeLessThanOrEqual(1);
});

test('frosted Glass pads each section', async () => {
	await page.goto('/settings/api');
	const section = page.locator('section.ui-settings').first();
	await expect(section).toBeVisible();
	await page.evaluate(() => document.documentElement.setAttribute('data-frosted', ''));
	await expect(section).toHaveCSS('padding-left', '18px');
});
