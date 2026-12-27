import { expect, test, type Locator, type Page } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import type { Ask, DownloadRow } from '../../frontend/src/lib/core/types.ts';

const stamp = '2026-01-01T12:00:00Z';
const requests: Ask[] = Array.from({ length: 60 }, (_, i) => ({
	id: i + 1, kind: 'movie', tmdb_id: '', title_id: 1, name: `Request ${i + 1}`,
	state: 'asked', state_label: 'Waiting for approval', asked_by: { id: 1, name: 'Owner' },
	asked_at: stamp, people: [], auto_approved: false, mine: true
}));
const downloads: DownloadRow[] = Array.from({ length: 80 }, (_, i) => ({
	id: i + 1, kind: 'movie', title_id: 1, name: `Download ${i + 1}`, title: `Download ${i + 1}`,
	state: 'downloading', phase: 'downloading', active: true, label: 'Downloading',
	text: '', progress: 0.4, speed: 0, version: '', downloader: 'Test',
	size: 100, updated_at: stamp, can_act: false
}));

async function navLink(page: Page, path: string) {
	const link = page.locator(`a[href="${path}"]`).filter({ visible: true }).first();
	if (!(await link.isVisible())) await page.getByRole('button', { name: /^Manage\b/ }).click();
	await link.click();
}

function lateRead() {
	let resolve!: () => void;
	const promise = new Promise<void>((done) => { resolve = done; });
	let held = false;
	let pending = false;
	return {
		hold: () => (held = true),
		release: resolve,
		pending: () => pending,
		wait: () => {
			if (!held) return;
			pending = true;
			return promise;
		}
	};
}

async function positionOf(el: Locator) {
	return el.evaluate((node) => node.scrollTop);
}

async function watchFirstListFrame(page: Page, list: string, scroller: string) {
	await page.evaluate(({ list, scroller }) => {
		window.addEventListener('popstate', () => {
			const sample = () => {
				const el = document.querySelector(scroller);
				if (!el || !document.querySelector(list)) {
					requestAnimationFrame(sample);
					return;
				}
				setTimeout(() => document.documentElement.setAttribute('data-first-list-scroll', String(el.scrollTop)), 0);
			};
			requestAnimationFrame(sample);
		}, { once: true });
	}, { list, scroller });
}

async function expectFirstListFrame(page: Page, saved: number) {
	const root = page.locator('html');
	await expect(root).toHaveAttribute('data-first-list-scroll', /\d/);
	expect(Math.abs(Number(await root.getAttribute('data-first-list-scroll')) - saved)).toBeLessThanOrEqual(2);
}

test('Back restores Requests before its refresh and a new visit starts at the top', async ({ page, isMobile }) => {
	const read = lateRead();
	await page.route('**/api/v1/asks?limit=200', async (route) => {
		await read.wait();
		await route.fulfill({ json: { asks: requests }, headers: { 'cache-control': 'no-store' } });
	});
	await signIn(page, owner());
	await page.goto('/requests');
	const request = page.locator('[data-ask="31"]');
	await request.scrollIntoViewIfNeeded();
	const doc = page.locator('html');
	if (isMobile) await request.locator('button.open').click();
	const detail = (isMobile ? page.getByRole('dialog') : request).locator('a[href="/library/1"]').filter({ visible: true });
	await detail.scrollIntoViewIfNeeded();
	const saved = await positionOf(doc);
	expect(saved).toBeGreaterThan(500);
	await detail.click();
	await expect(page).toHaveURL(/\/library\/1(?:\?|$)/);
	await expect(request).toHaveCount(0);

	read.hold();
	await watchFirstListFrame(page, '[data-ask="31"]', 'html');
	try {
		await page.goBack();
		await expect(page).toHaveURL(/\/requests$/);
		await expect.poll(read.pending).toBe(true);
		await expectFirstListFrame(page, saved);
		await expect(request).toBeInViewport();
		await expect.poll(async () => Math.abs(await positionOf(doc) - saved)).toBeLessThanOrEqual(2);
	} finally {
		read.release();
	}
	await expect.poll(async () => Math.abs(await positionOf(doc) - saved)).toBeLessThanOrEqual(2);

	await page.goForward();
	await expect(page).toHaveURL(/\/library\/1(?:\?|$)/);
	await expect(request).toHaveCount(0);
	await navLink(page, '/requests');
	await expect(page).toHaveURL(/\/requests$/);
	await expect(request).toBeAttached();
	expect(await positionOf(doc)).toBe(0);
});

test('Back restores the Downloads table before its refresh and a new visit starts at the top', async ({ page }) => {
	const read = lateRead();
	await page.route('**/api/v1/downloads/view?limit=100&outside_limit=2000', async (route) => {
		await read.wait();
		await route.fulfill({ json: { downloads }, headers: { 'cache-control': 'no-store' } });
	});
	// Home reads the same Downloads answer as the table.
	await signIn(page, owner());
	await navLink(page, '/downloads');
	const table = page.getByTestId('dl-listbox');
	await expect(page.getByTestId('dl-line').first()).toBeVisible();
	const progress = page.getByTestId('rail-item').and(page.locator('[data-key="progress"]'));
	await progress.click();
	await expect(page).toHaveURL(/\/downloads\?show=progress$/);
	await table.evaluate((el) => el.scrollTo({ top: 1200, behavior: 'instant' }));
	await expect.poll(() => positionOf(table)).toBe(1200);
	const inView = table.getByTestId('dl-line').filter({ visible: true });
	await expect(inView.first()).toBeAttached();
	// Use a drawn row inside the scrollport, including when the table draws a buffer above it.
	const row = await inView.evaluateAll((rows) => rows.findIndex((el) => {
		const top = el.closest('[data-testid="dl-listbox"]')!.getBoundingClientRect().top;
		const y = el.getBoundingClientRect().top;
		return y > top + 100 && y < top + 200;
	}));
	expect(row).toBeGreaterThanOrEqual(0);
	await inView.nth(row).click();
	const detail = page.getByTestId('dl-open-title');
	await expect(detail).toBeVisible();
	await detail.evaluate((link) => {
		link.addEventListener('click', () => {
			const list = document.querySelector<HTMLElement>('[data-testid="dl-listbox"]');
			document.documentElement.dataset.leavingListScroll = String(list?.scrollTop);
		}, { once: true });
	});
	await detail.click();
	await expect(page).toHaveURL(/\/library\/1(?:\?|$)/);
	await expect(table).toHaveCount(0);
	const saved = Number(await page.locator('html').getAttribute('data-leaving-list-scroll'));
	expect(saved).toBeGreaterThan(500);

	read.hold();
	await watchFirstListFrame(page, '[data-testid="dl-line"]', '[data-testid="dl-listbox"]');
	try {
		await page.goBack();
		await expect(page).toHaveURL(/\/downloads\?show=progress$/);
		await expect.poll(read.pending).toBe(true);
		await expectFirstListFrame(page, saved);
		await expect.poll(async () => Math.abs(await positionOf(table) - saved)).toBeLessThanOrEqual(2);
	} finally {
		read.release();
	}
	await expect.poll(async () => Math.abs(await positionOf(table) - saved)).toBeLessThanOrEqual(2);
	await expect(progress).toHaveAttribute('aria-selected', 'true');

	await page.goForward();
	await expect(page).toHaveURL(/\/library\/1(?:\?|$)/);
	await expect(table).toHaveCount(0);
	await navLink(page, '/downloads');
	await expect(page).toHaveURL(/\/downloads$/);
	await expect(page.getByTestId('dl-line').first()).toBeVisible();
	expect(await positionOf(table)).toBe(0);
});
