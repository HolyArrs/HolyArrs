import { expect, test } from '@playwright/test';
import { mkdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { tmp } from '../helpers/data-folder.ts';

// Settings > Folders with the books switch on: one kind of folder for ebooks and audiobooks, without the choices
// that only fit video or music. Run with tests/setups/books.config.ts; books-off.spec.ts is the other half.
for (const [name, width] of [['desktop', 1280], ['phone', 390]] as const) {
	test(`add a books folder and open its settings, ${name}`, async ({ browser }) => {
		const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
		const path = join(tmp, `books-${name}`);
		const label = `Books ${name}`;
		rmSync(path, { recursive: true, force: true });
		await signIn(page, owner());

		await page.goto('/settings/library-folders');
		await page.getByRole('button', { name: 'Add a folder' }).click();
		const sheet = page.locator('dialog[open]');
		await expect(sheet.getByLabel('Quality')).toBeVisible();
		await sheet.getByLabel('Holds').selectOption({ label: 'Books' });
		await expect(sheet.getByText('Ebooks and audiobooks go in the same folder')).toBeVisible();
		await expect(sheet.getByLabel('Quality')).toHaveCount(0);
		await expect(sheet.getByLabel('Folder path')).toHaveAttribute('placeholder', '/data/media/books');
		await axe(page, `add a books folder, ${name}`, { include: 'dialog[open]' });

		// The folder is checked before it is saved.
		await sheet.getByLabel('Folder path').fill(path);
		await sheet.getByRole('textbox', { name: /^Name/ }).fill(label);
		await sheet.getByRole('button', { name: 'Add', exact: true }).click();
		await expect(sheet.getByRole('alert')).toContainText(`Add a volume like ${path}:/books`);
		mkdirSync(path, { recursive: true });
		await sheet.getByRole('button', { name: 'Add', exact: true }).click();
		await expect(sheet).toHaveCount(0);

		const group = page.locator('.fl-group').filter({ has: page.getByRole('heading', { name: 'Books' }) });
		const card = group.locator('.folder').filter({ hasText: label });
		await expect(card.getByTestId('folder-kind')).toHaveText('For books');
		await expect(card).toContainText('Instant, no extra space');
		await expect(card).not.toContainText('Quality');
		await noSidewaysScroll(page);
		await axe(page, `the folder cards, ${name}`, { include: '.fl-groups' });

		await card.getByTestId('folder-open').click();
		const settings = page.getByTestId('folder-settings');
		await expect(page.locator('dialog[open]')).toContainText('For books');
		await expect(settings.getByRole('button', { name: 'Rename' })).toBeVisible();
		await expect(settings.getByTestId('folder-tags')).toBeVisible();
		await expect(settings.getByTestId('folder-look-only')).toBeVisible();
		for (const id of ['folder-quality', 'folder-audio', 'folder-process', 'folder-flat']) await expect(settings.getByTestId(id)).toHaveCount(0);
		await expect(settings.getByRole('button', { name: 'Check files against disk' })).toBeVisible();
		await settings.getByRole('button', { name: 'Check again' }).click();
		await expect(page.getByText('Folder checked')).toBeVisible();
		await axe(page, `a books folder's settings, ${name}`, { include: 'dialog[open]' });
		await page.keyboard.press('Escape');

		// Settings > Libraries has a card for it and a tab for its kind.
		await page.goto('/settings/libraries');
		await page.getByTestId('library-cards').getByRole('radio', { name: 'Books' }).click();
		const link = page.getByTestId('library-card').filter({ hasText: label });
		await expect(link).toContainText('Books');
		await expect(page.getByTestId('library-card').filter({ hasText: 'Movies' })).toHaveCount(0);
		await noSidewaysScroll(page);
		await link.click();
		await expect(page.getByTestId('folder-settings')).toBeVisible();

		// Removing it leaves the folder on disk and removes its card (and the group when no other books folder stays).
		const call = await api(page);
		const all = ((await (await call('GET', '/library-folders')).json()) as { library_folders: { id: number; kind: string; path: string }[] }).library_folders;
		expect((await call('DELETE', `/library-folders/${all.find((f) => f.path === path)!.id}`)).status()).toBe(204);
		await page.goto('/settings/library-folders');
		await expect(page.locator('.fl-group').first()).toBeVisible();
		await expect(card).toHaveCount(0);
		if (all.filter((f) => f.kind === 'book' && f.path !== path).length === 0) await expect(group).toHaveCount(0);
		await page.context().close();
	});
}
