import { expect, test } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';

type Settings = { movies: boolean; shows: boolean };

// Theme songs (held back, on in the test server): both kinds start off, and
// each switch saves only itself. Nothing is looked up: no title is asked for
// and both are off again at the end, so later imports reach no provider.
test('Theme songs start off and each kind saves on its own', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	const read = async () => (await (await page.request.get('/api/v1/settings/theme-songs')).json()) as Settings;
	try {
		expect(await read()).toEqual({ movies: false, shows: false });

		await page.goto('/settings/library-folders');
		const card = page.getByTestId('theme-songs');
		await expect(card).toBeVisible();
		await expect(card.getByTestId('theme-songs-fill')).toHaveCount(0);

		await card.getByTestId('theme-songs-movies').check();
		await expect.poll(read).toEqual({ movies: true, shows: false });
		await expect(card.getByTestId('theme-songs-fill')).toBeVisible();

		await card.getByTestId('theme-songs-shows').check();
		await expect.poll(read).toEqual({ movies: true, shows: true });

		await card.getByTestId('theme-songs-movies').uncheck();
		await expect.poll(read).toEqual({ movies: false, shows: true });

		await page.reload();
		await expect(page.getByTestId('theme-songs-movies')).not.toBeChecked();
		await expect(page.getByTestId('theme-songs-shows')).toBeChecked();
	} finally {
		expect((await call('PUT', '/settings/theme-songs', { movies: false, shows: false })).ok()).toBeTruthy();
	}
});
