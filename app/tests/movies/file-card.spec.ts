import { expect, test, type Page } from '@playwright/test';
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { noSidewaysScroll, openLibraryTab, owner, signIn } from '../helpers/helpers.ts';
import { tmp } from '../helpers/data-folder.ts';

const release = 'Iron.Lullaby.2015.REMASTERED.1080p.BluRay.DD5.1.x264-LAB.mkv';

/** movieWithFile imports a stand-in video into Iron Lullaby and returns the movie's id and the file's name in the Library. */
async function movieWithFile(page: Page): Promise<{ id: number; name: string }> {
	const me = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
	const call = (method: 'GET' | 'POST' | 'PUT', path: string, data?: unknown) => page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-CSRF-Token': me.csrf } });
	const dir = join(tmp, 'file-card');
	rmSync(dir, { recursive: true, force: true });
	mkdirSync(dir, { recursive: true });
	const path = join(dir, release);
	writeFileSync(path, 'stand-in video '.repeat(64));
	const folders = (await (await call('GET', '/settings/import-folders')).json()) as { extra_folders?: string[] };
	expect((await call('PUT', '/settings/import-folders', { extra_folders: [...(folders.extra_folders ?? []), dir] })).ok()).toBe(true);
	const added = await call('POST', '/titles', { id: 'tmdb:900011', search_on_add: false, keep_up_to_date: false, follow: false });
	expect(added.status(), await added.text()).toBe(201);
	const id = ((await added.json()) as { title: { id: number } }).title.id;
	// Renaming off keeps the long release name.
	const { naming } = (await (await call('GET', '/settings/naming')).json()) as { naming: Record<string, unknown> };
	expect((await call('PUT', '/settings/naming', { ...naming, rename_on_import: false })).ok()).toBe(true);
	const imported = await call('POST', '/manual-import', { items: [{ path, title_id: id, mode: 'move' }] });
	expect((await call('PUT', '/settings/naming', naming)).ok()).toBe(true);
	const [placed] = ((await imported.json()) as { results: { outcome: string; target?: string; error?: string }[] }).results;
	expect(placed.outcome, placed.error).toBe('placed');
	return { id, name: basename(placed.target ?? '') };
}

test('the File card shows a long name in full on tap and deletes the file once confirmed', async ({ page }) => {
	await signIn(page, owner());
	const { id, name } = await movieWithFile(page);
	await page.goto(`/library/${id}`);
	await openLibraryTab(page);

	const fileName = page.getByTestId('file-name');
	const cutOff = () => fileName.locator('span').evaluate((el) => el.scrollWidth > el.clientWidth);
	await expect(fileName).toHaveText(name);
	await expect(fileName).toHaveAttribute('aria-expanded', 'false');
	expect(await cutOff()).toBe(true);
	await fileName.click();
	await expect(fileName).toHaveAttribute('aria-expanded', 'true');
	expect(await cutOff()).toBe(false);
	await noSidewaysScroll(page);
	await fileName.click();
	expect(await cutOff()).toBe(true);

	await page.getByTestId('delete-file').click();
	await expect(page.getByText(`Delete ${name}? It goes to Recently deleted, where you can restore it.`)).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.getByTestId('ask-yes')).toBeHidden();
	await expect(fileName).toBeVisible();

	await page.getByTestId('delete-file').click();
	await page.getByTestId('ask-yes').click();
	await expect(page.getByTestId('file-name')).toHaveCount(0);
	await expect(page.getByTestId('delete-file')).toHaveCount(0);
});
