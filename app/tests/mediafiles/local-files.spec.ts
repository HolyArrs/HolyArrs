import { expect, test, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { mkdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { tmp } from '../helpers/data-folder.ts';

type LocalFiles = { enabled: boolean; nfo: boolean; artwork: string[]; language: string; fallback_language: string; folders: Record<string, { nfo: boolean; artwork: string[] }> };

async function choices(page: Page): Promise<LocalFiles> {
	return (await (await page.request.get('/api/v1/settings/local-files')).json()) as LocalFiles;
}

// Artwork and details files (held back, on in the test server): off until
// turned on, each control saves only its own choice, and saving the Naming
// form around it never touches these choices.
test('Artwork and details files start off and save one choice at a time', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	expect((await call('PUT', '/settings/local-files', { enabled: false, nfo: true, artwork: ['poster', 'fanart', 'banner', 'clearlogo', 'season_poster', 'episode_thumb'], language: 'en', fallback_language: 'en' })).ok()).toBeTruthy();

	await page.goto('/settings/naming');
	const card = page.locator('#saved-files');
	await expect(card.getByText('Artwork and details files').first()).toBeVisible();
	const enabled = card.getByTestId('local-files-enabled');
	await expect(enabled).not.toBeChecked();
	await expect(card.getByTestId('local-files-fill')).toHaveCount(0);

	await card.getByTestId('local-files-art-banner').uncheck();
	await expect.poll(async () => (await choices(page)).artwork).not.toContain('banner');
	expect((await choices(page)).enabled).toBe(false);

	await card.getByLabel('Language').selectOption('de');
	await card.getByLabel('If missing, use').selectOption('');
	await expect.poll(async () => (await choices(page)).fallback_language).toBe('');

	await enabled.check();
	await expect.poll(async () => (await choices(page)).enabled).toBe(true);
	await expect(card.getByTestId('local-files-fill')).toBeVisible();
	const now = await choices(page);
	expect(now.language).toBe('de');
	expect(now.artwork).toEqual(['poster', 'fanart', 'clearlogo', 'season_poster', 'episode_thumb']);

	// Another tab turns it off; the page's next save sends only the NFO choice.
	expect((await call('PUT', '/settings/local-files', { enabled: false })).ok()).toBeTruthy();
	await card.getByTestId('local-files-nfo').uncheck();
	await expect.poll(async () => (await choices(page)).nfo).toBe(false);
	expect((await choices(page)).enabled).toBe(false);

	// The Naming form's own Save leaves these choices as they are.
	await page.getByLabel('Keep deleted files for').fill('9');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Naming settings saved')).toBeVisible();
	const after = await choices(page);
	expect(after).toMatchObject({ enabled: false, nfo: false, language: 'de', fallback_language: '' });

	await page.reload();
	await expect(card.getByTestId('local-files-nfo')).not.toBeChecked();
	await expect(card.getByLabel('Language')).toHaveValue('de');
	expect((await call('PUT', '/settings/local-files', { nfo: true, language: 'en', fallback_language: 'en', artwork: ['poster', 'fanart', 'banner', 'clearlogo', 'season_poster', 'episode_thumb'] })).ok()).toBeTruthy();
});

// A folder's own choice starts from the general one and each box changes
// only its own field, even when another page changed a different field.
test('A Library folder keeps its own artwork and details choice, one field at a time', async ({ page }) => {
	const lib = join(tmp, 'local-files-library');
	rmSync(lib, { recursive: true, force: true });
	mkdirSync(lib, { recursive: true });
	await signIn(page, owner());
	const call = await api(page);
	const made = await call('POST', '/library-folders', { path: lib, kind: 'movie', label: 'Saved files library' });
	expect(made.ok()).toBeTruthy();
	const id = String(((await made.json()) as { id: number }).id);
	expect((await call('PUT', '/settings/local-files', { nfo: true, artwork: ['poster', 'fanart'], folders: { [id]: null } })).ok()).toBeTruthy();

	await page.goto('/settings/naming');
	const folders = page.locator('#saved-files').getByTestId('local-files-folders');
	const row = folders.locator('.lf-folder').filter({ hasText: 'Saved files library' });
	await row.getByRole('checkbox').first().check();
	await expect.poll(async () => (await choices(page)).folders[id]).toEqual({ nfo: true, artwork: ['poster', 'fanart'] });

	// Another page turns its NFO off; this page then drops the poster only.
	expect((await call('PUT', '/settings/local-files', { folders: { [id]: { nfo: false } } })).ok()).toBeTruthy();
	await row.getByLabel('Poster', { exact: true }).uncheck();
	await expect.poll(async () => (await choices(page)).folders[id]).toEqual({ nfo: false, artwork: ['fanart'] });

	await row.getByRole('checkbox').first().uncheck();
	await expect.poll(async () => (await choices(page)).folders[id]).toBeUndefined();
});
