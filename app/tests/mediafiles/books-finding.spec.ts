import { expect, test, type Browser, type Page } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, openLibraryTab, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { indexerKey, indexerPort } from '../fakes/index.mjs';
import { tmp } from '../helpers/data-folder.ts';

// Book Pick rules (ebook and audiobook), Sources with book categories (7020 and 3030),
// BookAddDialog Pick rules, and Choose a release on a book page (reasons, ranking, turn down, no send in PR 6).
test.describe.configure({ mode: 'default' });

const sourceURL = `http://127.0.0.1:${indexerPort}`;
const folder = join(tmp, 'books-finding');

async function open(browser: Browser, size: 'desktop' | 'phone' = 'desktop', scheme: 'dark' | 'light' = 'dark'): Promise<Page> {
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

test('book Pick rules, Sources with book categories, and Choose a release', async ({ browser }) => {
	test.setTimeout(180_000);
	const page = await open(browser, 'desktop', 'dark');
	const call = await api(page);

	// Ensure a books Library folder exists and clear previous copies of The Salt Lantern.
	mkdirSync(folder, { recursive: true });
	const existingFolders = (await (await call('GET', '/library-folders')).json()) as { library_folders: { id: number; kind: string }[] };
	if (!existingFolders.library_folders.some((f) => f.kind === 'book')) {
		const res = await call('POST', '/library-folders', { path: folder, kind: 'book', label: 'Books' });
		expect(res.status(), await res.text()).toBe(201);
	}
	const existingBooks = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	for (const b of existingBooks.titles) {
		if (b.name === 'The Salt Lantern') {
			await call('POST', `/titles/${b.id}/delete`, { delete_files: false, apply: true });
		}
	}

	// 1. Settings > Pick rules lists Ebook and Audiobook presets and their ladders.
	await page.goto('/settings/pick-rules');
	await expect(page.getByTestId('pick-rule').filter({ hasText: 'Ebook (EPUB first)' })).toBeVisible();
	await expect(page.getByTestId('pick-rule').filter({ hasText: 'Audiobook (standard)' })).toBeVisible();
	await page.getByRole('radio', { name: 'Ebook' }).click();
	await expect(page.getByTestId('pick-rule')).toHaveCount(1);
	await page.getByRole('radio', { name: 'Audiobook' }).click();
	await expect(page.getByTestId('pick-rule')).toHaveCount(1);
	await page.getByTestId('pick-rule').getByRole('link', { name: 'Change' }).click();
	await expect(page.getByTestId('steps')).toContainText('High bitrate (128 kbps and up)');
	await expect(page.getByTestId('steps')).toContainText('Standard (64 to 96 kbps)');
	await expect(page.getByTestId('steps')).toContainText('Lossless (FLAC)');
	await axe(page, 'book pick rules edit desktop dark');
	await noSidewaysScroll(page);

	// 2. Add the fake Torznab Source with books enabled, then verify Settings > Sources offers Book kind in SourceCheck.
	const srcRes = await call('POST', '/sources', {
		name: 'Books Finding Source',
		format: 'torznab',
		url: `${sourceURL}/api`,
		api_key: indexerKey,
		allow_local_network: true,
		kinds: ['book']
	});
	expect(srcRes.status(), await srcRes.text()).toBe(201);
	const { id: srcId } = (await srcRes.json()) as { id: number };

	try {
		await page.goto('/settings/sources');
		await expect(page.locator('#sc-kind option')).toHaveText(['Movie', 'Show', 'Music', 'Book']);

		// 3. Add The Salt Lantern via BookAddDialog from Mara Ellwood's author page, verifying Pick rules selectors appear.
		await page.goto('/library/authors/holyarrs:au-mara-ellwood?tab=library');
		await page.getByRole('button', { name: 'Add The Salt Lantern' }).click();
		const ask = page.getByTestId('book-ask');
		await expect(ask).toBeVisible();
		await expect(ask.locator('#book-ask-ebook-rules')).toBeVisible();
		await expect(ask.locator('#book-ask-audio-rules')).toBeVisible();
		await ask.getByRole('button', { name: 'Add to library' }).click();
		await expect(ask).toBeHidden();

		// Find The Salt Lantern in Library and pick Imogen Vale's narration for the Audiobook copy.
		const booksAfter = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
		const salt = booksAfter.titles.find((b) => b.name === 'The Salt Lantern');
		expect(salt).toBeTruthy();
		const bookPageData = (await (await call('GET', `/titles/${salt!.id}/book`)).json()) as {
			copies: { version_id: number; format: string }[];
			editions: { id: number; format: string; narrators: string[] }[];
		};
		const audioCopy = bookPageData.copies.find((c) => c.format === 'audiobook')!;
		const imogenEd = bookPageData.editions.find((e) => e.format === 'audiobook' && e.narrators.includes('Imogen Vale'))!;
		expect((await call('PUT', `/titles/${salt!.id}/versions/${audioCopy.version_id}`, { book_edition_id: imogenEd.id })).status()).toBe(200);

		// 4. Open The Salt Lantern > Library tab and check Copies and Versions Pick rules.
		await page.goto(`/library/${salt!.id}`);
		await openLibraryTab(page);
		await expect(page.getByTestId('book-versions')).toContainText('Ebook (EPUB first)');
		await expect(page.getByTestId('book-versions')).toContainText('Audiobook (standard)');

		await fetch(`${sourceURL}/asked?clear=1`);

		// 5. Open Choose a release for the Audiobook copy.
		const audioCard = page.getByTestId('book-copy').filter({ hasText: 'Audiobook' });
		await audioCard.getByTestId('book-copy-pick').click();
		const sheet = page.getByTestId('release-sheet');
		await expect(sheet).toBeVisible();
		await sheet.getByTestId('release-sheet-search').click();
		// Wait for the search to populate passing releases.
		const firstRow = sheet.getByTestId('release').first();
		await expect(firstRow).toBeVisible({ timeout: 30_000 });
		await expect(firstRow).toContainText('Unabridged');
		await expect(firstRow).toContainText('Imogen Vale');
		// PR 6: no Send/Pick button is shown for book releases.
		await expect(sheet.locator('.rs-choose')).toHaveCount(0);

		// Switch to All tab and verify refused reasons (abridged, dramatized adaptation, wrong narrator).
		await sheet.getByRole('tab', { name: /^All/ }).click();
		const abridgedRow = sheet.getByTestId('release').filter({ hasText: '(Abridged)' });
		await expect(abridgedRow).toContainText(/abridged/i);
		const dramaRow = sheet.getByTestId('release').filter({ hasText: '[Dramatized Adaptation]' });
		await expect(dramaRow).toContainText(/dramatized/i);
		const castRow = sheet.getByTestId('release').filter({ hasText: 'Oren Pike and Lucia Marsh' });
		await expect(castRow).toContainText(/Imogen Vale/);

		// Turn down a release and verify it moves to Turned down.
		const turnDownRow = sheet.getByTestId('release').filter({ hasText: '[MP3 320kbps]' });
		await turnDownRow.locator('.rs-x').first().click();
		await expect(turnDownRow).toContainText(/Turned down/i);

		// Server must refuse choosing/sending a book release in PR 6.
		const relsRes = (await (await call('GET', `/titles/${salt!.id}/releases`)).json()) as { releases: { id: number; passed: boolean; state: string }[] };
		const passing = relsRes.releases.find((r) => r.passed && r.state !== 'turned_down');
		expect(passing).toBeTruthy();
		const sendRes = await call('POST', `/releases/${passing!.id}/choose`, { force: true });
		expect(sendRes.status()).toBe(409);

		await axe(page, 'book choose a release desktop dark');
		await noSidewaysScroll(page);

		// Close sheet and open Choose a release for the Ebook copy.
		await page.keyboard.press('Escape');
		await expect(sheet).toBeHidden();
		const ebookCard = page.getByTestId('book-copy').filter({ hasText: 'Ebook' });
		await ebookCard.getByTestId('book-copy-pick').click();
		await expect(sheet).toBeVisible();
		await sheet.getByRole('tab', { name: 'Good' }).click();
		await sheet.getByTestId('release-sheet-search').click();
		const firstEbook = sheet.getByTestId('release').first();
		await expect(firstEbook).toBeVisible({ timeout: 30_000 });
		await expect(firstEbook).toContainText('[EPUB]');
		await sheet.getByRole('tab', { name: /^All/ }).click();
		const otherAuthor = sheet.getByTestId('release').filter({ hasText: 'Hollis Grane' });
		await expect(otherAuthor).toContainText(/Hollis Grane/);

		// Verify the fake Source was queried with book categories 7020 and 3030, never 2000 or 3000.
		const asked = (await (await fetch(`${sourceURL}/asked`)).json()) as { t?: string; cat?: string }[];
		const cats = asked.map((a) => a.cat ?? '').filter(Boolean);
		expect(cats.some((c) => c.includes('3030'))).toBe(true);
		expect(cats.some((c) => c.includes('7020'))).toBe(true);
		expect(cats.some((c) => c.includes('2000') || c.includes('3000'))).toBe(false);

		// 6. Phone light-mode check on Pick rules and Book Choose a release.
		const phone = await open(browser, 'phone', 'light');
		await phone.goto('/settings/pick-rules');
		await expect(phone.getByTestId('pick-rule').filter({ hasText: 'Ebook (EPUB first)' })).toBeVisible();
		await axe(phone, 'book pick rules phone light');
		await noSidewaysScroll(phone);
		await phone.goto(`/library/${salt!.id}`);
		await openLibraryTab(phone);
		await phone.getByTestId('book-copy').filter({ hasText: 'Audiobook' }).getByTestId('book-copy-pick').click();
		await expect(phone.getByTestId('release-sheet')).toBeVisible();
		await expect(phone.getByTestId('release').first()).toBeVisible();
		await axe(phone, 'book choose a release phone light');
		await noSidewaysScroll(phone);
		await phone.context().close();
	} finally {
		await call('DELETE', `/sources/${srcId}`);
		await page.context().close();
	}
});
