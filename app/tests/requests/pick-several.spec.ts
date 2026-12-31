import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Browser, type Page } from '@playwright/test';
import { api, type Call } from '../helpers/api.ts';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { card, fresh } from './support.ts';

// Several requests ticked on the Requests page and answered together, at phone
// width first. A member of its own asks for movies only this file uses.
test.describe.configure({ mode: 'serial' });

const movies = { bobbin: 900611, tallow: 900612, sorrel: 900613, walnut: 900614, mallow: 900615 };
const names = { bobbin: 'Bobbin Estuary', tallow: 'Tallow Quadrant', sorrel: 'Sorrel Turnstile', walnut: 'Walnut Zeppelin', mallow: 'Mallow Cartwheel' };
type Key = keyof typeof movies;

let own: Page;
let call: Call;
const ids = {} as Record<Key, number>;

async function member(browser: Browser, name: string): Promise<Page> {
	await own.goto('/settings/users');
	await own.getByRole('button', { name: 'Invite someone' }).click();
	await own.getByLabel('Note for yourself').fill(name);
	await own.getByRole('button', { name: 'Make an invite link' }).click();
	const link = (await own.locator('.fresh code').textContent())!.trim();
	const p = await fresh(browser);
	const pw = `e2e-${Math.random().toString(36).slice(2)}-${name}`;
	await p.goto(new URL(link).pathname);
	await p.getByLabel('Name', { exact: true }).fill(name);
	await p.getByLabel('Password', { exact: true }).fill(pw);
	await p.getByLabel('Confirm password').fill(pw);
	await p.getByRole('button', { name: 'Join and sign in' }).click();
	await expect(p).toHaveURL(/\/$/, { timeout: 20_000 });
	return p;
}

const tick = (k: Key) => card(own, names[k]).getByRole('checkbox', { name: `Select ${names[k]}` });
const bar = () => own.getByRole('toolbar', { name: 'Selected requests' });
const read = async (k: Key) => (await (await call('GET', `/asks/${ids[k]}`)).json()) as { state: string; note?: string };
const stateOf = async (k: Key) => (await read(k)).state;

test.beforeAll(async ({ browser }) => {
	own = await fresh(browser);
	await signIn(own, owner());
	call = await api(own);
	const saskia = await api(await member(browser, 'saskia'));
	for (const k of Object.keys(movies) as Key[]) {
		const r = await saskia('POST', '/asks', { id: `tmdb:${movies[k]}` });
		expect(r.ok(), await r.text()).toBe(true);
		ids[k] = ((await r.json()) as { ask: { id: number } }).ask.id;
	}
});

test('ticked requests are declined together with one reason; one answered elsewhere leaves the count', async () => {
	await own.goto('/requests');
	await expect(bar()).toHaveCount(0);
	for (const k of ['bobbin', 'tallow', 'sorrel'] as const) await tick(k).check();
	await expect(bar()).toContainText('3 selected');
	await noSidewaysScroll(own);
	const axe = await new AxeBuilder({ page: own }).include('[data-testid="requests-select-bar"]').analyze();
	expect(axe.violations.map((v) => v.id)).toEqual([]);
	await own.screenshot({ path: test.info().outputPath('picked-phone.png') });

	// Answered from somewhere else while ticked: it leaves the page and the bar counts what is left.
	expect((await call('POST', `/asks/${ids.sorrel}/turn-down`, { note: 'Elsewhere' })).ok()).toBe(true);
	await expect(bar()).toContainText('2 selected', { timeout: 15_000 });

	await bar().getByRole('button', { name: 'Decline 2' }).click();
	const why = own.getByRole('dialog', { name: 'Decline 2 asks?' });
	await why.getByTestId('decline-why').fill('Not this month');
	await why.getByRole('button', { name: 'Decline', exact: true }).click();
	await expect(own.getByRole('status').filter({ hasText: '2 requests declined' })).toBeVisible();
	await expect(bar()).toHaveCount(0);
	for (const k of ['bobbin', 'tallow'] as const) {
		await expect.poll(() => stateOf(k), { timeout: 20_000 }).toBe('turned_down');
		expect((await read(k)).note).toBe('Not this month');
	}
	expect((await read('sorrel')).note).toBe('Elsewhere');
	expect(await stateOf('walnut')).toBe('asked');
});

test('ticked requests are approved together; one that fails is named and stays ticked', async () => {
	await own.setViewportSize({ width: 1280, height: 800 });
	await own.goto('/requests');
	const fails = `**/api/v1/asks/${ids.walnut}/approve`;
	await own.route(fails, (r) => r.fulfill({ status: 500, json: { error: 'No room for this one.' } }));

	// By keyboard: Space ticks, Escape unticks and hands the focus back to the card.
	await tick('walnut').focus();
	await own.keyboard.press('Space');
	await expect(bar()).toContainText('1 selected');
	await own.keyboard.press('Escape');
	await expect(bar()).toHaveCount(0);
	await expect(tick('walnut')).toBeFocused();

	await own.keyboard.press('Space');
	await tick('mallow').check();
	// Escape in the alerts closes them only.
	await own.locator('.alerts-bell').click();
	await expect(own.locator('.alerts-bell')).toHaveAttribute('aria-expanded', 'true');
	await own.keyboard.press('Escape');
	await expect(own.locator('.alerts-bell')).toHaveAttribute('aria-expanded', 'false');
	await expect(bar()).toContainText('2 selected');
	await own.screenshot({ path: test.info().outputPath('picked-desktop.png') });
	await bar().getByRole('button', { name: 'Approve 2' }).click();
	await expect(own.getByRole('status').filter({ hasText: '2 requests approved' })).toBeVisible();
	await expect(card(own, names.walnut)).toHaveCount(0);

	await expect(own.getByText(`Couldn't approve ${names.walnut}`)).toBeVisible({ timeout: 20_000 });
	await expect.poll(() => stateOf('mallow'), { timeout: 20_000 }).toBe('approved');
	expect(await stateOf('walnut')).toBe('asked');
	await expect(tick('walnut')).toBeChecked();
	await expect(bar()).toContainText('1 selected');

	// The way out works once the trouble is over; Undo brings a ticked answer back.
	await own.unroute(fails);
	await bar().getByRole('button', { name: 'Approve 1' }).click();
	await own.getByRole('button', { name: 'Undo' }).click();
	await expect(card(own, names.walnut)).toBeVisible();
	expect(await stateOf('walnut')).toBe('asked');
	await expect(tick('walnut')).toBeChecked();
});

test('an answer someone else gave during the Undo time is kept, though the list no longer holds it', async () => {
	await own.goto('/requests');
	await tick('walnut').check();
	// Every later read of the list leaves it out, as a long list does with old requests.
	const lists = (url: URL) => url.pathname.endsWith('/api/v1/asks');
	await own.route(lists, async (r) => {
		const answer = await r.fetch();
		const page = (await answer.json()) as { asks: { id: number }[] };
		page.asks = page.asks.filter((a) => a.id !== ids.walnut);
		await r.fulfill({ response: answer, json: page });
	});
	await bar().getByRole('button', { name: 'Decline 1' }).click();
	await own.getByRole('dialog').getByRole('button', { name: 'Decline', exact: true }).click();
	expect((await call('POST', `/asks/${ids.walnut}/approve`, {})).ok()).toBe(true);
	await expect(own.getByText(`${names.walnut} already answered`)).toBeVisible({ timeout: 20_000 });
	expect(await stateOf('walnut')).toBe('approved');
	await own.unroute(lists);
});
