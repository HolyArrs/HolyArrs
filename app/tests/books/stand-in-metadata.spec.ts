import { expect, test } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { bookDay, fakeInstallToken, tmdbPort } from '../fakes/index.mjs';

// The fake metadata server's books. The app shows only covers of them yet, so the server goes down and comes back
// under a cover, and the rest is asked as the app's own client asks.
const server = `http://127.0.0.1:${tmdbPort}`;
const ask = async (path: string) => (await fetch(`${server}/metadata/v1/books/${path}`, { headers: { Authorization: `Bearer ${fakeInstallToken}` } })).json();

test('the metadata server goes down and comes back, moves a date, and has long and non-Latin names', async ({ page }) => {
	await signIn(page, owner());
	const cover = async (book: string) => (await page.request.get(`/api/v1/artwork/img/book/${book}/250.webp?v=c1`)).status();
	expect(await cover('bk-either-or')).toBe(200);
	try {
		for (const [as, book] of [['gone', 'bk-long-watch'], ['503', 'bk-moon-well']]) {
			await fetch(`${server}/lab/down?as=${as}`);
			expect(await cover(book), `a new cover while the server is down (${as})`).toBeGreaterThanOrEqual(400);
			expect(await cover('bk-either-or'), 'a cover the app has already').toBe(200);
		}
	} finally {
		await fetch(`${server}/lab/up`);
	}
	await expect.poll(() => cover('bk-night-market'), { timeout: 90_000 }).toBe(200);

	const date = async () => ((await ask('bk-glass-harbour')) as { editions: { id: string; published?: string }[] }).editions.map((e) => e.published);
	expect(await date()).toEqual([bookDay(20), bookDay(50)]);
	await fetch(`${server}/lab/books/date?id=ed-glass-harbour-ebook&published=${bookDay(0)}`);
	expect(await date()).toEqual([bookDay(0), bookDay(50)]);
	await fetch(`${server}/lab/books/date?id=ed-glass-harbour-ebook&published=${bookDay(20)}`);

	const search = async (q: string) => ((await ask(`search?q=${encodeURIComponent(q)}`)) as { books: { id: string }[] }).books.map((b) => b.id);
	expect(await search('灯台守')).toEqual(['bk-night-market']);
	expect(await search('القمر')).toEqual(['bk-moon-well']);
	expect(await search('swietlikowski')).toEqual(['bk-long-watch']);
	expect(((await ask('bk-long-watch')) as { authors: unknown[]; title: string }).authors).toHaveLength(9);
});
