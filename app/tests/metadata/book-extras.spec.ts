import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { api } from '../helpers/api.ts';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';

// Books are held back: run with HOLYARRS_FLAGS=books and without, both must pass.
const booksOn = !!process.env.HOLYARRS_FLAGS?.split(',').includes('books');
const cover = '/api/v1/artwork/img/book/bk-salt-lantern/500.webp?v=c1';

test('Your own keys offers book details as an extra only while books are on', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	expect((await page.request.get(cover)).status(), 'a book cover').toBe(booksOn ? 200 : 404);
	try {
		// "All" is the four extras from before books: it never ticks this one.
		await call('PUT', '/settings/metadata', { mode: 'own', extras: true });
		const box = page.getByRole('checkbox', { name: 'Book and author details and covers' });
		for (const width of [1280, 390]) {
			await page.setViewportSize({ width, height: width > 500 ? 900 : 844 });
			await page.goto('/settings/tmdb');
			const extras = page.getByRole('group', { name: 'Get these from the HolyArrs server' });
			await expect(extras.getByRole('checkbox', { checked: true })).toHaveCount(4);
			await expect(extras.getByRole('checkbox')).toHaveCount(booksOn ? 5 : 4);
			await noSidewaysScroll(page);
			if (!booksOn) {
				await expect(page.getByRole('main')).not.toContainText(/\bbooks?\b/i);
				continue;
			}
			await expect(box).not.toBeChecked();
			await expect(page.locator('#metadata-off')).toContainText('Book and author details and covers');
			await box.check();
			await expect(page.locator('#metadata-off')).not.toContainText('Book and author details and covers');
			await page.reload();
			await expect(box).toBeChecked();
			const axe = await new AxeBuilder({ page }).include('#metadata-mode').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
			expect(axe.violations.map((v) => `${v.id}: ${v.help}`)).toEqual([]);
			await box.uncheck();
			await expect(page.locator('#metadata-off')).toContainText('Book and author details and covers');
		}
	} finally {
		await call('PUT', '/settings/metadata', { mode: 'full', extras: false });
	}
});
