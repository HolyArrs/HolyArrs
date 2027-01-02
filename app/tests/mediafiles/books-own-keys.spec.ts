import { expect, test } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { jobDone } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';
import { owner, signIn } from '../helpers/helpers.ts';

async function ensureBookFolder(page: import('@playwright/test').Page): Promise<number> {
	const call = await api(page);
	const res = await (await call('GET', '/library-folders')).json() as { library_folders: { id: number; kind: string }[] };
	const existing = res.library_folders.find((f) => f.kind === 'book');
	if (existing) return existing.id;
	const dir = join(tmp, 'books-own-keys-lib');
	mkdirSync(dir, { recursive: true });
	const created = await (await call('POST', '/library-folders', { path: dir, kind: 'book', label: 'Books' })).json() as { id: number; library_folder?: { id: number } };
	return created.id ?? created.library_folder!.id;
}

test('books work with Open Library under Your own keys and switch back and forth without losing IDs or edits', async ({ page, browser }) => {
	test.setTimeout(120_000);
	await signIn(page, owner());
	const call = await api(page);
	const folderID = await ensureBookFolder(page);

	async function refreshAndWait(titleID: number) {
		const res = await call('POST', `/titles/${titleID}/refresh`);
		expect([200, 202]).toContain(res.status());
		const body = await res.json() as { job_ids?: number[]; job_id?: number };
		const jid = body.job_ids?.[0] ?? body.job_id;
		expect(jid, 'expected refresh job id').toBeTruthy();
		await jobDone(call, jid!);
	}

	// Ensure we start in HolyArrs server mode and have both a matchable book (The Salt Lantern)
	// and an Open Library-unmatched book (The Ferryman's Ledger) in the Library.
	expect((await call('PUT', '/settings/metadata', { mode: 'full', extras: [] })).status()).toBe(200);

	async function ensureBook(bookID: string, forms: { format: string }[]): Promise<number> {
		const add = await call('POST', '/books', { id: bookID, library_folder_id: folderID, forms });
		if (add.status() === 201) {
			const j = await add.json() as { title: { id: number } };
			return j.title.id;
		}
		const list = await (await call('GET', '/titles?grid=1&kind=book')).json() as { titles: { id: number; ids?: Record<string, string> }[] };
		const bare = bookID.replace(/^holyarrs:/, '');
		const hit = list.titles.find((t) => t.ids?.holyarrs === bare);
		expect(hit, `expected ${bookID} in library`).toBeTruthy();
		return hit!.id;
	}

	const saltID = await ensureBook('holyarrs:bk-salt-lantern', [{ format: 'ebook' }, { format: 'audiobook' }]);
	const ferryID = await ensureBook('holyarrs:bk-ferrymans-ledger', [{ format: 'ebook' }]);

	// Save user edits (tags + release_gate) on The Salt Lantern so we can prove user edits survive switching.
	expect((await call('PUT', `/titles/${saltID}`, { tags: ['favourites'], release_gate: 'announced' })).status()).toBe(200);

	// Wait for initial refresh so Salt Lantern has its ISBNs saved.
	const saltBefore = await (await call('GET', `/titles/${saltID}`)).json() as { ids: Record<string, string>; name: string; tags: string[]; release_gate: string };
	expect(saltBefore.ids.holyarrs).toBe('bk-salt-lantern');
	expect(saltBefore.ids.isbn).toBeTruthy();
	expect(saltBefore.tags).toContain('favourites');
	expect(saltBefore.release_gate).toBe('announced');

	try {
		// 1. Switch to Your own keys in Settings > Metadata.
		await page.goto('/settings/tmdb');
		await expect(page.getByRole('radiogroup', { name: 'Where details come from' })).toBeVisible();
		await page.getByRole('radio', { name: /Your own keys/i }).click();
		await expect(page.getByTestId('books-own-note')).toBeVisible();
		await expect(page.getByTestId('books-own-note')).toContainText(/Open Library/i);
		await expect(page.locator('#metadata-hosts')).toContainText('openlibrary.org');
		await expect(page.locator('#metadata-hosts')).toContainText('covers.openlibrary.org');
		await expect(page.locator('#metadata-hosts')).not.toContainText('api.holyarrs.com');
		await axe(page, 'settings-metadata-own-books');

		// 2. Search Open Library for an Open Library-only book ("The Fog Signal") and add it with BOTH ebook and audiobook.
		const searchRes = await (await call('GET', '/books/search?q=Fog+Signal')).json() as { books: { id: string; book_id: string; title: string; cover: string }[] };
		const fog = searchRes.books.find((b) => b.book_id === 'OL900077W');
		expect(fog, 'expected OL900077W in Open Library search').toBeTruthy();
		expect(fog!.id).toBe('openlibrary:OL900077W');
		expect(fog!.cover).toBe('/api/v1/artwork/openlibrary/b/77001');

		const addFog = await call('POST', '/books', {
			id: 'openlibrary:OL900077W',
			library_folder_id: folderID,
			forms: [{ format: 'ebook' }, { format: 'audiobook' }]
		});
		expect(addFog.status()).toBe(201);
		const fogTitleID = ((await addFog.json()) as { title: { id: number } }).title.id;

		// Open the Open Library book page: cover loads through artwork cache (zero direct covers.openlibrary.org browser requests).
		const leaked: string[] = [];
		page.on('request', (r) => {
			if (r.url().includes('covers.openlibrary.org') || r.url().includes('18755')) leaked.push(r.url());
		});
		await page.goto(`/library/${fogTitleID}`);
		await expect(page.getByRole('heading', { level: 1 })).toContainText('The Fog Signal');
		await expect(page.getByTestId('book-credits')).toContainText('Mara Ellwood');
		expect(leaked).toEqual([]);

		// Open the Open Library author page and check both desktop & phone layouts.
		await page.goto('/library/authors/openlibrary:OL900001A');
		await expect(page.getByRole('heading', { level: 1 })).toContainText('Mara Ellwood');
		await expect(page.getByTestId('bookset')).toContainText('The Fog Signal');
		await axe(page, 'openlibrary-author-desktop');

		// 3. Refresh saved HolyArrs books under Your own keys:
		// - Salt Lantern matches on Open Library and preserves holyarrs ID, openlibrary ID, ISBNs, tags, release_gate and series.
		await refreshAndWait(saltID);
		const saltAfterOL = await (await call('GET', `/titles/${saltID}`)).json() as { ids: Record<string, string>; name: string; tags: string[]; release_gate: string; book?: { series?: { id: number } } };
		expect(saltAfterOL.ids.holyarrs).toBe('bk-salt-lantern');
		expect(saltAfterOL.ids.openlibrary).toBe('OL900011W');
		expect(saltAfterOL.ids.isbn).toBeTruthy();
		expect(saltAfterOL.tags).toContain('favourites');
		expect(saltAfterOL.release_gate).toBe('announced');

		// Its book series page shows the calm Open Library series notice alongside Library books.
		if (saltAfterOL.book?.series?.id) {
			await page.goto(`/library/bookseries/${saltAfterOL.book.series.id}`);
			await expect(page.getByTestId('bookset-library-only')).toContainText(/Open Library does not list full book series/i);
			await expect(page.getByTestId('bookset')).toContainText('The Salt Lantern');
		}

		// - The Ferryman's Ledger is NOT in Open Library: stays untouched and shows the calm match notice on its page.
		await refreshAndWait(ferryID);
		const ferryAfterOL = await (await call('GET', `/titles/${ferryID}`)).json() as { ids: Record<string, string>; name: string; dropped_at?: string };
		expect(ferryAfterOL.name).toBe("The Ferryman's Ledger");
		expect(ferryAfterOL.ids.holyarrs).toBe('bk-ferrymans-ledger');
		expect(ferryAfterOL.dropped_at).toBeFalsy();
		await page.goto(`/library/${ferryID}`);
		await expect(page.getByTestId('book-match-note')).toContainText(/Could not match this book on Open Library/i);
		await axe(page, 'openlibrary-book-match-note');

		// Explore > Books shows the calm Open Library notice under Your own keys.
		await page.goto('/explore?type=books');
		await expect(page.getByTestId('books-explore-openlibrary-note')).toBeVisible();

		// Phone check on Settings > Metadata and Book match notice.
		const phone = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage();
		await signIn(phone, owner());
		await phone.goto(`/library/${ferryID}`);
		await expect(phone.getByTestId('book-match-note')).toBeVisible();
		await phone.context().close();

		// 4. Switch back to HolyArrs server:
		// - Salt Lantern retains both IDs, ISBNs and tags/release_gate.
		// - The Ferryman's Ledger refreshes cleanly and clears its match notice.
		expect((await call('PUT', '/settings/metadata', { mode: 'full', extras: [] })).status()).toBe(200);
		await refreshAndWait(saltID);
		await refreshAndWait(ferryID);

		const saltBack = await (await call('GET', `/titles/${saltID}`)).json() as { ids: Record<string, string>; name: string; tags: string[]; release_gate: string };
		expect(saltBack.ids.holyarrs).toBe('bk-salt-lantern');
		expect(saltBack.ids.openlibrary).toBe('OL900011W');
		expect(saltBack.tags).toContain('favourites');
		expect(saltBack.release_gate).toBe('announced');

		const ferryBookPage = await (await call('GET', `/titles/${ferryID}/book`)).json() as { match_note?: string };
		expect(ferryBookPage.match_note ?? '').toBe('');

		// Clean up the temporary edits and Open Library-only book.
		await call('PUT', `/titles/${saltID}`, { tags: [], release_gate: 'released' });
		await call('DELETE', `/titles/${fogTitleID}`);
	} finally {
		await call('PUT', '/settings/metadata', { mode: 'full', extras: [] }).catch(() => {});
	}
});
