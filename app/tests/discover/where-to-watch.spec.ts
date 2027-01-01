// Explore's Where to watch filter: a person picks the streaming services they have, and the grid shows only what is on them.
import { expect, test, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';

const names = ['Netflix', 'Prime Video', 'Disney+', 'Max', 'Apple TV+', 'Hulu', 'Peacock', 'Shudder'];
const services = names.map((name, i) => ({ id: i + 1, name, priority: i }));
const film = { tmdb_id: '9900001', kind: 'movie', name: 'Catalog film', year: 2020, poster: null, in_library: false };

/** Stands in for the catalog and keeps the address of every read. */
async function catalog(page: Page) {
	const asked: URLSearchParams[] = [];
	await page.route('**/api/v1/explore/catalog*', (r) => {
		asked.push(new URL(r.request().url()).searchParams);
		return r.fulfill({ json: { items: [film], next: 0 } });
	});
	return asked;
}

async function openWhere(page: Page) {
	await page.getByRole('button', { name: /^Filters/ }).click();
	const panel = page.getByTestId('catalog-filters');
	await panel.getByRole('tab', { name: 'Where to watch' }).click();
	return panel;
}

test('picking services filters the grid and is remembered', async ({ page }) => {
	await page.route('**/api/v1/watch-services*', (r) => r.fulfill({ json: { region: 'US', services } }));
	const asked = await catalog(page);
	await signIn(page, owner());
	await page.goto('/explore?type=movies');
	let panel = await openWhere(page);
	await expect(panel.getByText('United States')).toBeVisible();
	const mine = panel.getByRole('switch', { name: 'On my services' });
	await expect(mine).toBeDisabled();
	const row = panel.getByRole('button', { name: 'Netflix', exact: true });
	const before = (await row.boundingBox())!.y;
	await row.click();
	// The first pick turns the filter on and leaves the list where it was.
	await expect(mine).toBeChecked();
	expect((await row.boundingBox())!.y).toBe(before);
	// One past the best known few is found by its name.
	await expect(panel.getByRole('button', { name: 'Shudder', exact: true })).toHaveCount(0);
	await panel.getByRole('searchbox', { name: 'Search services' }).fill('shud');
	const shudder = panel.getByRole('button', { name: 'Shudder', exact: true });
	await shudder.click();
	// One switched off by mistake stays in the list.
	await panel.getByRole('searchbox', { name: 'Search services' }).fill('');
	await shudder.click();
	await expect(shudder).toHaveAttribute('aria-pressed', 'false');
	await shudder.click();
	const fresh = page.waitForRequest((r) => r.url().includes('/explore/new/services') && new URL(r.url()).searchParams.get('services') === '1|8');
	const head = page.waitForRequest((r) => r.url().includes('/explore/head') && new URL(r.url()).searchParams.get('services') === '1|8');
	await page.getByRole('button', { name: 'Show results' }).click();
	await expect(page.getByTestId('catalog').getByText('Catalog film')).toBeVisible();
	// The rows built from the services are read again.
	await head;
	await fresh;
	expect(asked.at(-1)?.get('services')).toBe('1|8');
	expect(asked.at(-1)?.get('region')).toBe('US');
	await expect(page).toHaveURL(/mine=true/);

	// Clear all takes the filter away, not the services.
	await page.getByRole('button', { name: /^Filters/ }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Clear all' }).click();
	await expect(page).not.toHaveURL(/mine=true/);
	await page.reload();
	panel = await openWhere(page);
	await expect(panel.getByRole('button', { name: 'Netflix', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await expect(panel.getByRole('button', { name: 'Shudder', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await panel.getByRole('switch', { name: 'On my services' }).click();
	await page.getByRole('button', { name: 'Show results' }).click();
	await expect.poll(() => asked.at(-1)?.get('services')).toBe('1|8');
});

test('a list that does not load can be read again', async ({ page }) => {
	let up = false;
	await page.route('**/api/v1/watch-services*', (r) => (up ? r.fulfill({ json: { region: 'US', services } }) : r.fulfill({ status: 502, json: { error: 'down' } })));
	await catalog(page);
	await signIn(page, owner());
	await page.goto('/explore?type=movies');
	const panel = await openWhere(page);
	await expect(panel.getByText('Could not load the streaming services.')).toBeVisible();
	up = true;
	await panel.getByRole('button', { name: 'Try again' }).click();
	await expect(panel.getByRole('button', { name: 'Netflix', exact: true })).toBeVisible();
});

test('a saved address does not claim a filter when no service is picked', async ({ page }) => {
	await page.route('**/api/v1/watch-services*', (r) => r.fulfill({ json: { region: 'US', services } }));
	const asked = await catalog(page);
	await signIn(page, owner());
	// What was picked on another device stays: this one says only its country.
	const head = page.waitForRequest((r) => r.url().includes('/explore/head'));
	await page.goto('/explore?type=movies&mine=true');
	const sent = new URL((await head).url()).searchParams;
	expect([sent.has('services'), sent.get('region')]).toEqual([false, 'US']);
	await expect(page.getByRole('button', { name: 'Filters', exact: true })).toBeVisible();
	await expect(page.getByTestId('catalog')).toHaveCount(0);
	expect(asked).toEqual([]);
});
