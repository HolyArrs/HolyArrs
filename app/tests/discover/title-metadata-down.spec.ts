import { expect, test } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';

// A Library title opens from what HolyArrs stores while the metadata server is down.

const tmdb = 900035;
const name = 'Marigold Bellows';

test('a Library title opens from its stored record while the metadata server is down', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	const { titles } = (await (await call('GET', '/titles')).json()) as { titles: { id: number; name: string; kind: string }[] };
	let id = titles.find((x) => x.kind === 'movie' && x.name === name)?.id;
	if (!id) {
		const added = await call('POST', '/titles', { id: `tmdb:${tmdb}`, search_on_add: false, keep_up_to_date: false, follow: false });
		expect(added.status(), await added.text()).toBe(201);
		id = ((await added.json()) as { title: { id: number } }).title.id;
	}
	const down = true;
	const answer = (r: import('@playwright/test').Route) => (down ? r.fulfill({ status: 503, json: { error: 'metadata server is down' } }) : r.continue());
	await page.route('**/api/v1/metadata/movie/**', answer);
	await page.route('**/api/v1/titles/lookup**', answer);
	await page.goto(`/library/${id}`);
	await expect(page.getByTestId('title-detail')).toBeVisible({ timeout: 20_000 });
	await expect(page.getByRole('heading', { name })).toBeVisible();
	await expect(page.getByTestId('details-offline')).toBeVisible();
	await expect(page.getByText(/Could not load this/)).toHaveCount(0);
	await page.screenshot({ path: process.env.SHOT_DIR + '/after-desktop.png' });
});
