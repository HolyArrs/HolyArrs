import { expect, test } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { owner, signIn } from '../helpers/helpers.ts';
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
