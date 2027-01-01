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
